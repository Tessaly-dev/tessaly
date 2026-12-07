// SPDX-License-Identifier: Apache-2.0

// Package push sends Web Push notifications to your browsers when a
// workspace needs you. No Tessaly server is involved: the daemon makes its
// own VAPID keys, encrypts each message for each browser (RFC 8291) and
// posts it to that browser's push service, such as Google's for Chrome or
// Mozilla's for Firefox. The push service only sees ciphertext.
package push

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tessaly-dev/tessaly/internal/events"
	"github.com/tessaly-dev/tessaly/internal/secret"
	"github.com/tessaly-dev/tessaly/internal/store"
)

// ServiceEnv names an extra push service origin to accept, such as a
// self-hosted one or a fake one in tests. It must use https, or http on
// 127.0.0.1.
const ServiceEnv = "TESSALY_PUSH_SERVICE"

// services are the push services of the major browsers. The daemon only
// posts to these, so a subscription cannot point it at any other host.
var services = []string{
	"fcm.googleapis.com",                // Chrome, Edge on Android, Brave, Opera
	"updates.push.services.mozilla.com", // Firefox
	".push.apple.com",                   // Safari
	".notify.windows.com",               // Edge on Windows
}

// Quiet is how long a workspace stays quiet after a "waiting for you"
// notification. A terminal agent goes quiet each time you pause typing, so
// without it you would get one every few seconds while you work.
const Quiet = 2 * time.Minute

// ttl is how long, in seconds, a push service keeps a message for a browser
// that is offline. After 12 hours the news is stale.
const ttl = "43200"

// Message is what the service worker shows. It holds no agent output.
type Message struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	// Workspace is the workspace to open on a click, or 0 for none.
	Workspace int64 `json:"workspace,omitempty"`
	// Tag groups notifications: a new one replaces the last with the same tag.
	Tag string `json:"tag"`
}

// Notifier sends notifications for events on the bus.
type Notifier struct {
	Store *store.Store
	// Secrets keeps the VAPID private key.
	Secrets secret.Store
	Bus     *events.Bus
	// Subject is the contact the VAPID token names for the push service.
	Subject string
	// Client posts to push services. It must not follow redirects.
	Client *http.Client
	// Extra is one more push service origin to accept, from ServiceEnv.
	Extra *url.URL

	mu    sync.Mutex
	keys  *Keys
	quiet map[int64]time.Time
	now   func() time.Time
}

// KeyName is the name the VAPID private key is saved under in the secret
// store.
const KeyName = "push-vapid-key"

