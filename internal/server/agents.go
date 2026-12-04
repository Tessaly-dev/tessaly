// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/tessaly-dev/tessaly/internal/agent"
	"github.com/tessaly-dev/tessaly/internal/chat"
	"github.com/tessaly-dev/tessaly/internal/config"
	"github.com/tessaly-dev/tessaly/internal/ptyx"
	"github.com/tessaly-dev/tessaly/internal/store"
	"github.com/tessaly-dev/tessaly/internal/workspace"
)

type agentInfo struct {
	Name    string   `json:"name"`
	Command []string `json:"command"`
	Resume  []string `json:"resume,omitempty"`
	// Chat is true for an agent that speaks ACP.
	Chat bool `json:"chat,omitempty"`
	// Source is "config" for agents from config.toml, which only change
	// there, and "ui" for agents added in the UI.
	Source string `json:"source"`
}

type agentHandlers struct {
	// agents are the agents from config.toml. They win over UI agents with
	// the same name.
	agents map[string]config.Agent
	store  *store.Store
	ws     workspaceHandlers
}

// find returns the agent called name, from config.toml or the UI. Every
// lookup reads the store, so UI changes apply without a restart.
func (h agentHandlers) find(ctx context.Context, name string) (config.Agent, bool, error) {
	if a, ok := h.agents[name]; ok {
		return a, true, nil
	}
	a, err := h.store.AgentByName(ctx, name)
	if errors.Is(err, store.ErrNotFound) {
		return config.Agent{}, false, nil
	}
	if err != nil {
		return config.Agent{}, false, err
	}
	return config.Agent{Command: a.Command, Resume: a.Resume, Chat: a.Chat}, true, nil
}

