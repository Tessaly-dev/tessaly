// SPDX-License-Identifier: Apache-2.0

package push

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tessaly-dev/tessaly/internal/events"
	"github.com/tessaly-dev/tessaly/internal/secret"
	"github.com/tessaly-dev/tessaly/internal/store"
)

// browser is a fake push service with one subscribed browser.
type browser struct {
	srv  *httptest.Server
	key  *ecdh.PrivateKey
	auth []byte

	mu     sync.Mutex
	got    []Message
	header []http.Header
	status int
}

func newBrowser(t *testing.T) *browser {
	t.Helper()
	b := &browser{auth: []byte("0123456789abcdef"), status: http.StatusCreated}
	var err error
	if b.key, err = ecdh.P256().GenerateKey(nil); err != nil {
		t.Fatal(err)
	}
	b.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var m Message
		if err := json.Unmarshal(decrypt(t, body, b.key, b.auth), &m); err != nil {
			t.Error(err)
		}
		b.mu.Lock()
		b.got = append(b.got, m)
		b.header = append(b.header, r.Header.Clone())
		status := b.status
		b.mu.Unlock()
		w.WriteHeader(status)
	}))
	t.Cleanup(b.srv.Close)
	return b
}

func (b *browser) messages() []Message {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Message(nil), b.got...)
}

func setup(t *testing.T) (*Notifier, *browser, int64) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "tessaly.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repo, err := db.AddRepo(ctx, "app", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws := store.Workspace{RepoID: repo.ID, Slug: "fix-login", Branch: "tess/fix-login", Base: "x", Path: t.TempDir(), State: "running"}
	if err := db.AddWorkspace(ctx, &ws); err != nil {
		t.Fatal(err)
	}
	b := newBrowser(t)
	extra, _ := url.Parse(b.srv.URL)
	n := New(db, secret.Local{Dir: t.TempDir(), NoKeychain: true}, events.New(db), "https://tessaly.dev", extra)
	sub := store.PushSubscription{Endpoint: b.srv.URL + "/send/abc", P256DH: b64.EncodeToString(b.key.PublicKey().Bytes()),
		Auth: b64.EncodeToString(b.auth), Label: "Test browser"}
	if err := db.AddPushSubscription(ctx, &sub); err != nil {
		t.Fatal(err)
	}
	return n, b, ws.ID
}

func TestCheckEndpoint(t *testing.T) {
	extra, _ := url.Parse("http://127.0.0.1:9999")
	n := &Notifier{Extra: extra}
	for endpoint, ok := range map[string]bool{
		"https://fcm.googleapis.com/fcm/send/abc":            true,
		"https://updates.push.services.mozilla.com/wpush/v2": true,
		"https://web.push.apple.com/QGx":                     true,
		"https://wns2-par02p.notify.windows.com/w/?token=x":  true,
		"http://127.0.0.1:9999/send":                         true,
		"http://fcm.googleapis.com/fcm/send/abc":             false,
		"https://fcm.googleapis.com:8443/fcm/send/abc":       false,
		"https://evil.example/fcm.googleapis.com":            false,
		"https://fcm.googleapis.com.evil.example/x":          false,
		"https://push.apple.com.evil.example/x":              false,
		"https://user@fcm.googleapis.com/x":                  false,
		"http://127.0.0.1:1/send":                            false,
		"https://169.254.169.254/latest":                     false,
		"not a url":                                          false,
	} {
		if err := n.CheckEndpoint(endpoint); (err == nil) != ok {
			t.Errorf("CheckEndpoint(%q) = %v, want ok %v", endpoint, err, ok)
		}
	}
}

func TestServiceFromEnv(t *testing.T) {
	t.Setenv(ServiceEnv, "http://example.com")
	if _, err := ServiceFromEnv(); err == nil {
		t.Error("plain http on another host: want error")
	}
	t.Setenv(ServiceEnv, "http://127.0.0.1:4000")
	if u, err := ServiceFromEnv(); err != nil || u.Host != "127.0.0.1:4000" {
		t.Errorf("local = %v, %v", u, err)
	}
}

func TestKeysAreSavedOnce(t *testing.T) {
	n, _, _ := setup(t)
	ctx := context.Background()
	k1, err := n.Keys(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// A new notifier on the same store finds the same keys.
	n2 := New(n.Store, n.Secrets, n.Bus, "", nil)
	k2, err := n2.Keys(ctx)
	if err != nil || k2.Public() != k1.Public() {
		t.Fatalf("keys changed: %v", err)
	}
	if raw, _ := decodeKey(k1.Public()); len(raw) != 65 || raw[0] != 4 {
		t.Errorf("public key is not an uncompressed P-256 point")
	}
}

// A key an older build kept in the settings table moves to the secret
// store, so browsers that subscribed with it keep working.
func TestOldKeyMovesToSecretStore(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "tessaly.db")
	db, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	old, _ := NewKeys()
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.ExecContext(ctx, "INSERT INTO settings (name, value) VALUES ('push_vapid_key', ?)", []byte(old.String()))
	_ = raw.Close()
	if err != nil {
		t.Fatal(err)
	}

	secrets := secret.Local{Dir: t.TempDir(), NoKeychain: true}
	k, err := New(db, secrets, nil, "", nil).Keys(ctx)
	if err != nil || k.Public() != old.Public() {
		t.Fatalf("Keys = %v, want the old key", err)
	}
	if v, _ := secrets.Get(ctx, KeyName); v != old.String() {
		t.Error("the key is not in the secret store")
	}
	if v, _ := db.OldPushKey(ctx); v != "" {
		t.Error("the key is still in the settings table")
	}
}

