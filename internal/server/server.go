// SPDX-License-Identifier: Apache-2.0

// Package server runs the Tessaly HTTP server. It serves a health endpoint,
// the embedded UI and the API under /api/v1/, and only ever listens on 127.0.0.1.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tessaly-dev/tessaly/internal/auth"
	"github.com/tessaly-dev/tessaly/internal/chat"
	"github.com/tessaly-dev/tessaly/internal/checkpoint"
	"github.com/tessaly-dev/tessaly/internal/checks"
	"github.com/tessaly-dev/tessaly/internal/config"
	"github.com/tessaly-dev/tessaly/internal/forge"
	"github.com/tessaly-dev/tessaly/internal/linear"
	"github.com/tessaly-dev/tessaly/internal/prices"
	"github.com/tessaly-dev/tessaly/internal/push"
	"github.com/tessaly-dev/tessaly/internal/secret"
	"github.com/tessaly-dev/tessaly/internal/store"
	"github.com/tessaly-dev/tessaly/internal/updates"
	"github.com/tessaly-dev/tessaly/internal/version"
	"github.com/tessaly-dev/tessaly/internal/workspace"
)

// DefaultPort is the port "tess serve" uses when none is given.
const DefaultPort = 7777

// loopback is the address Tessaly binds to by default. Remote access goes
// through an SSH tunnel, a VPN or a reverse proxy. A container needs a wider
// bind to publish its port, which "tess serve --listen" allows. The Host check
// still only accepts 127.0.0.1, localhost and the public_url host, whatever
// the bind.
const loopback = "127.0.0.1"

// DefaultListen is the address "tess serve" binds to when none is given.
const DefaultListen = loopback

// Addr returns the address to listen on for an IP and a port, or an error if
// the IP is not a plain IP address or the port is out of range.
func Addr(listen string, port int) (string, error) {
	if port < 1 || port > 65535 {
		return "", fmt.Errorf("port %d out of range 1-65535", port)
	}
	ip, err := netip.ParseAddr(listen)
	if err != nil || ip.Zone() != "" {
		return "", fmt.Errorf("listen address %q is not an IP address", listen)
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(port)), nil
}

// IsLoopback reports whether listen only accepts connections from this machine.
func IsLoopback(listen string) bool {
	ip, err := netip.ParseAddr(listen)
	return err == nil && ip.IsLoopback()
}

// Config holds what the HTTP handler needs.
type Config struct {
	// Port is the port the server listens on. The Host check uses it.
	Port int
	// PublicURL is the public_url from config.toml, or nil. The Host check
	// also accepts its host.
	PublicURL *url.URL
	// UI holds the built web UI. It may be empty when the UI has not been built.
	UI fs.FS
	// Auth checks sign-in for the API.
	Auth *auth.Auth
	// Store holds repos and other state.
	Store *store.Store
	// Workspaces creates and archives workspaces and runs their agents.
	Workspaces *workspace.Manager
	// Agents are the agent CLIs from config.toml, by name. Agents added in
	// the UI live in Store.
	Agents map[string]config.Agent
	// Forge is the code host that opens pull requests.
	Forge forge.CodeHost
	// Issues reads issues to start workspaces from.
	Issues forge.Tracker
	// Changes lists open pull requests to start workspaces from.
	Changes forge.Changes
	// Secrets keeps API keys, such as Linear's.
	Secrets secret.Store
	// LinearURL is the URL of Linear's API, empty for the real one.
	LinearURL string
	// Checks keeps the status of pull requests.
	Checks *checks.Watcher
	// Updates looks for new Tessaly releases.
	Updates *updates.Checker
	// Checkpoints takes and restores snapshots of workspace files.
	Checkpoints *checkpoint.Taker
	// Prices is the token price table for cost estimates.
	Prices prices.Table
	// Push sends notifications to subscribed browsers.
	Push *push.Notifier
}

