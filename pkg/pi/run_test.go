package pi

import (
	"context"
	"strings"
	"testing"
	"time"
)

func oneShot(t *testing.T, prompt string, extraEnv ...string) (*Result, error) {
	t.Helper()
	c := mockClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return c.RunPromptCtx(ctx, prompt, &RunOptions{Env: extraEnv, NoSession: true})
}

func TestRunPromptCtxAuthoritativeResult(t *testing.T) {
	res, err := oneShot(t, "hi")
	if err != nil {
		t.Fatalf("RunPromptCtx: %v", err)
	}
	if res.Text != "MOCK:hi" {
		t.Fatalf("text = %q", res.Text)
	}
	if res.StopReason != "end_success" {
		t.Fatalf("stop = %q", res.StopReason)
	}
	if res.SessionID != "mock-session" {
		t.Fatalf("session = %q", res.SessionID)
	}
	if res.Usage == nil || res.Usage.TotalTokens != 10 {
		t.Fatalf("usage = %+v", res.Usage)
	}
}

// TestRunPromptCtxMessageEndOverridesDeltas proves P3 reconstruction: deltas
// are a live view; message_end wins.
func TestRunPromptCtxMessageEndOverridesDeltas(t *testing.T) {
	res, err := oneShot(t, "hi", "MOCKPI_LIE=1")
	if err != nil {
		t.Fatalf("RunPromptCtx: %v", err)
	}
	if res.Text != "FINAL" {
		t.Fatalf("text = %q, want FINAL (message_end must win over STREAMED deltas)", res.Text)
	}
}

func TestRunPromptCtxStopReasonFailures(t *testing.T) {
	for _, stop := range []string{"error", "aborted", "length"} {
		stop := stop
		t.Run(stop, func(t *testing.T) {
			res, err := oneShot(t, "hi", "MOCKPI_STOP="+stop)
			if err == nil {
				t.Fatalf("stop %q must produce an error", stop)
			}
			if !IsKind(err, KindProcess) {
				t.Fatalf("want KindProcess, got: %v", err)
			}
			if res == nil || res.Text == "" {
				t.Fatal("partial/failed runs must still return the assembled text")
			}
		})
	}
}

func TestRunPromptCtxNonZeroExit(t *testing.T) {
	_, err := oneShot(t, "hi", "MOCKPI_EXIT=2")
	if !IsKind(err, KindProcess) {
		t.Fatalf("want KindProcess, got: %v", err)
	}
	if !strings.Contains(err.Error(), "exit status") {
		t.Fatalf("error should carry the exit status: %v", err)
	}
}

// TestRunPromptCancellationKillsChild proves cancellation one-shot behavior:
// ctx expiry reports timeout/cancel and the stream closes.
func TestRunPromptCancellationKillsChild(t *testing.T) {
	c := mockClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	_, err := c.RunPromptCtx(ctx, "hang", &RunOptions{NoSession: true, Env: []string{"MOCKPI_HANG=1"}})
	if !IsKind(err, KindTimeout) && !IsKind(err, KindCancelled) {
		t.Fatalf("want timeout/cancel, got: %v", err)
	}
}

func TestStreamPromptEventSequenceAndCleanClose(t *testing.T) {
	c := mockClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	events, errs := c.StreamPrompt(ctx, "hi", nil)

	var types []string
	for ev := range events {
		types = append(types, ev.Type())
	}
	var streamErr error
	for err := range errs {
		if err != nil {
			streamErr = err
			break
		}
	}
	if streamErr != nil {
		t.Fatalf("stream error: %v", streamErr)
	}
	if len(types) == 0 || types[0] != "session" {
		t.Fatalf("first record must be the session header, got %v", types)
	}
	want := map[string]bool{"agent_start": false, "message_end": false, "agent_settled": false}
	for _, typ := range types {
		if _, ok := want[typ]; ok {
			want[typ] = true
		}
	}
	for typ, seen := range want {
		if !seen {
			t.Errorf("missing event %q in %v", typ, types)
		}
	}
}

func TestStreamPromptLocateFailure(t *testing.T) {
	c := NewClient("/definitely/not/a/pi")
	events, errs := c.StreamPrompt(context.Background(), "hi", nil)
	for range events {
		t.Fatal("no events must follow a locate failure")
	}
	found := false
	for err := range errs {
		found = true
		if !IsKind(err, KindLocate) {
			t.Fatalf("want KindLocate, got: %v", err)
		}
	}
	if !found {
		t.Fatal("errs must carry the locate failure")
	}
}