func TestVAPIDHeader(t *testing.T) {
	k, _ := NewKeys()
	now := time.Unix(1_700_000_000, 0)
	h, err := k.authorization("https://fcm.googleapis.com/fcm/send/abc", "https://tessaly.dev", now)
	if err != nil {
		t.Fatal(err)
	}
	t1, k1, ok := strings.Cut(strings.TrimPrefix(h, "vapid t="), ", k=")
	if !ok || k1 != k.Public() {
		t.Fatalf("header = %q", h)
	}
	parts := strings.Split(t1, ".")
	claims, _ := decodeKey(parts[1])
	var c struct {
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
		Sub string `json:"sub"`
	}
	if err := json.Unmarshal(claims, &c); err != nil {
		t.Fatal(err)
	}
	if c.Aud != "https://fcm.googleapis.com" || c.Exp != now.Add(12*time.Hour).Unix() || c.Sub != "https://tessaly.dev" {
		t.Errorf("claims = %+v", c)
	}
	sig, _ := decodeKey(parts[2])
	raw, _ := decodeKey(k1)
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), raw)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(pub, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Error("signature does not verify")
	}
}

func TestNotifiesWhenWorkspaceNeedsYou(t *testing.T) {
	n, b, id := setup(t)
	ctx := context.Background()
	now := time.Now()
	n.now = func() time.Time { return now }

	n.handle(ctx, events.Event{Workspace: id, Kind: events.AgentWaiting, Data: map[string]string{"agent": "claude"}})
	// A second wait inside the quiet time sends nothing.
	n.handle(ctx, events.Event{Workspace: id, Kind: events.AgentWaiting, Data: map[string]string{"agent": "claude"}})
	n.handle(ctx, events.Event{Workspace: id, Kind: events.AgentTool, Data: map[string]string{"agent": "claude"}})
	n.handle(ctx, events.Event{Workspace: id, Kind: events.AgentApproval, Data: map[string]string{"agent": "claude"}})
	// The approval reset the quiet time.
	n.handle(ctx, events.Event{Workspace: id, Kind: events.AgentWaiting, Data: map[string]string{"agent": "claude"}})
	n.handle(ctx, events.Event{Workspace: id, Kind: events.AgentExited, Data: map[string]string{"agent": "claude", "exitCode": "0"}})
	n.handle(ctx, events.Event{Workspace: id, Kind: events.AgentExited, Data: map[string]string{"agent": "claude", "exitCode": "2"}})
	n.handle(ctx, events.Event{Workspace: id, Kind: events.WorkspaceFailed, Summary: "secret error text"})

	got := b.messages()
	want := []string{
		"claude is waiting for your reply",
		"claude is asking for your approval",
		"claude is waiting for your reply",
		"Ready to review",
		"claude failed with exit code 2",
		"The workspace could not be set up",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d messages: %+v", len(got), got)
	}
	for i, m := range got {
		if m.Body != want[i] || m.Title != "fix-login" || m.Workspace != id || m.Tag != "workspace-1" {
			t.Errorf("message %d = %+v, want body %q", i, m, want[i])
		}
	}
	h := b.header[0]
	if h.Get("Content-Encoding") != "aes128gcm" || h.Get("TTL") == "" || !strings.HasPrefix(h.Get("Authorization"), "vapid t=") ||
		h.Get("Topic") != "workspace1" {
		t.Errorf("headers = %v", h)
	}

	// After the quiet time, waiting notifies again.
	now = now.Add(Quiet + time.Second)
	n.handle(ctx, events.Event{Workspace: id, Kind: events.AgentWaiting, Data: map[string]string{"agent": "claude"}})
	if len(b.messages()) != len(want)+1 {
		t.Error("no notification after the quiet time")
	}

	// Each notification is in the activity log.
	log, err := n.Store.ActivityLog(ctx, id, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	sent := 0
	for _, a := range log {
		if a.Kind == string(events.PushSent) {
			sent++
		}
	}
	if sent != len(want)+1 {
		t.Errorf("activity has %d push.sent entries, want %d", sent, len(want)+1)
	}
}

func TestGoneBrowserIsRemoved(t *testing.T) {
	n, b, _ := setup(t)
	ctx := context.Background()
	b.status = http.StatusGone
	sent, err := n.Send(ctx, Message{Title: "t", Body: "b", Tag: "test"})
	if sent != 0 || err == nil {
		t.Fatalf("Send = %d, %v", sent, err)
	}
	subs, _ := n.Store.PushSubscriptions(ctx)
	if len(subs) != 0 {
		t.Errorf("subscription kept after 410: %+v", subs)
	}
}

func TestRedirectIsNotFollowed(t *testing.T) {
	n, b, _ := setup(t)
	hit := false
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit = true }))
	defer target.Close()
	b.srv.Config.Handler = http.RedirectHandler(target.URL, http.StatusTemporaryRedirect)
	if sent, _ := n.Send(context.Background(), Message{Tag: "test"}); sent != 0 || hit {
		t.Errorf("sent %d, redirect followed %v", sent, hit)
	}
}