func (h agentHandlers) list(w http.ResponseWriter, r *http.Request) {
	saved, err := h.store.Agents(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	list := make([]agentInfo, 0, len(h.agents)+len(saved))
	for name, a := range h.agents {
		list = append(list, agentInfo{Name: name, Command: a.Command, Resume: a.Resume, Chat: a.Chat, Source: "config"})
	}
	for _, a := range saved {
		if _, shadowed := h.agents[a.Name]; !shadowed {
			list = append(list, agentInfo{Name: a.Name, Command: a.Command, Resume: a.Resume, Chat: a.Chat, Source: "ui"})
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	writeJSON(w, http.StatusOK, list)
}

// presets lists the agent CLIs Tessaly knows, with where each one is
// installed, so the UI can offer the installed ones in one click.
func (h agentHandlers) presets(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, agent.Detect(nil))
}

type agentBody struct {
	Name    string   `json:"name"`
	Command []string `json:"command"`
	Resume  []string `json:"resume"`
	Chat    bool     `json:"chat"`
}

// add saves a new agent from the UI. The route needs a fresh passkey check
// once a passkey exists, because an agent is a command Tessaly will run.
func (h agentHandlers) add(w http.ResponseWriter, r *http.Request) {
	var body agentBody
	if !readJSON(w, r, &body) {
		return
	}
	a, ok := h.checkBody(w, body)
	if !ok {
		return
	}
	if _, inConfig := h.agents[a.Name]; inConfig {
		writeError(w, http.StatusConflict, "an agent with that name is set in config.toml")
		return
	}
	err := h.store.AddAgent(r.Context(), a)
	if errors.Is(err, store.ErrExists) {
		writeError(w, http.StatusConflict, "an agent with that name already exists")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	slog.Info("agent added", "name", a.Name, "command", a.Command, "resume", a.Resume, "chat", a.Chat)
	writeJSON(w, http.StatusCreated, agentInfo{Name: a.Name, Command: a.Command, Resume: a.Resume, Chat: a.Chat, Source: "ui"})
}

// update replaces the commands of an agent added in the UI.
func (h agentHandlers) update(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if _, inConfig := h.agents[name]; inConfig {
		writeError(w, http.StatusConflict, "this agent is set in config.toml. Change it there")
		return
	}
	var body agentBody
	if !readJSON(w, r, &body) {
		return
	}
	if body.Name != "" && body.Name != name {
		writeError(w, http.StatusBadRequest, "an agent cannot be renamed. Add a new one instead")
		return
	}
	body.Name = name
	a, ok := h.checkBody(w, body)
	if !ok {
		return
	}
	err := h.store.UpdateAgent(r.Context(), a)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no such agent")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	slog.Info("agent changed", "name", a.Name, "command", a.Command, "resume", a.Resume, "chat", a.Chat)
	writeJSON(w, http.StatusOK, agentInfo{Name: a.Name, Command: a.Command, Resume: a.Resume, Chat: a.Chat, Source: "ui"})
}

// remove deletes an agent added in the UI. Workspaces that ran it keep
// their history, and running agents keep running.
func (h agentHandlers) remove(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if _, inConfig := h.agents[name]; inConfig {
		writeError(w, http.StatusConflict, "this agent is set in config.toml. Remove it there")
		return
	}
	err := h.store.DeleteAgent(r.Context(), name)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no such agent")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	slog.Info("agent removed", "name", name)
	w.WriteHeader(http.StatusNoContent)
}

// checkBody checks an agent from the UI with the same rules as config.toml,
// and checks that its programs exist, so a typo shows at once.
func (h agentHandlers) checkBody(w http.ResponseWriter, body agentBody) (store.Agent, bool) {
	if len(body.Resume) == 0 {
		body.Resume = nil
	}
	if err := config.CheckAgent(body.Name, config.Agent{Command: body.Command, Resume: body.Resume, Chat: body.Chat}); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return store.Agent{}, false
	}
	for _, argv := range [][]string{body.Command, body.Resume} {
		if len(argv) == 0 {
			continue
		}
		if err := checkProgram(argv[0]); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return store.Agent{}, false
		}
	}
	return store.Agent{Name: body.Name, Command: body.Command, Resume: body.Resume, Chat: body.Chat}, true
}

// checkProgram accepts a program name found on the daemon's PATH, or an
// absolute path to a program. A relative path would depend on the folder
// tess serve started in, so it is refused.
func checkProgram(prog string) error {
	if strings.ContainsRune(prog, '/') && !filepath.IsAbs(prog) {
		return fmt.Errorf("%q must be a program name or an absolute path", prog)
	}
	if _, err := exec.LookPath(prog); err != nil {
		return fmt.Errorf("cannot find the program %q on the PATH of tess serve", prog)
	}
	return nil
}

// start runs a configured agent in a workspace. The request names the agent;
// the command itself only ever comes from the config file on this machine.
func (h agentHandlers) start(w http.ResponseWriter, r *http.Request) {
	ws, ok := h.ws.find(w, r)
	if !ok {
		return
	}
	var body struct {
		Agent  string `json:"agent"`
		Prompt string `json:"prompt"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	cfg, ok, err := h.find(r.Context(), body.Agent)
	if err != nil {
		serverError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusBadRequest, "no such agent. Add it on the Settings tab")
		return
	}
	if cfg.Chat {
		// A chat agent gets the prompt as its first message, not in argv.
		if len(body.Prompt) > chat.MaxMessage || strings.ContainsRune(body.Prompt, 0) {
			writeError(w, http.StatusBadRequest, chat.ErrBadMessage.Error())
			return
		}
		ws, err = h.ws.manager.StartChat(r.Context(), ws, body.Agent, cfg.Command, body.Prompt)
	} else {
		var argv []string
		argv, err = agent.Generic{Argv: cfg.Command}.Command(body.Prompt, h.ws.manager.PromptPath(ws.ID))
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		ws, err = h.ws.manager.Start(r.Context(), ws, body.Agent, argv, body.Prompt)
	}
	switch {
	case errors.Is(err, workspace.ErrConflict):
		writeError(w, http.StatusConflict, "an agent can start only in a ready or exited workspace")
	case errors.Is(err, workspace.ErrTooManyRunning):
		writeError(w, http.StatusTooManyRequests, err.Error())
	case err != nil:
		// A missing program is the usual cause, and the message names only
		// the program from the user's own config.
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeJSON(w, http.StatusOK, ws)
	}
}

// resume runs the resume command of the agent whose run tess cut off. Like
// start, the command only ever comes from the config file.
func (h agentHandlers) resume(w http.ResponseWriter, r *http.Request) {
	ws, ok := h.ws.find(w, r)
	if !ok {
		return
	}
	cfg, ok, err := h.find(r.Context(), ws.Agent)
	if err != nil {
		serverError(w, err)
		return
	}
	switch {
	case ok && cfg.Chat:
		// A chat agent reopens its last conversation whenever it starts.
		if ws.State != string(workspace.Exited) || ws.Ended != workspace.EndInterrupted {
			writeError(w, http.StatusConflict, workspace.ErrNotInterrupted.Error())
			return
		}
		ws, err = h.ws.manager.StartChat(r.Context(), ws, ws.Agent, cfg.Command, "")
	case !ok || len(cfg.Resume) == 0:
		writeError(w, http.StatusBadRequest, "this agent has no resume command. Add one on the Settings tab")
		return
	default:
		ws, err = h.ws.manager.Resume(r.Context(), ws.ID, cfg.Resume)
	}
	switch {
	case errors.Is(err, workspace.ErrConflict):
		writeError(w, http.StatusConflict, workspace.ErrNotInterrupted.Error())
	case errors.Is(err, workspace.ErrTooManyRunning):
		writeError(w, http.StatusTooManyRequests, err.Error())
	case err != nil:
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeJSON(w, http.StatusOK, ws)
	}
}

func (h agentHandlers) stop(w http.ResponseWriter, r *http.Request) {
	ws, ok := h.ws.find(w, r)
	if !ok {
		return
	}
	err := h.ws.manager.Stop(r.Context(), ws.ID)
	if errors.Is(err, workspace.ErrNotRunning) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	ws, ok = h.ws.find(w, r)
	if ok {
		writeJSON(w, http.StatusOK, ws)
	}
}

// output replies with the agent's recent terminal output: from memory while
// it runs, else the end of the transcript file.
func (h agentHandlers) output(w http.ResponseWriter, r *http.Request) {
	ws, ok := h.ws.find(w, r)
	if !ok {
		return
	}
	var out []byte
	if proc := h.ws.manager.Process(ws.ID); proc != nil {
		out = proc.Output()
	} else {
		var err error
		out, err = tail(h.ws.manager.TranscriptPath(ws.ID), ptyx.BufferSize)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			serverError(w, err)
			return
		}
	}
	// Plain text with nosniff, so a browser never renders agent output as HTML.
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(out)
}

// tail returns up to the last n bytes of the file at path.
func tail(path string, n int64) ([]byte, error) {
	f, err := os.Open(path) // #nosec G304 -- path is built from the workspace id.
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if off := info.Size() - n; off > 0 {
		if _, err := f.Seek(off, io.SeekStart); err != nil {
			return nil, err
		}
	}
	return io.ReadAll(io.LimitReader(f, n))
}
