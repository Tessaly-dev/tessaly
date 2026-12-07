// SPDX-License-Identifier: Apache-2.0

// Package linear reads issues from Linear, so you can start a workspace
// from one. Linear has no official CLI, so Tessaly calls its GraphQL API
// with your personal API key. It only reads.
package linear

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/tessaly-dev/tessaly/internal/forge"
)

// DefaultURL is Linear's GraphQL endpoint.
const DefaultURL = "https://api.linear.app/graphql"

const (
	// maxIssues caps how many issues a list returns.
	maxIssues = 30
	// maxReply caps how much of a reply Tessaly reads.
	maxReply = 1 << 20
	// maxQuery caps a search.
	maxQuery = 200
	timeout  = 30 * time.Second
)

var (
	// ErrNoKey means no Linear API key is saved.
	ErrNoKey = errors.New("add a Linear API key in Settings, Extensions first")
	// ErrBadRef means an issue key is not one Linear uses, such as ENG-12.
	ErrBadRef = errors.New("that is not a Linear issue key, such as ENG-12")
	// ErrNotFound means Linear has no such issue, or the key cannot see it.
	ErrNotFound = errors.New("no such Linear issue")
	// ErrBadKey means Linear refused the API key.
	ErrBadKey = errors.New("the API key was refused by Linear. Check it in Settings, Extensions")
)

// refRE is a Linear issue key: a team key, a dash and a number.
var refRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,9}-[1-9][0-9]{0,8}$`)

// teamRE is a Linear team key.
var teamRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,9}$`)

// ValidTeam reports whether team is empty or a Linear team key.
func ValidTeam(team string) bool { return team == "" || teamRE.MatchString(team) }

// Client calls Linear's API.
type Client struct {
	// URL is the GraphQL endpoint. Empty means DefaultURL.
	URL string
	// HTTP sends the calls. Nil means a client with a 30 second timeout.
	HTTP *http.Client
}

// node is an issue as Linear returns it.
type node struct {
	Identifier  string `json:"identifier"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	Description string `json:"description"`
}

func (n node) issue() forge.Issue {
	return forge.Issue{Ref: n.Identifier, Label: n.Identifier, Title: n.Title, URL: n.URL, Body: n.Description}
}

const listQuery = `query Issues($first: Int!, $filter: IssueFilter) {
  issues(first: $first, filter: $filter, orderBy: updatedAt) {
    nodes { identifier title url }
  }
}`

const issueQuery = `query Issue($id: String!) {
  issue(id: $id) { identifier title url description }
}`

// Issues lists up to 30 open issues, most recently updated first. team, if
// set, keeps only that team's issues. A query that is an issue key returns
// that issue, and any other query matches words in the title.
func (c Client) Issues(ctx context.Context, key, team, query string) ([]forge.Issue, error) {
	if !ValidTeam(team) {
		return nil, fmt.Errorf("%q is not a Linear team key", team)
	}
	query = strings.TrimSpace(query)
	if len(query) > maxQuery {
		query = query[:maxQuery]
	}
	if refRE.MatchString(query) {
		is, err := c.Issue(ctx, key, query)
		if errors.Is(err, ErrNotFound) {
			return []forge.Issue{}, nil
		}
		if err != nil {
			return nil, err
		}
		is.Body = ""
		return []forge.Issue{is}, nil
	}
	filter := map[string]any{
		"state": map[string]any{"type": map[string]any{"nin": []string{"completed", "canceled"}}},
	}
	if team != "" {
		filter["team"] = map[string]any{"key": map[string]any{"eqIgnoreCase": team}}
	}
	if query != "" {
		filter["title"] = map[string]any{"containsIgnoreCase": query}
	}
	var data struct {
		Issues struct {
			Nodes []node `json:"nodes"`
		} `json:"issues"`
	}
	if err := c.call(ctx, key, listQuery, map[string]any{"first": maxIssues, "filter": filter}, &data); err != nil {
		return nil, err
	}
	list := []forge.Issue{}
	for _, n := range data.Issues.Nodes {
		if len(list) == maxIssues {
			break
		}
		if is, err := forge.CleanIssue(n.issue(), false); err == nil {
			list = append(list, is)
		}
	}
	return list, nil
}

// Issue reads one issue by its key, such as ENG-12.
func (c Client) Issue(ctx context.Context, key, ref string) (forge.Issue, error) {
	ref = strings.ToUpper(strings.TrimSpace(ref))
	if !refRE.MatchString(ref) {
		return forge.Issue{}, ErrBadRef
	}
	var data struct {
		Issue *node `json:"issue"`
	}
	if err := c.call(ctx, key, issueQuery, map[string]any{"id": ref}, &data); err != nil {
		return forge.Issue{}, err
	}
	if data.Issue == nil {
		return forge.Issue{}, fmt.Errorf("%w: %s", ErrNotFound, ref)
	}
	return forge.CleanIssue(data.Issue.issue(), true)
}

// call posts one GraphQL query and decodes its data into out.
func (c Client) call(ctx context.Context, key, query string, vars map[string]any, out any) error {
	if key == "" {
		return ErrNoKey
	}
	body, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		return err
	}
	url := c.URL
	if url == "" {
		url = DefaultURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	// Personal API keys go in the header as they are, with no "Bearer".
	req.Header.Set("Authorization", key)
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: timeout}
	}
	res, err := hc.Do(req)
	if err != nil {
		// The error names the URL, never the key.
		return fmt.Errorf("linear: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxReply))
	if err != nil {
		return fmt.Errorf("linear: %w", err)
	}
	var reply struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message    string `json:"message"`
			Extensions struct {
				Code string `json:"code"`
			} `json:"extensions"`
		} `json:"errors"`
	}
	_ = json.Unmarshal(raw, &reply)
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden ||
		(len(reply.Errors) > 0 && reply.Errors[0].Extensions.Code == "AUTHENTICATION_ERROR") {
		return ErrBadKey
	}
	if len(reply.Errors) > 0 {
		return fmt.Errorf("linear: %s", clip(reply.Errors[0].Message, 300))
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("linear answered %s", res.Status)
	}
	if err := json.Unmarshal(reply.Data, out); err != nil {
		return fmt.Errorf("linear: bad reply: %w", err)
	}
	return nil
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// keyRE is a plausible Linear API key: letters, digits, _ and -.
var keyRE = regexp.MustCompile(`^[A-Za-z0-9_-]{10,200}$`)

// ValidKey reports whether key looks like a Linear API key, so nothing
// odd reaches a header or the key store.
func ValidKey(key string) bool { return keyRE.MatchString(key) }

// URLEnv overrides Linear's API URL, for tests.
const URLEnv = "TESSALY_LINEAR_URL"

// KeyName is the name the API key is saved under in the secret store.
const KeyName = "linear-api-key"

// URLFromEnv returns the API URL from URLEnv, or DefaultURL. Only https,
// or http on this machine, is allowed, so the key never crosses a network
// in the clear.
func URLFromEnv() (string, error) {
	raw := os.Getenv(URLEnv)
	if raw == "" {
		return DefaultURL, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("%s %q is not a URL", URLEnv, raw)
	}
	local := u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost"
	if u.Scheme != "https" && (u.Scheme != "http" || !local) {
		return "", fmt.Errorf("%s must use https, or http on 127.0.0.1", URLEnv)
	}
	return raw, nil
}
