// SPDX-License-Identifier: Apache-2.0

package linear

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeLinear answers every call with reply and records the last request.
func fakeLinear(t *testing.T, status int, reply string) (Client, *map[string]any, *string) {
	t.Helper()
	var got map[string]any
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	return Client{URL: srv.URL}, &got, &auth
}

func TestIssues(t *testing.T) {
	c, got, auth := fakeLinear(t, 200, `{"data":{"issues":{"nodes":[`+
		`{"identifier":"ENG-12","title":"Fix login","url":"https://linear.app/acme/issue/ENG-12/fix-login"},`+
		`{"identifier":"ENG-9","title":"Bad","url":"javascript:alert(1)"}]}}}`)
	list, err := c.Issues(context.Background(), "lin_api_x", "eng", `login"}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Label != "ENG-12" || list[0].Ref != "ENG-12" {
		t.Fatalf("list = %+v", list)
	}
	if *auth != "lin_api_x" {
		t.Errorf("Authorization = %q", *auth)
	}
	vars, _ := json.Marshal((*got)["variables"])
	for _, want := range []string{`"eqIgnoreCase":"eng"`, `"containsIgnoreCase":"login\"}"`, `"nin":["completed","canceled"]`, `"first":30`} {
		if !strings.Contains(string(vars), want) {
			t.Errorf("variables %s lack %s", vars, want)
		}
	}
}

func TestIssuesByKey(t *testing.T) {
	c, got, _ := fakeLinear(t, 200, `{"data":{"issue":{"identifier":"ENG-12","title":"Fix","url":"https://linear.app/a/issue/ENG-12","description":"Body"}}}`)
	list, err := c.Issues(context.Background(), "k", "", " eng-12 ")
	if err != nil || len(list) != 1 || list[0].Body != "" {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if v := (*got)["variables"].(map[string]any)["id"]; v != "ENG-12" {
		t.Errorf("id = %v", v)
	}
}

func TestIssue(t *testing.T) {
	c, _, _ := fakeLinear(t, 200, `{"data":{"issue":{"identifier":"ENG-12","title":"Fix","url":"https://linear.app/a/issue/ENG-12","description":"Steps"}}}`)
	is, err := c.Issue(context.Background(), "k", "ENG-12")
	if err != nil || is.Body != "Steps" || is.URL != "https://linear.app/a/issue/ENG-12" {
		t.Fatalf("issue = %+v, %v", is, err)
	}
	c, _, _ = fakeLinear(t, 200, `{"data":{"issue":null}}`)
	if _, err := c.Issue(context.Background(), "k", "ENG-1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing issue err = %v", err)
	}
}

func TestErrors(t *testing.T) {
	ctx := context.Background()
	if _, err := (Client{URL: "http://127.0.0.1:1"}).Issue(ctx, "", "ENG-1"); !errors.Is(err, ErrNoKey) {
		t.Errorf("no key: %v", err)
	}
	for _, ref := range []string{"", "12", "ENG-0", "-ENG-1", "ENG-1 x", "ENG-1\nx"} {
		if _, err := (Client{URL: "http://127.0.0.1:1"}).Issue(ctx, "k", ref); !errors.Is(err, ErrBadRef) {
			t.Errorf("Issue(%q) err = %v", ref, err)
		}
	}
	if _, err := (Client{URL: "http://127.0.0.1:1"}).Issues(ctx, "k", "a b", ""); err == nil {
		t.Error("bad team accepted")
	}
	c, _, _ := fakeLinear(t, 401, `{}`)
	if _, err := c.Issues(ctx, "k", "", ""); !errors.Is(err, ErrBadKey) {
		t.Errorf("401: %v", err)
	}
	c, _, _ = fakeLinear(t, 200, `{"errors":[{"message":"Authentication required","extensions":{"code":"AUTHENTICATION_ERROR"}}]}`)
	if _, err := c.Issues(ctx, "k", "", ""); !errors.Is(err, ErrBadKey) {
		t.Errorf("auth error: %v", err)
	}
	c, _, _ = fakeLinear(t, 500, `oops`)
	if _, err := c.Issues(ctx, "secret-key", "", ""); err == nil || strings.Contains(err.Error(), "secret-key") {
		t.Errorf("500: %v", err)
	}
}

func TestURLFromEnv(t *testing.T) {
	for raw, ok := range map[string]bool{"": true, "https://x.test/graphql": true, "http://127.0.0.1:9/g": true, "http://x.test/g": false, "ftp://x": false} {
		t.Setenv(URLEnv, raw)
		if _, err := URLFromEnv(); (err == nil) != ok {
			t.Errorf("URLFromEnv(%q) err = %v", raw, err)
		}
	}
}