// Handler returns the HTTP handler for cfg.
func Handler(cfg Config) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", health)
	mux.Handle("/", uiHandler(cfg.UI))

	// Sign-in and sign-out are the only API routes open without a session.
	mux.HandleFunc("GET /api/v1/login", cfg.Auth.LoginOptions)
	mux.HandleFunc("POST /api/v1/login", cfg.Auth.Login)
	mux.HandleFunc("POST /api/v1/login/passkey/begin", cfg.Auth.PasskeyLoginBegin)
	mux.HandleFunc("POST /api/v1/login/passkey/finish", cfg.Auth.PasskeyLoginFinish)
	mux.HandleFunc("POST /api/v1/logout", cfg.Auth.Logout)

	api := http.NewServeMux()
	api.HandleFunc("GET /api/v1/session", session)
	api.HandleFunc("GET /api/v1/passkeys", cfg.Auth.ListPasskeys)
	api.HandleFunc("POST /api/v1/passkeys/register/begin", cfg.Auth.RegisterBegin)
	api.HandleFunc("POST /api/v1/passkeys/register/finish", cfg.Auth.RegisterFinish)
	api.HandleFunc("POST /api/v1/passkeys/verify/begin", cfg.Auth.VerifyBegin)
	api.HandleFunc("POST /api/v1/passkeys/verify/finish", cfg.Auth.VerifyFinish)
	api.HandleFunc("DELETE /api/v1/passkeys/{id}", cfg.Auth.DeletePasskey)
	api.HandleFunc("GET /api/v1/reset-notice", cfg.Auth.ResetNotice)
	api.HandleFunc("DELETE /api/v1/reset-notice", cfg.Auth.DismissResetNotice)
	repos := repoHandlers{store: cfg.Store, addMu: &sync.Mutex{}}
	api.HandleFunc("GET /api/v1/repos", repos.list)
	api.HandleFunc("POST /api/v1/repos", repos.add)
	api.HandleFunc("DELETE /api/v1/repos/{id}", repos.remove)
	api.HandleFunc("GET /api/v1/repos/{id}/branches", repos.branches)
	issues := issueHandlers{store: cfg.Store, tracker: cfg.Issues}
	api.HandleFunc("GET /api/v1/repos/{id}/issues", issues.list)
	api.HandleFunc("GET /api/v1/repos/{id}/issues/{ref}", issues.get)
	api.HandleFunc("GET /api/v1/repos/{id}/pulls", pullHandlers{store: cfg.Store, changes: cfg.Changes}.list)
	lin := linearHandlers{store: cfg.Store, keys: cfg.Secrets, client: linear.Client{URL: cfg.LinearURL}}
	api.HandleFunc("GET /api/v1/extensions/linear", lin.get)
	// The key lets Tessaly read your Linear issues, so changing the
	// extension or its key needs a fresh passkey check once a passkey
	// exists.
	api.Handle("PUT /api/v1/extensions/linear", cfg.Auth.RequireFreshIfPasskeys(http.HandlerFunc(lin.set)))
	api.Handle("PUT /api/v1/extensions/linear/key", cfg.Auth.RequireFreshIfPasskeys(http.HandlerFunc(lin.setKey)))
	api.HandleFunc("DELETE /api/v1/extensions/linear/key", lin.removeKey)
	api.HandleFunc("GET /api/v1/linear/issues", lin.issues)
	api.HandleFunc("GET /api/v1/linear/issues/{ref}", lin.issue)
	perms := &permissionHandlers{store: cfg.Store, fresh: cfg.Auth.FreshIfPasskeys}
	ws := workspaceHandlers{perms: perms, store: cfg.Store, manager: cfg.Workspaces, forge: cfg.Forge, changes: cfg.Changes, checks: cfg.Checks}
	perms.ws = ws
	api.HandleFunc("GET /api/v1/permissions", perms.getDefault)
	api.HandleFunc("PUT /api/v1/permissions", perms.setDefault)
	api.HandleFunc("PUT /api/v1/workspaces/{id}/permissions", perms.setWorkspace)
	api.HandleFunc("GET /api/v1/workspaces", ws.list)
	api.HandleFunc("POST /api/v1/workspaces", ws.create)
	api.HandleFunc("POST /api/v1/workspaces/{id}/archive", ws.archive)
	api.HandleFunc("GET /api/v1/workspaces/{id}/diff", ws.diff)
	api.HandleFunc("POST /api/v1/workspaces/{id}/ship", ws.ship)

	sc := scriptHandlers{store: cfg.Store, ws: ws}
	api.HandleFunc("GET /api/v1/repos/{id}/scripts", sc.get)
	// Saving or trusting scripts lets them run code on this machine, so it
	// needs a fresh passkey check, like adding an agent.
	api.Handle("PUT /api/v1/repos/{id}/scripts", cfg.Auth.RequireFreshIfPasskeys(http.HandlerFunc(sc.save)))
	api.Handle("POST /api/v1/repos/{id}/scripts/trust", cfg.Auth.RequireFreshIfPasskeys(http.HandlerFunc(sc.trust)))
	api.HandleFunc("POST /api/v1/workspaces/{id}/scripts/{name}/run", sc.run)
	api.HandleFunc("POST /api/v1/workspaces/{id}/scripts/stop", sc.stop)
	api.HandleFunc("GET /api/v1/workspaces/{id}/scripts/terminal", sc.terminal)
	act := activityHandlers{ws: ws, checkpoints: cfg.Checkpoints}
	api.HandleFunc("GET /api/v1/workspaces/{id}/activity", act.activity)
	api.HandleFunc("GET /api/v1/workspaces/{id}/checkpoints", act.list)
	api.HandleFunc("POST /api/v1/workspaces/{id}/checkpoints/{cp}/restore", act.restore)
	agents := agentHandlers{agents: cfg.Agents, store: cfg.Store, ws: ws}
	api.HandleFunc("GET /api/v1/agents", agents.list)
	api.HandleFunc("GET /api/v1/agents/presets", agents.presets)
	// An agent is a command Tessaly runs on this machine, so changing one
	// needs a fresh passkey check once a passkey exists.
	api.Handle("POST /api/v1/agents", cfg.Auth.RequireFreshIfPasskeys(http.HandlerFunc(agents.add)))
	api.Handle("PUT /api/v1/agents/{name}", cfg.Auth.RequireFreshIfPasskeys(http.HandlerFunc(agents.update)))
	api.Handle("DELETE /api/v1/agents/{name}", cfg.Auth.RequireFreshIfPasskeys(http.HandlerFunc(agents.remove)))
	priceTable := priceHandlers{table: cfg.Prices}
	api.HandleFunc("GET /api/v1/prices", priceTable.list)
	api.HandleFunc("PUT /api/v1/prices/{model}", priceTable.set)
	api.HandleFunc("DELETE /api/v1/prices/{model}", priceTable.remove)
	api.HandleFunc("POST /api/v1/workspaces/{id}/start", agents.start)
	api.HandleFunc("POST /api/v1/workspaces/{id}/resume", agents.resume)
	api.HandleFunc("POST /api/v1/workspaces/{id}/stop", agents.stop)
	api.HandleFunc("GET /api/v1/workspaces/{id}/output", agents.output)
	api.HandleFunc("GET /api/v1/workspaces/{id}/terminal", agents.terminal)
	ch := chatHandlers{ws: ws}
	api.HandleFunc("GET /api/v1/workspaces/{id}/chat", ch.stream)
	api.HandleFunc("POST /api/v1/workspaces/{id}/chat/messages", ch.send)
	api.HandleFunc("POST /api/v1/workspaces/{id}/chat/answer", ch.answer(false))
	// "Always allow" lets the agent act without asking again, so it needs a
	// fresh passkey check once a passkey exists.
	api.Handle("POST /api/v1/workspaces/{id}/chat/answer-always", cfg.Auth.RequireFreshIfPasskeys(ch.answer(true)))
	api.HandleFunc("POST /api/v1/workspaces/{id}/chat/cancel", ch.cancel)
	api.HandleFunc("POST /api/v1/workspaces/{id}/chat/mode", ch.choose((*chat.Session).SetMode))
	api.HandleFunc("POST /api/v1/workspaces/{id}/chat/model", ch.choose((*chat.Session).SetModel))
	up := updateHandlers{checker: cfg.Updates}
	api.HandleFunc("GET /api/v1/updates", up.status)
	api.HandleFunc("PUT /api/v1/updates", up.set)
	pu := pushHandlers{store: cfg.Store, notifier: cfg.Push}
	api.HandleFunc("GET /api/v1/push", pu.status)
	api.HandleFunc("POST /api/v1/push/browsers", pu.subscribe)
	api.HandleFunc("DELETE /api/v1/push/browsers/{id}", pu.remove)
	api.HandleFunc("POST /api/v1/push/test", pu.test)
	// Every other API path needs a session too, so unknown paths answer 401
	// to callers who are not signed in, and 404 to those who are.
	mux.Handle("/api/", cfg.Auth.Require(api))

	// CrossOriginProtection rejects state-changing requests that a browser
	// sends from another site, which stops CSRF against the local API.
	csrf := http.NewCrossOriginProtection()
	return securityHeaders(hostCheck(cfg.Port, cfg.PublicURL, csrf.Handler(mux)))
}

