// SPDX-License-Identifier: Apache-2.0

package updates

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPick(t *testing.T) {
	tests := []struct {
		name    string
		tags    []string
		channel string
		want    string
	}{
		{"none", nil, Stable, ""},
		{"one line is both", []string{"v0.1.0", "v0.1.2", "v0.1.1"}, Stable, "v0.1.2"},
		{"one line beta", []string{"v0.1.0", "v0.1.2"}, Beta, "v0.1.2"},
		{"stable is the older line", []string{"v0.3.0", "v0.2.4", "v0.2.5", "v0.1.9"}, Stable, "v0.2.5"},
		{"beta is the newest line", []string{"v0.3.1", "v0.3.0", "v0.2.5"}, Beta, "v0.3.1"},
		{"release candidates never count", []string{"v0.3.0-rc.1", "v0.2.0"}, Beta, "v0.2.0"},
		{"only release candidates", []string{"v0.1.0-rc.1"}, Stable, ""},
		{"odd tags are skipped", []string{"latest", "0.9.0", "v1.2", "v0.1.0+meta", "v0.1.0"}, Stable, "v0.1.0"},
		{"majors compare", []string{"v1.0.0", "v0.9.3"}, Stable, "v0.9.3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Pick(tt.tags, tt.channel); got != tt.want {
				t.Errorf("Pick(%q, %s) = %q, want %q", tt.tags, tt.channel, got, tt.want)
			}
		})
	}
}

type memSettings struct {
	mu  sync.Mutex
	off bool
}

func (m *memSettings) UpdateCheck(context.Context) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.off, nil
}

func (m *memSettings) SetUpdateCheck(_ context.Context, on bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.off = !on
	return nil
}

// releases serves a release list and counts requests.
func releases(t *testing.T, body string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	return serve(t, "/releases", body)
}

// serve answers GET path with body and counts requests.
func serve(t *testing.T, path, body string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Errorf("request carried credentials: %v", r.Header)
		}
		if ua := r.Header.Get("User-Agent"); ua != "tessaly" {
			t.Errorf("User-Agent = %q, want tessaly", ua)
		}
		if r.URL.Path != path {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

const list = `[
  {"tag_name": "v0.3.0-rc.1", "draft": false},
  {"tag_name": "v0.3.0", "draft": true},
  {"tag_name": "v0.2.1", "draft": false},
  {"tag_name": "v0.2.0", "draft": false},
  {"tag_name": "v0.1.4", "draft": false}
]`

func TestCheckFindsNewerRelease(t *testing.T) {
	srv, _ := releases(t, list)
	// The draft v0.3.0 and the rc are skipped, so 0.2 is beta and 0.1 is stable.
	tests := []struct {
		channel, current, latest string
	}{
		{Stable, "v0.1.2", "v0.1.4"},
		{Beta, "v0.1.4", "v0.2.1"},
		{Beta, "v0.2.0", "v0.2.1"},
	}
	for _, tt := range tests {
		c := New(Options{Current: tt.current, Channel: tt.channel, URL: srv.URL, Settings: &memSettings{}})
		if err := c.check(context.Background()); err != nil {
			t.Fatal(err)
		}
		got := c.Status(context.Background())
		want := Status{Enabled: true, Channel: tt.channel, Current: tt.current, Latest: tt.latest, Available: true,
			ChangelogURL: "https://tessaly.dev/changelog/#" + tt.latest}
		if got != want {
			t.Errorf("Status() = %+v, want %+v", got, want)
		}
	}
}

func TestStatusNoNoticeWhenCurrentOrNewer(t *testing.T) {
	srv, _ := releases(t, list)
	for _, current := range []string{"v0.1.4", "v0.2.1", "v0.3.0-rc.1", "v1.0.0"} {
		c := New(Options{Current: current, URL: srv.URL, Settings: &memSettings{}})
		if err := c.check(context.Background()); err != nil {
			t.Fatal(err)
		}
		if s := c.Status(context.Background()); s.Available || s.ChangelogURL != "" {
			t.Errorf("current %s: Status() = %+v, want no notice", current, s)
		}
	}
}

func TestCheckFailsQuietly(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "rate limited", http.StatusForbidden)
	}))
	defer bad.Close()
	junk, _ := releases(t, `{"message": "not a list"}`)

	for _, url := range []string{bad.URL, junk.URL, "http://127.0.0.1:1/none"} {
		c := New(Options{Current: "v0.1.0", URL: url, Settings: &memSettings{}})
		if err := c.check(context.Background()); err == nil {
			t.Errorf("check(%s) = nil, want an error", url)
		}
		if s := c.Status(context.Background()); s.Available || s.Latest != "" {
			t.Errorf("check(%s): Status() = %+v, want nothing found", url, s)
		}
	}
}

func TestRunSkipsWhenOff(t *testing.T) {
	srv, hits := releases(t, list)
	cases := map[string]Options{
		"config off":  {Current: "v0.1.0", Off: true, Settings: &memSettings{}},
		"ui off":      {Current: "v0.1.0", Settings: &memSettings{off: true}},
		"dev build":   {Current: "dev", Settings: &memSettings{}},
		"sha version": {Current: "0ad44f0", Settings: &memSettings{}},
	}
	for name, opts := range cases {
		opts.URL = srv.URL
		opts.Every = time.Hour
		c := New(opts)
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		c.Run(ctx)
		cancel()
		if n := hits.Load(); n != 0 {
			t.Errorf("%s: %d requests, want none", name, n)
		}
		if s := c.Status(context.Background()); s.Available || s.Latest != "" {
			t.Errorf("%s: Status() = %+v, want no notice", name, s)
		}
	}
}

