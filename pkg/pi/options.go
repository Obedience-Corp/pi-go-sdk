package pi

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"
)

// RunOptions configure how the SDK launches pi. Every field maps to pi CLI
// flags or process environment; anything unset is left to pi's own
// configuration (settings, project files, environment credentials).
//
// The zero value is valid: it launches `pi --mode <mode>` with the ambient
// pi configuration.
type RunOptions struct {
	// Model selection.
	Provider string // --provider (requires Model)
	Model    string // --model (pattern, ID, or provider/id[:thinking])

	// --thinking level at startup (off…max). Clamped by pi to the model.
	ThinkingLevel string

	// AppendSystemPrompt appends host-supplied text to pi's system prompt
	// (--append-system-prompt). Obey uses it for skills indexes, campaign
	// orientation, and mode fragments. Applied on every launch.
	AppendSystemPrompt string

	// Session selection and persistence. At most one "open" form may be set:
	// SessionID, SessionPath, Continue, or Resume. Fork is exclusive too —
	// pi rejects these combinations and the SDK validates them up front.
	SessionID   string // --session-id (create or reuse for the cwd)
	SessionDir  string // --session-dir
	SessionPath string // --session <path|id>
	Continue    bool   // --continue
	Resume      bool   // --resume
	Fork        string // --fork <path|id>
	NoSession   bool   // --no-session (ephemeral, in-memory)
	Name        string // --name display name

	// Agent directory (settings, auth, models, resources): --agent-dir.
	// Prefer this over assuming ~/.pi/agent.
	AgentDir string

	// Tool selection. Defaults are pi's (read, bash, edit, write).
	Tools          []string // --tools allowlist
	ExcludeTools   []string // --exclude-tools denylist
	NoTools        bool     // --no-tools
	NoBuiltinTools bool     // --no-builtin-tools

	// Resource and context controls.
	NoExtensions   bool // -ne
	NoSkills       bool // -ns
	NoContextFiles bool // -nc
	Offline        bool // --offline == PI_OFFLINE=1

	// Project trust: exactly one of Approve / NoApprove may be set. Unset
	// leaves pi's default (which may prompt in interactive mode); headless
	// callers should pass NoApprove explicitly.
	Approve   bool // -a
	NoApprove bool // -na

	// ExtraArgs are appended verbatim after all generated flags.
	ExtraArgs []string
	// Env is layered over the inherited environment when launching pi.
	Env []string
	// ExtensionUI handles (or refuses) extension dialog requests for the run;
	// nil selects the safe default, which cancels dialogs.
	ExtensionUI ExtensionUIHandler

	// Cwd overrides the process working directory for this run; empty means
	// the Client's Cwd.
	Cwd string
}

// PromptOptions are per-prompt options for Session.Prompt and
// Session.PromptAndWait. All are optional (nil is valid).
type PromptOptions struct {
	// Images are attached to the prompt (base64 on the wire).
	Images []Image
	// StreamingBehavior is required when the agent is already streaming:
	// "steer" (after the current tool batch) or "followUp" (when idle).
	// Empty lets the prompt start or error per pi's rules; the SDK never
	// guesses.
	StreamingBehavior string
}

// Image is a binary attachment to a prompt.
type Image struct {
	Data     []byte // raw bytes; base64-encoded by the SDK
	MimeType string // e.g. "image/png"
}

func (o *RunOptions) clone() *RunOptions {
	if o == nil {
		return nil
	}
	c := *o
	c.Tools = append([]string(nil), o.Tools...)
	c.ExcludeTools = append([]string(nil), o.ExcludeTools...)
	c.ExtraArgs = append([]string(nil), o.ExtraArgs...)
	c.Env = append([]string(nil), o.Env...)
	return &c
}

// mergeLayers overlays non-zero fields of over onto base, returning a new
// options value. Slices in over replace the base slices when non-nil.
func (base *RunOptions) mergeLayers(over *RunOptions) *RunOptions {
	if over == nil {
		return base.clone()
	}
	if base == nil {
		return over.clone()
	}
	out := base.clone()
	if over.Provider != "" {
		out.Provider = over.Provider
	}
	if over.Model != "" {
		out.Model = over.Model
	}
	if over.ThinkingLevel != "" {
		out.ThinkingLevel = over.ThinkingLevel
	}
	if over.AppendSystemPrompt != "" {
		out.AppendSystemPrompt = over.AppendSystemPrompt
	}
	if over.SessionID != "" {
		out.SessionID = over.SessionID
	}
	if over.SessionDir != "" {
		out.SessionDir = over.SessionDir
	}
	if over.SessionPath != "" {
		out.SessionPath = over.SessionPath
	}
	if over.Continue {
		out.Continue = true
	}
	if over.Resume {
		out.Resume = true
	}
	if over.Fork != "" {
		out.Fork = over.Fork
	}
	if over.NoSession {
		out.NoSession = true
	}
	if over.Name != "" {
		out.Name = over.Name
	}
	if over.AgentDir != "" {
		out.AgentDir = over.AgentDir
	}
	if over.Tools != nil {
		out.Tools = over.Tools
	}
	if over.ExcludeTools != nil {
		out.ExcludeTools = over.ExcludeTools
	}
	if over.NoTools {
		out.NoTools = true
	}
	if over.NoBuiltinTools {
		out.NoBuiltinTools = true
	}
	if over.NoExtensions {
		out.NoExtensions = true
	}
	if over.NoSkills {
		out.NoSkills = true
	}
	if over.NoContextFiles {
		out.NoContextFiles = true
	}
	if over.Offline {
		out.Offline = true
	}
	if over.Approve {
		out.Approve = true
	}
	if over.NoApprove {
		out.NoApprove = true
	}
	if over.ExtraArgs != nil {
		out.ExtraArgs = over.ExtraArgs
	}
	if over.Env != nil {
		out.Env = over.Env
	}
	if over.ExtensionUI != nil {
		out.ExtensionUI = over.ExtensionUI
	}
	if over.Cwd != "" {
		out.Cwd = over.Cwd
	}
	return out
}