// New returns a Notifier with a client that never follows redirects.
func New(s *store.Store, secrets secret.Store, bus *events.Bus, subject string, extra *url.URL) *Notifier {
	return &Notifier{
		Store:   s,
		Secrets: secrets,
		Bus:     bus,
		Subject: subject,
		Extra:   extra,
		Client: &http.Client{
			Timeout:       15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// ServiceFromEnv reads ServiceEnv. It returns nil when it is not set.
func ServiceFromEnv() (*url.URL, error) {
	raw := os.Getenv(ServiceEnv)
	if raw == "" {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("%s %q is not a URL", ServiceEnv, raw)
	}
	local := u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost"
	if u.Scheme != "https" && (u.Scheme != "http" || !local) {
		return nil, fmt.Errorf("%s must use https, or http on 127.0.0.1", ServiceEnv)
	}
	return u, nil
}

// ErrEndpoint means a subscription's endpoint is not a known push service.
var ErrEndpoint = errors.New("this browser's push service is not one Tessaly knows")

// CheckEndpoint accepts https URLs on a known push service, and the extra
// origin.
func (n *Notifier) CheckEndpoint(endpoint string) error {
	u, err := url.Parse(endpoint)
	if err != nil || u.User != nil || len(endpoint) > 1024 {
		return ErrEndpoint
	}
	if n.Extra != nil && u.Scheme == n.Extra.Scheme && strings.EqualFold(u.Host, n.Extra.Host) {
		return nil
	}
	if u.Scheme != "https" || u.Port() != "" {
		return ErrEndpoint
	}
	host := strings.ToLower(u.Hostname())
	for _, s := range services {
		if host == s || (strings.HasPrefix(s, ".") && strings.HasSuffix(host, s)) {
			return nil
		}
	}
	return ErrEndpoint
}

// CheckKeys reports whether p256dh and auth are keys a message can be
// encrypted for.
func CheckKeys(p256dh, auth string) error {
	pub, err1 := decodeKey(p256dh)
	sec, err2 := decodeKey(auth)
	if err1 != nil || err2 != nil {
		return errors.New("the browser's keys are not base64url")
	}
	_, err := encrypt([]byte("x"), pub, sec, nil, nil)
	return err
}

// Keys returns the VAPID key pair, making and saving it on first use. The
// private key lives in the secret store. A key an older build left in the
// settings table moves there, so browsers stay subscribed.
func (n *Notifier) Keys(ctx context.Context) (Keys, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.keys != nil {
		return *n.keys, nil
	}
	saved, err := n.Secrets.Get(ctx, KeyName)
	if err != nil {
		return Keys{}, err
	}
	old := ""
	if saved == "" {
		if old, err = n.Store.OldPushKey(ctx); err != nil {
			return Keys{}, err
		}
	}
	var k Keys
	switch {
	case saved != "":
		k, err = ParseKeys(saved)
	case old != "":
		k, err = ParseKeys(old)
		if err == nil {
			err = n.Secrets.Set(ctx, KeyName, k.String())
		}
		if err == nil {
			err = n.Store.DeleteOldPushKey(ctx)
		}
	default:
		k, err = NewKeys()
		if err == nil {
			err = n.Secrets.Set(ctx, KeyName, k.String())
		}
	}
	if err != nil {
		return Keys{}, err
	}
	n.keys = &k
	return k, nil
}

// Run sends a notification for each event that means a workspace needs
// you, until ctx ends.
func (n *Notifier) Run(ctx context.Context) {
	ch, stop := n.Bus.Subscribe()
	defer stop()
	for {
		select {
		case <-ctx.Done():
			return
		case e := <-ch:
			n.handle(ctx, e)
		}
	}
}

func (n *Notifier) handle(ctx context.Context, e events.Event) {
	m, ok := n.message(ctx, e)
	if !ok {
		return
	}
	sent, err := n.Send(ctx, m)
	if err != nil && ctx.Err() == nil {
		slog.Error("push", "workspace", e.Workspace, "event", e.Kind, "err", err)
	}
	if sent > 0 {
		n.Bus.Emit(ctx, events.Event{Workspace: e.Workspace, Kind: events.PushSent,
			Summary: fmt.Sprintf("Sent a notification to %s: %s", plural(sent, "browser"), m.Body),
			Data:    map[string]string{"browsers": strconv.Itoa(sent)}})
	}
}

// message picks the notification for e, if any.
func (n *Notifier) message(ctx context.Context, e events.Event) (Message, bool) {
	var body string
	waiting := false
	switch e.Kind {
	case events.AgentWaiting:
		body, waiting = e.Data["agent"]+" is waiting for your reply", true
	case events.AgentApproval:
		body = e.Data["agent"] + " is asking for your approval"
	case events.AgentExited:
		if e.Data["exitCode"] == "0" {
			body = "Ready to review"
		} else {
			body = e.Data["agent"] + " failed with exit code " + e.Data["exitCode"]
		}
	case events.WorkspaceFailed:
		body = "The workspace could not be set up"
	default:
		return Message{}, false
	}
	if waiting && !n.wake(e.Workspace) {
		return Message{}, false
	}
	if !waiting {
		// Anything else resets the quiet time, so the next wait shows.
		n.mu.Lock()
		delete(n.quiet, e.Workspace)
		n.mu.Unlock()
	}
	ws, err := n.Store.Workspace(ctx, e.Workspace)
	if err != nil {
		return Message{}, false
	}
	return Message{Title: ws.Slug, Body: body, Workspace: ws.ID, Tag: "workspace-" + strconv.FormatInt(ws.ID, 10)}, true
}

// wake reports whether a "waiting" notification for workspace id may go
// out now, and starts its quiet time if so.
func (n *Notifier) wake(id int64) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	now := time.Now()
	if n.now != nil {
		now = n.now()
	}
	if until, ok := n.quiet[id]; ok && now.Before(until) {
		return false
	}
	if n.quiet == nil {
		n.quiet = make(map[int64]time.Time)
	}
	n.quiet[id] = now.Add(Quiet)
	return true
}

// Send posts m to every subscribed browser and returns how many took it.
// It removes browsers whose push service says they are gone.
func (n *Notifier) Send(ctx context.Context, m Message) (int, error) {
	subs, err := n.Store.PushSubscriptions(ctx)
	if err != nil || len(subs) == 0 {
		return 0, err
	}
	keys, err := n.Keys(ctx)
	if err != nil {
		return 0, err
	}
	payload, err := json.Marshal(m)
	if err != nil {
		return 0, err
	}
	sent := 0
	var errs []error
	for _, s := range subs {
		if err := n.post(ctx, keys, s, payload, m.Tag); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", s.Label, err))
			continue
		}
		sent++
	}
	return sent, errors.Join(errs...)
}

// errGone means the push service no longer knows the browser.
var errGone = errors.New("the browser unsubscribed, so it was removed")

func (n *Notifier) post(ctx context.Context, keys Keys, s store.PushSubscription, payload []byte, tag string) error {
	// Check again in case the allowed services changed since it was saved.
	if err := n.CheckEndpoint(s.Endpoint); err != nil {
		return err
	}
	pub, err := decodeKey(s.P256DH)
	if err != nil {
		return err
	}
	auth, err := decodeKey(s.Auth)
	if err != nil {
		return err
	}
	body, err := encrypt(payload, pub, auth, nil, nil)
	if err != nil {
		return err
	}
	authz, err := keys.authorization(s.Endpoint, n.Subject, time.Now())
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", authz)
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", ttl)
	req.Header.Set("Urgency", "high")
	// The push service keeps only the newest message with the same topic.
	req.Header.Set("Topic", strings.ReplaceAll(tag, "-", ""))
	res, err := n.Client.Do(req)
	if err != nil {
		return err
	}
	_ = res.Body.Close()
	switch {
	case res.StatusCode >= 200 && res.StatusCode < 300:
		return nil
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		if err := n.Store.DeletePushEndpoint(ctx, s.Endpoint); err != nil {
			return err
		}
		return errGone
	default:
		return fmt.Errorf("push service answered %s", res.Status)
	}
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}