func TestSetEnabledWakesRun(t *testing.T) {
	srv, hits := releases(t, list)
	settings := &memSettings{off: true}
	c := New(Options{Current: "v0.1.0", URL: srv.URL, Settings: settings, Every: time.Hour})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.Run(ctx)

	if err := c.SetEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for !c.Status(ctx).Available {
		if time.Now().After(deadline) {
			t.Fatalf("no check after turning on; %d requests", hits.Load())
		}
		time.Sleep(10 * time.Millisecond)
	}

	if err := c.SetEnabled(ctx, false); err != nil {
		t.Fatal(err)
	}
	if s := c.Status(ctx); s.Enabled || s.Available || s.Latest != "" {
		t.Errorf("Status() after off = %+v, want no notice", s)
	}
}

func TestSetEnabledLockedByConfig(t *testing.T) {
	c := New(Options{Current: "v0.1.0", Off: true, Settings: &memSettings{}})
	if err := c.SetEnabled(context.Background(), true); !errors.Is(err, ErrLocked) {
		t.Errorf("SetEnabled(true) = %v, want ErrLocked", err)
	}
	if err := c.SetEnabled(context.Background(), false); err != nil {
		t.Errorf("SetEnabled(false) = %v, want nil", err)
	}
	if s := c.Status(context.Background()); !s.Locked || s.Enabled {
		t.Errorf("Status() = %+v, want locked and off", s)
	}
}

func TestURLFromEnv(t *testing.T) {
	tests := []struct {
		value, want, wantErr string
	}{
		{"", DefaultURL, ""},
		{"https://example.com/releases", "https://example.com/releases", ""},
		{"http://127.0.0.1:9000/releases", "http://127.0.0.1:9000/releases", ""},
		{"http://localhost:9000/r", "http://localhost:9000/r", ""},
		{"http://example.com/releases", "", "https"},
		{"file:///etc/passwd", "", URLEnv},
		{"not a url", "", "not a URL"},
	}
	for _, tt := range tests {
		t.Setenv(URLEnv, tt.value)
		got, err := URLFromEnv()
		if tt.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("URLFromEnv(%q) err = %v, want %q", tt.value, err, tt.wantErr)
			}
			continue
		}
		if err != nil || got != tt.want {
			t.Errorf("URLFromEnv(%q) = %q, %v; want %q", tt.value, got, err, tt.want)
		}
	}
}

const nightlyList = `[
  {"tag_name": "nightly-20261129-ffff000", "draft": true},
  {"tag_name": "nightly-20261128-abc1234", "draft": false},
  {"tag_name": "v0.1.0", "draft": false},
  {"tag_name": "nightly-20261127-0123456", "draft": false}
]`

func TestNightly(t *testing.T) {
	srv, _ := serve(t, "/releases", nightlyList)
	tests := []struct {
		current   string
		available bool
	}{
		{"v0.0.0-nightly.20261128.abc1234", false},
		{"v0.0.0-nightly.20261128.abc1234def5678", false},
		{"v0.0.0-nightly.20261127.0123456", true},
		// A release build on the nightly channel moves to nightly.
		{"v0.1.0", true},
	}
	for _, tt := range tests {
		c := New(Options{Current: tt.current, Channel: Nightly, URL: srv.URL, Settings: &memSettings{}})
		if err := c.check(context.Background()); err != nil {
			t.Fatal(err)
		}
		s := c.Status(context.Background())
		if s.Latest != "abc1234" || s.Available != tt.available {
			t.Errorf("%s: Status() = %+v, want latest abc1234, available %v", tt.current, s, tt.available)
		}
		if tt.available && s.ChangelogURL != NightlyURL {
			t.Errorf("%s: link = %q, want %q", tt.current, s.ChangelogURL, NightlyURL)
		}
	}
}

func TestNightlyIgnoresOddTags(t *testing.T) {
	for _, body := range []string{
		`[{"tag_name": "nightly", "draft": false}]`,
		`[{"tag_name": "nightly-20261128-../../evil", "draft": false}]`,
		`[{"tag_name": "nightly-20261128-ABC1234", "draft": false}]`,
		`[{"tag_name": "v0.1.0", "draft": false}]`,
		`[]`,
	} {
		srv, _ := serve(t, "/releases", body)
		c := New(Options{Current: "v0.1.0", Channel: Nightly, URL: srv.URL, Settings: &memSettings{}})
		_ = c.check(context.Background())
		if s := c.Status(context.Background()); s.Available || s.Latest != "" {
			t.Errorf("check(%s): Status() = %+v, want nothing found", body, s)
		}
	}
}

func TestNightlyCommit(t *testing.T) {
	for v, want := range map[string]string{
		"v0.0.0-nightly.20261128.abc1234": "abc1234",
		"v0.1.0":                          "",
		"v0.1.0-rc.1":                     "",
		"v0.0.0-nightly.20261128":         "",
		"v0.0.0-nightly.20261128.XYZ":     "",
		"dev":                             "",
	} {
		if got := nightlyCommit(v); got != want {
			t.Errorf("nightlyCommit(%q) = %q, want %q", v, got, want)
		}
	}
}