// validate rejects option combinations pi would reject (or silently misread)
// so callers fail fast with KindInvalid instead of after spawning.
func (o *RunOptions) validate() error {
	if o == nil {
		return nil
	}
	if o.Provider != "" && o.Model == "" {
		return validateRequest(errors.New("--provider requires --model"))
	}
	opens := 0
	for _, v := range []bool{o.SessionID != "", o.SessionPath != "", o.Continue, o.Resume} {
		if v {
			opens++
		}
	}
	if opens > 1 {
		return validateRequest(errors.New("only one of --session-id, --session, --continue, --resume may be set"))
	}
	if o.Fork != "" && (o.SessionPath != "" || o.Continue || o.Resume || o.NoSession) {
		return validateRequest(errors.New("--fork cannot be combined with --session, --continue, --resume, or --no-session"))
	}
	if o.SessionID != "" && (o.SessionPath != "" || o.Continue || o.Resume) {
		return validateRequest(errors.New("--session-id cannot be combined with --session, --continue, or --resume"))
	}
	if o.Approve && o.NoApprove {
		return validateRequest(errors.New("--approve and --no-approve are mutually exclusive"))
	}
	return nil
}

// BuildArgs renders the pi CLI flags for this run in a stable order.
func (o *RunOptions) BuildArgs() []string {
	if o == nil {
		return nil
	}
	var a []string
	add := func(vals ...string) { a = append(a, vals...) }

	if o.Provider != "" {
		add("--provider", o.Provider)
	}
	if o.Model != "" {
		add("--model", o.Model)
	}
	switch {
	case o.SessionID != "":
		add("--session-id", o.SessionID)
	case o.SessionPath != "":
		add("--session", o.SessionPath)
	case o.Continue:
		add("--continue")
	case o.Resume:
		add("--resume")
	}
	if o.Fork != "" {
		add("--fork", o.Fork)
	}
	if o.SessionDir != "" {
		add("--session-dir", o.SessionDir)
	}
	if o.AgentDir != "" {
		add("--agent-dir", o.AgentDir)
	}
	if o.NoSession {
		add("--no-session")
	}
	if o.Name != "" {
		add("--name", o.Name)
	}
	if o.ThinkingLevel != "" {
		add("--thinking", o.ThinkingLevel)
	}
	if o.AppendSystemPrompt != "" {
		add("--append-system-prompt", o.AppendSystemPrompt)
	}
	if o.NoTools {
		add("--no-tools")
	}
	if o.NoBuiltinTools {
		add("--no-builtin-tools")
	}
	if len(o.Tools) > 0 {
		add("--tools", strings.Join(o.Tools, ","))
	}
	if len(o.ExcludeTools) > 0 {
		add("--exclude-tools", strings.Join(o.ExcludeTools, ","))
	}
	if o.NoExtensions {
		add("--no-extensions")
	}
	if o.NoSkills {
		add("--no-skills")
	}
	if o.NoContextFiles {
		add("--no-context-files")
	}
	if o.Offline {
		add("--offline")
	}
	if o.Approve {
		add("--approve")
	}
	if o.NoApprove {
		add("--no-approve")
	}
	a = append(a, o.ExtraArgs...)
	return a
}

// BuildEnv layers environments for the child process: the inherited base,
// then the client's environment, then the run options, then typed SDK
// variables. Later entries win, matching shell semantics.
func (c *Client) BuildEnv(o *RunOptions, base []string) []string {
	if base == nil {
		base = os.Environ()
	}
	env := append([]string{}, base...)
	if c != nil {
		env = append(env, c.Env...)
	}
	if o != nil {
		env = append(env, o.Env...)
		if o.Offline {
			env = append(env, "PI_OFFLINE=1")
		}
	}
	return env
}

func promptPayload(prompt string, opts *PromptOptions) (map[string]any, error) {
	if opts != nil {
		switch opts.StreamingBehavior {
		case "", "steer", "followUp":
		default:
			return nil, validateRequest(fmt.Errorf("invalid StreamingBehavior %q", opts.StreamingBehavior))
		}
	}
	payload := map[string]any{"message": prompt}
	if opts != nil {
		if opts.StreamingBehavior != "" {
			payload["streamingBehavior"] = opts.StreamingBehavior
		}
		if len(opts.Images) > 0 {
			images := make([]map[string]any, 0, len(opts.Images))
			for _, img := range opts.Images {
				images = append(images, map[string]any{
					"type":     "image",
					"data":     base64Encode(img.Data),
					"mimeType": img.MimeType,
				})
			}
			payload["images"] = images
		}
	}
	return payload, nil
}

func base64Encode(b []byte) string {
	return base64.StdEncoding.EncodeToString(b)
}
