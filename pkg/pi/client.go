package pi

import (
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
)

// Client launches pi processes. It is safe for concurrent use once its
// configuration fields are frozen; each call creates its own process.
type Client struct {
	// Binary is the pi executable path or command name. Empty means
	// LocateBinary at launch time.
	Binary string
	// Cwd is the working directory for spawned processes (project context
	// for skills, trust, sessions). Empty means the caller's cwd.
	Cwd string
	// Env is layered over the inherited environment for every process.
	Env []string
	// DefaultOptions layer under per-call options.
	DefaultOptions *RunOptions
	// Logger receives diagnostics (nil discards).
	Logger *slog.Logger
}

// NewClient builds a client for the given binary. Passing "" defers to
// LocateBinary(). Prefer locating once at startup so failures surface early:
//
//	bin, err := pi.LocateBinary()
//	if err != nil { ... }
//	client := pi.NewClient(bin)
func NewClient(binPath string) *Client {
	return &Client{Binary: binPath}
}

func (c *Client) resolveBinary() (string, error) {
	bin := c.Binary
	if bin == "" {
		return LocateBinary()
	}
	resolved, err := resolveExecutable(bin)
	if err != nil {
		return "", &Error{Kind: KindLocate, Message: fmt.Sprintf("binary %q is not executable", bin), Err: err}
	}
	return resolved, nil
}

func (c *Client) effectiveOptions(opts *RunOptions) *RunOptions {
	return c.DefaultOptions.mergeLayers(opts)
}

func (c *Client) runDir(opts *RunOptions) string {
	if opts != nil && opts.Cwd != "" {
		return opts.Cwd
	}
	return c.Cwd
}

// Version reports the running pi's version string (for example "1.7.0").
func (c *Client) Version(ctx context.Context) (string, error) {
	bin, err := c.resolveBinary()
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, bin, "--version")
	cmd.Dir = c.Cwd
	cmd.Env = c.BuildEnv(nil, nil)
	out, err := cmd.Output()
	if err != nil {
		return "", &Error{Kind: KindSpawn, Message: "pi --version failed", Err: err}
	}
	v := strings.TrimSpace(string(out))
	if v == "" {
		return "", &Error{Kind: KindProtocol, Message: "pi --version produced no output"}
	}
	return v, nil
}

// AvailableModels lists the configured model catalog through a short-lived
// RPC process (ephemeral session; no prompts are sent).
func (c *Client) AvailableModels(ctx context.Context) ([]ModelInfo, error) {
	s, err := c.Start(ctx, &RunOptions{NoSession: true})
	if err != nil {
		return nil, err
	}
	defer s.Close()
	return s.availableModels(ctx)
}

// Commands probes the live command surface (extension commands, prompt
// templates, skills). It is the SDK's capability probe; the RPC protocol
// itself has no version handshake.
func (c *Client) Commands(ctx context.Context) ([]CommandInfo, error) {
	s, err := c.Start(ctx, &RunOptions{NoSession: true})
	if err != nil {
		return nil, err
	}
	defer s.Close()
	return s.commands(ctx)
}

// InstalledVersionMatches reports whether the located pi equals the tested
// version. A mismatch is not an error condition by itself — probing wins —
// but tests and preflight checks use it to surface drift.
func InstalledVersionMatches(ctx context.Context) (bool, string, error) {
	v, err := NewClient("").Version(ctx)
	if err != nil {
		return false, "", err
	}
	return v == TestedPiVersion, v, nil
}

func (c *Client) logDiagnostic(msg string, args ...any) {
	if c != nil && c.Logger != nil {
		c.Logger.Info(msg, args...)
	}
}