// Serve serves h on ln until ctx ends, then shuts down within 5 seconds.
func Serve(ctx context.Context, ln net.Listener, h http.Handler) error {
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()

	select {
	case err := <-errc:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}

type healthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version"`
}

// session replies 200 to a signed-in caller. The UI uses it to decide whether
// to show the sign-in form.
func session(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(`{"signedIn":true}` + "\n"))
}

func health(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(healthResponse{Status: "ok", Version: version.Version})
}

// uiHandler serves files from ui. It indexes the files once at start, so a
// request can only ever reach a file that is in the bundle. Folders are never
// listed and dotfiles are never served.
func uiHandler(ui fs.FS) http.Handler {
	files := indexFiles(ui)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}

		file, ok := files[name]
		if !ok {
			if name == "index.html" {
				http.Error(w, "UI not built. Run: make ui", http.StatusServiceUnavailable)
				return
			}
			http.NotFound(w, r)
			return
		}
		http.ServeFileFS(w, r, ui, file)
	})
}

// indexFiles returns every regular file in ui, keyed by its path, leaving out
// anything under a dotfile or dot folder.
func indexFiles(ui fs.FS) map[string]string {
	files := make(map[string]string)
	_ = fs.WalkDir(ui, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // Skip unreadable entries; the bundle is read-only.
		}
		if p != "." && hasDotSegment(p) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			files[p] = p
		}
		return nil
	})
	return files
}

