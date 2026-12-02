package pi

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
)

func TestBuildArgsStableOrder(t *testing.T) {
	opts := &RunOptions{
		Provider:       "mock",
		Model:          "mock-model",
		SessionID:      "s1",
		SessionDir:     "/sessions",
		AgentDir:       "/agent",
		Name:           "testing",
		ThinkingLevel:  "high",
		ExcludeTools:   []string{"bash", "write"},
		Tools:          []string{"read", "grep", "find", "ls"},
		NoContextFiles: true,
		Offline:        true,
		NoApprove:      true,
		ExtraArgs:      []string{"--verbose"},
	}
	want := []string{
		"--provider", "mock",
		"--model", "mock-model",
		"--session-id", "s1",
		"--session-dir", "/sessions",
		"--agent-dir", "/agent",
		"--name", "testing",
		"--thinking", "high",
		"--tools", "read,grep,find,ls",
		"--exclude-tools", "bash,write",
		"--no-context-files",
		"--offline",
		"--no-approve",
		"--verbose",
	}
	got := opts.BuildArgs()
	if len(got) != len(want) {
		t.Fatalf("args = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("arg %d = %q, want %q (full: %v)", i, got[i], want[i], got)
		}
	}
}

func TestBuildArgsOpenFormsMutuallyExclusiveByFirstMatch(t *testing.T) {
	// continue wins only when session-id/session/resume are unset; validate
	// rejects the ambiguous combinations before BuildArgs runs, so ordering
	// here just documents precedence.
	opts := &RunOptions{Continue: true}
	got := strings.Join(opts.BuildArgs(), " ")
	if got != "--continue" {
		t.Fatalf("got %q", got)
	}
}

func TestValidateRejectsBadCombos(t *testing.T) {
	cases := []struct {
		name string
		opts RunOptions
	}{
		{"provider without model", RunOptions{Provider: "mock"}},
		{"continue and resume", RunOptions{Continue: true, Resume: true}},
		{"session and fork", RunOptions{SessionPath: "abc", Fork: "xyz"}},
		{"session-id and continue", RunOptions{SessionID: "a", Continue: true}},
		{"fork with no-session", RunOptions{Fork: "abc", NoSession: true}},
		{"approve and no-approve", RunOptions{Approve: true, NoApprove: true}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			err := tc.opts.validate()
			if !IsKind(err, KindInvalid) {
				t.Fatalf("want KindInvalid, got: %v", err)
			}
		})
	}
	if err := (&RunOptions{}).validate(); err != nil {
		t.Fatalf("zero options must validate: %v", err)
	}
}

func TestBuildEnvLayering(t *testing.T) {
	c := &Client{Env: []string{"SHARED=client", "CLIENT_ONLY=1"}}
	opts := &RunOptions{Env: []string{"SHARED=options"}, Offline: true}
	env := c.BuildEnv(opts, []string{"BASE=1", "SHARED=inherited"})

	seen := map[string]int{}
	for _, kv := range env {
		k := kv
		if i := indexByte(kv, '='); i > 0 {
			k = kv[:i]
		}
		seen[k]++
		if kv == "PI_OFFLINE=1" {
			seen["__offline"] = 1
		}
	}
	if seen["__offline"] != 1 {
		t.Fatalf("Offline must append PI_OFFLINE=1: %v", env)
	}
	if seen["BASE"] != 1 || seen["CLIENT_ONLY"] != 1 {
		t.Fatalf("base/client layers lost: %v", env)
	}
	// The last occurrence of SHARED is what a process observes.
	last := ""
	for _, kv := range env {
		if strings.HasPrefix(kv, "SHARED=") {
			last = kv
		}
	}
	if last != "SHARED=options" {
		t.Fatalf("options must win the layer race, got %q", last)
	}
}

func indexByte(s string, b byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == b {
			return i
		}
	}
	return -1
}

func TestPromptPayloadValidatesStreamingBehavior(t *testing.T) {
	_, err := promptPayload("hi", &PromptOptions{StreamingBehavior: "sideways"})
	if !IsKind(err, KindInvalid) {
		t.Fatalf("want KindInvalid, got: %v", err)
	}
	payload, err := promptPayload("hi", &PromptOptions{StreamingBehavior: "steer"})
	if err != nil {
		t.Fatalf("steer must be accepted: %v", err)
	}
	if payload["streamingBehavior"] != "steer" {
		t.Fatalf("payload lost streamingBehavior: %v", payload)
	}
}

func TestSplitModelID(t *testing.T) {
	cases := []struct {
		in              string
		provider, model string
	}{
		{"anthropic/claude-sonnet-4-5", "anthropic", "claude-sonnet-4-5"},
		{"ollama/hf.co/org/model:Q4", "ollama", "hf.co/org/model:Q4"},
		{"bare-model", "", ""},
		{"trail/", "", ""},
	}
	for _, tc := range cases {
		p, m := SplitModelID(tc.in)
		if p != tc.provider || m != tc.model {
			t.Errorf("SplitModelID(%q) = %q,%q want %q,%q", tc.in, p, m, tc.provider, tc.model)
		}
	}
}

func TestClassifyMatrix(t *testing.T) {
	if got := Classify(nil); got != "" {
		t.Errorf("nil classify = %q", got)
	}
	if got := Classify(context.Canceled); got != KindCancelled {
		t.Errorf("canceled = %q", got)
	}
	if got := Classify(context.DeadlineExceeded); got != KindTimeout {
		t.Errorf("deadline = %q", got)
	}
	if got := Classify(exec.ErrNotFound); got != KindLocate {
		t.Errorf("exec.ErrNotFound = %q", got)
	}
	base := errors.New("boom")
	if got := Classify(base); got != KindProcess {
		t.Errorf("generic = %q", got)
	}
	wrapped := &Error{Kind: KindCommand, Command: "prompt", Message: "nope", Err: base}
	if got := Classify(wrapped); got != KindCommand {
		t.Errorf("*Error = %q", got)
	}
	if !errors.Is(wrapped, base) {
		t.Error("Unwrap must expose the cause")
	}
	if !IsKind(wrapped, KindCommand) {
		t.Error("IsKind mismatch")
	}
}