func hasDotSegment(name string) bool {
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") {
			return true
		}
	}
	return false
}

// hostCheck rejects requests whose Host header is not this server. This blocks
// DNS rebinding, where a web page on another site resolves its own name to
// 127.0.0.1 to reach the local API. public, when set, is the one other host
// it accepts.
func hostCheck(port int, public *url.URL, next http.Handler) http.Handler {
	p := strconv.Itoa(port)
	allowed := map[string]bool{
		net.JoinHostPort(loopback, p):    true,
		net.JoinHostPort("localhost", p): true,
	}
	if public != nil {
		allowed[strings.ToLower(public.Host)] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowed[strings.ToLower(r.Host)] {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// csp allows scripts only from this origin. Styles may also be inline,
// because the terminal (xterm.js) sets colours and sizes with inline styles.
// Inline styles cannot run code.
const csp = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"base-uri 'none'; form-action 'self'; frame-ancestors 'none'; object-src 'none'"

const permissionsPolicy = "camera=(), microphone=(), geolocation=(), usb=(), payment=(), " +
	"publickey-credentials-create=(self), publickey-credentials-get=(self)"

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		// Turn off browser features the UI never uses. Passkeys stay on for
		// this origin only.
		h.Set("Permissions-Policy", permissionsPolicy)
		next.ServeHTTP(w, r)
	})
}
