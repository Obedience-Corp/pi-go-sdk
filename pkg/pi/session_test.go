package pi

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestPromptAndWaitAcrossTwoTurns proves P1 and P2: one long-lived RPC
// process, two sequential prompts, both settling with authoritative text.
func TestPromptAndWaitAcrossTwoTurns(t *testing.T) {
	s := startMockSession(t, "")

	var mu sync.Mutex
	var seen []string
	go func() {
		for ev := range s.Events() {
			mu.Lock()
			seen = append(seen, ev.Type())
			mu.Unlock()
		}
	}()

	ctx, cancel := callCtx(t)
	defer cancel()

	res1, err := s.PromptAndWait(ctx, "hello", nil)
	if err != nil {
		t.Fatalf("turn 1: %v", err)
	}
	res2, err := s.PromptAndWait(ctx, "world", nil)
	if err != nil {
		t.Fatalf("turn 2: %v", err)
	}

	if res1.Text != "MOCK:hello" || res2.Text != "MOCK:world" {
		t.Fatalf("texts = %q, %q", res1.Text, res2.Text)
	}
	for i, res := range []*Result{res1, res2} {
		if res.StopReason != "end_success" {
			t.Errorf("res %d stop = %q", i, res.StopReason)
		}
		if res.Disposition != DispositionStarted {
			t.Errorf("res %d disposition = %q", i, res.Disposition)
		}
		if res.Aborted {
			t.Errorf("res %d aborted", i)
		}
		if res.Usage == nil || res.Usage.TotalTokens != 10 {
			t.Errorf("res %d usage = %+v", i, res.Usage)
		}
		if res.SessionID != "mock-session" {
			t.Errorf("res %d session = %q", i, res.SessionID)
		}
	}

	// Both runs' lifecycle events must be observable on the public channel.
	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	counts := map[string]int{}
	for _, typ := range seen {
		counts[typ]++
	}
	for _, typ := range []string{"agent_start", "message_update", "message_end", "agent_settled"} {
		if counts[typ] < 2 {
			t.Errorf("event %q seen %d times, want >= 2 (all: %v)", typ, counts[typ], seen)
		}
	}
}

// TestDialogDefaultCancel proves P5: with no handler the SDK answers a
// blocking dialog immediately instead of letting pi stall the run.
func TestDialogDefaultCancel(t *testing.T) {
	s := startMockSession(t, "dialog")
	ctx, cancel := callCtx(t)
	defer cancel()

	start := time.Now()
	res, err := s.PromptAndWait(ctx, "go", nil)
	elapsed := time.Since(start)

	if err != nil {
		t.Fatalf("PromptAndWait: %v", err)
	}
	if res.Text != "MOCK:go" {
		t.Fatalf("text = %q", res.Text)
	}
	// The mock's server-side default fires at 2.5s; an SDK that did not
	// answer would take that long.
	if elapsed > 1500*time.Millisecond {
		t.Fatalf("run took %v — dialog likely stalled waiting for a default", elapsed)
	}
	if got := s.DialogsAutoCancelled(); got != 1 {
		t.Fatalf("DialogsAutoCancelled = %d, want 1", got)
	}
}

// TestDialogCustomHandler proves handlers receive dialogs and their answers
// reach pi (the run resolves long before the server-side default).
func TestDialogCustomHandler(t *testing.T) {
	var mu sync.Mutex
	var got []ExtensionUIRequest
	handler := ExtensionUIFunc(func(ctx context.Context, req ExtensionUIRequest) (ExtensionUIResponse, bool) {
		mu.Lock()
		got = append(got, req)
		mu.Unlock()
		return ExtensionUIResponse{Value: "Allow"}, true
	})
	s := startMockSession(t, "dialog")
	s.opts.ExtensionUI = handler

	ctx, cancel := callCtx(t)
	defer cancel()
	start := time.Now()
	_, err := s.PromptAndWait(ctx, "go", nil)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("PromptAndWait: %v", err)
	}
	if elapsed > 1500*time.Millisecond {
		t.Fatalf("handler answer did not reach the mock quickly (%v)", elapsed)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 {
		t.Fatalf("handler saw %d requests", len(got))
	}
	if got[0].Method != "select" || len(got[0].Options) != 2 {
		t.Fatalf("request = %+v", got[0])
	}
	if s.DialogsAutoCancelled() != 0 {
		t.Fatal("default-cancel counter must stay 0 when a handler answers")
	}
}

// TestPromptCancellationRespectsContext: a prompt that never settles must
// release on context expiry with KindTimeout, and the session stays usable.
func TestPromptCancellationRespectsContext(t *testing.T) {
	s := startMockSession(t, "hang")

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	_, err := s.PromptAndWait(ctx, "go", nil)
	cancel()
	if !IsKind(err, KindTimeout) && !IsKind(err, KindCancelled) {
		t.Fatalf("want timeout/cancel kind, got: %v", err)
	}

	c2, cancel2 := callCtx(t)
	defer cancel2()
	if err := s.Abort(c2); err != nil {
		t.Fatalf("session must stay usable after a cancelled wait: %v", err)
	}
	if _, err := s.State(c2); err != nil {
		t.Fatalf("State after abort: %v", err)
	}
}

// TestCrashMidRun proves P10 partially: an unexpected exit wakes waiters with
// KindProcess, closes events, and makes further commands fail cleanly.
func TestCrashMidRun(t *testing.T) {
	s := startMockSession(t, "crash")

	ctx, cancel := callCtx(t)
	defer cancel()
	_, err := s.PromptAndWait(ctx, "go", nil)
	if !IsKind(err, KindProcess) {
		t.Fatalf("want KindProcess, got: %v", err)
	}
	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("Done() never closed")
	}
	if s.Err() == nil {
		t.Fatal("Err() must describe the exit")
	}
	// Events drains to close.
	drained := make(chan struct{})
	go func() {
		for range s.Events() {
		}
		close(drained)
	}()
	select {
	case <-drained:
	case <-time.After(2 * time.Second):
		t.Fatal("Events never closed")
	}
	// Subsequent commands report a process/closed failure, never a hang.
	_, err = s.Prompt(ctx, "again", nil)
	if err == nil || (!IsKind(err, KindProcess) && !IsKind(err, KindClosed)) {
		t.Fatalf("post-exit Prompt = %v", err)
	}
	if !IsKind(s.Err(), KindProcess) {
		t.Fatalf("Err kind = %v", s.Err())
	}
}

// TestMalformedRecordsSurvivable proves P10: junk on stdout is diagnosed, not
// fatal; the session keeps working.
func TestMalformedRecordsSurvivable(t *testing.T) {
	s := startMockSession(t, "junk")
	ctx, cancel := callCtx(t)
	defer cancel()

	st, err := s.State(ctx)
	if err != nil {
		t.Fatalf("State must survive malformed records: %v", err)
	}
	if st.SessionID != "mock-session" {
		t.Fatalf("session = %q", st.SessionID)
	}
	if len(s.ProtocolDiagnostics()) == 0 {
		t.Fatal("malformed input must be reported as a protocol diagnostic")
	}
}

// TestOversizedRecordNotTruncated proves P8: a multi-megabyte message_end
// decodes intact (a default bufio.Scanner would have failed at 64KiB).
func TestOversizedRecordNotTruncated(t *testing.T) {
	s := startMockSession(t, "mega")
	ctx, cancel := callCtx(t)
	defer cancel()

	res, err := s.PromptAndWait(ctx, "go", nil)
	if err != nil {
		t.Fatalf("PromptAndWait: %v", err)
	}
	want := 1<<20 + len("END")
	if len(res.Text) != want {
		t.Fatalf("text length = %d, want %d", len(res.Text), want)
	}
	if !strings.HasSuffix(res.Text, "END") {
		t.Fatal("oversized record truncated or corrupt")
	}
}

// TestEventDropCounterUnderFlood proves P9: a session that nobody reads can
// never block the child; drops are counted visibly.
func TestEventDropCounterUnderFlood(t *testing.T) {
	s := startMockSession(t, "flood")
	ctx, cancel := callCtx(t)
	defer cancel()

	if _, err := s.PromptAndWait(ctx, "go", nil); err != nil {
		t.Fatalf("PromptAndWait: %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	if s.DroppedEvents() == 0 {
		t.Fatal("expected dropped-event accounting with no reader attached")
	}
	// And the completion event still landed (terminal priority).
}

// TestSessionCommandsAndFailures covers the typed command surface and the
// two command-error shapes: client-side invalid and server-side rejection.
func TestSessionCommandsAndFailures(t *testing.T) {
	s := startMockSession(t, "")
	ctx, cancel := callCtx(t)
	defer cancel()

	if _, err := s.State(ctx); err != nil {
		t.Fatalf("State: %v", err)
	}
	levels, err := s.ThinkingLevels(ctx)
	if err != nil || len(levels) == 0 {
		t.Fatalf("ThinkingLevels = %v, %v", levels, err)
	}
	msgs, err := s.Messages(ctx)
	if err != nil || len(msgs) != 2 {
		t.Fatalf("Messages = %d, %v", len(msgs), err)
	}
	if txt, err := s.LastAssistantText(ctx); err != nil || txt != "" {
		t.Fatalf("fresh session LastAssistantText = %q, %v", txt, err)
	}
	st, err := s.Stats(ctx)
	if err != nil || st.Tokens.Input != 7 || st.Tokens.Total != 10 {
		t.Fatalf("Stats = %+v, %v", st, err)
	}
	bash, err := s.Bash(ctx, "echo hi")
	if err != nil || bash.ExitCode != 0 || !strings.Contains(bash.Output, "mock output") {
		t.Fatalf("Bash = %+v, %v", bash, err)
	}
	if _, err := s.ClearQueue(ctx); err != nil {
		t.Fatalf("ClearQueue: %v", err)
	}
	if tree, err := s.GetTree(ctx); err != nil || len(tree.Tree) != 0 {
		t.Fatalf("GetTree = %+v, %v", tree, err)
	}
	if entries, err := s.Entries(ctx, ""); err != nil || entries.LeafID != nil {
		t.Fatalf("Entries = %+v, %v", entries, err)
	}
	if err := s.NewSession(ctx); err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	if err := s.SwitchSession(ctx, "/tmp/x.jsonl"); err != nil {
		t.Fatalf("SwitchSession: %v", err)
	}
	if err := s.SetSessionName(ctx, "named"); err != nil {
		t.Fatalf("SetSessionName: %v", err)
	}
	if _, err := s.ExportHTML(ctx, "/tmp/out.html"); err != nil {
		t.Fatalf("ExportHTML: %v", err)
	}
	if err := s.Steer(ctx, "hint"); err != nil {
		t.Fatalf("Steer: %v", err)
	}
	if err := s.FollowUp(ctx, "next"); err != nil {
		t.Fatalf("FollowUp: %v", err)
	}
	if err := s.SetAutoCompaction(ctx, true); err != nil {
		t.Fatalf("SetAutoCompaction: %v", err)
	}
	if err := s.SetSteeringMode(ctx, "sideways"); !IsKind(err, KindInvalid) {
		t.Fatalf("SetSteeringMode invalid = %v", err)
	}
	if err := s.SetSteeringMode(ctx, "all"); err != nil {
		t.Fatalf("SetSteeringMode: %v", err)
	}
	if _, err := s.PromptAndWait(ctx, "cmds", nil); err != nil {
		t.Fatalf("PromptAndWait: %v", err)
	}
	if txt, err := s.LastAssistantText(ctx); err != nil || txt != "MOCK:cmds" {
		t.Fatalf("after a run LastAssistantText = %q, %v", txt, err)
	}

	// Client-side validation never reaches the process.
	if err := s.SetModel(ctx, "bare-model"); !IsKind(err, KindInvalid) {
		t.Fatalf("SetModel without provider = %v", err)
	}
	// Server-side rejection arrives as KindCommand with pi's message.
	err = s.SetModelOn(ctx, "mock", "not-a-model")
	if !IsKind(err, KindCommand) {
		t.Fatalf("want KindCommand, got: %v", err)
	}
	if !strings.Contains(err.Error(), "Model not found") {
		t.Fatalf("error lost pi's message: %v", err)
	}
	if err := s.SetModelOn(ctx, "mock", "mock-model"); err != nil {
		t.Fatalf("valid set_model: %v", err)
	}
	if err := s.Do(ctx, "no_such_command", nil, nil); !IsKind(err, KindCommand) {
		t.Fatalf("Do unknown = %v", err)
	}
}

// TestPromptRejectsBadStreamingBehavior: validation runs before any write.
func TestPromptRejectsBadStreamingBehavior(t *testing.T) {
	s := startMockSession(t, "")
	ctx, cancel := callCtx(t)
	defer cancel()
	_, err := s.Prompt(ctx, "x", &PromptOptions{StreamingBehavior: "sideways"})
	if !IsKind(err, KindInvalid) {
		t.Fatalf("want KindInvalid, got: %v", err)
	}
}

// TestCloseIsGracefulAndIdempotent: double Close, then dead commands.
func TestCloseIsGracefulAndIdempotent(t *testing.T) {
	s := startMockSession(t, "")
	ctx, cancel := callCtx(t)
	defer cancel()
	if _, err := s.PromptAndWait(ctx, "hi", nil); err != nil {
		t.Fatalf("PromptAndWait: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close 1: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close 2 (idempotent): %v", err)
	}
	if _, err := s.State(ctx); !IsKind(err, KindClosed) && !IsKind(err, KindProcess) {
		t.Fatalf("post-Close State = %v", err)
	}
}

// TestStartWithBadBinary fails at resolve time with KindLocate.
func TestStartWithBadBinary(t *testing.T) {
	c := NewClient("/definitely/not/a/pi")
	_, err := c.Start(context.Background(), nil)
	if !IsKind(err, KindLocate) {
		t.Fatalf("want KindLocate, got: %v", err)
	}
}

// TestWaitIdleWakesOnAbort proves the idle waiter subscribes to
// agent_settled and wakes when a hung run is aborted.
func TestWaitIdleWakesOnAbort(t *testing.T) {
	s := startMockSession(t, "hang")

	hungCtx, cancelHung := context.WithTimeout(context.Background(), 300*time.Millisecond)
	_, _ = s.PromptAndWait(hungCtx, "go", nil)
	cancelHung()

	waitCtx, cancelWait := callCtx(t)
	defer cancelWait()
	errCh := make(chan error, 1)
	go func() { errCh <- s.WaitIdle(waitCtx) }()
	time.Sleep(150 * time.Millisecond) // allow listener registration

	abortCtx, cancelAbort := callCtx(t)
	if err := s.Abort(abortCtx); err != nil {
		cancelAbort()
		t.Fatalf("Abort: %v", err)
	}
	cancelAbort()

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("WaitIdle: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("WaitIdle never woke on abort")
	}
}

// TestSessionTreeAndRetryWrappers smokes the remaining typed wrappers so
// every documented command has at least one transport-level test.
func TestSessionTreeAndRetryWrappers(t *testing.T) {
	s := startMockSession(t, "")
	ctx, cancel := callCtx(t)
	defer cancel()

	if err := s.Compact(ctx, "focus on the tests"); err != nil {
		t.Fatalf("Compact: %v", err)
	}
	frk, err := s.Fork(ctx, "entry-1")
	if err != nil || frk.Text != "first prompt" || frk.Cancelled {
		t.Fatalf("Fork = %+v, %v", frk, err)
	}
	if cl, err := s.Clone(ctx); err != nil || cl.Cancelled {
		t.Fatalf("Clone = %+v, %v", cl, err)
	}
	if msgs, err := s.ForkMessages(ctx); err != nil || len(msgs) != 0 {
		t.Fatalf("ForkMessages = %+v, %v", msgs, err)
	}
	if err := s.SetAutoRetry(ctx, true); err != nil {
		t.Fatalf("SetAutoRetry: %v", err)
	}
	if err := s.AbortRetry(ctx); err != nil {
		t.Fatalf("AbortRetry: %v", err)
	}
	if err := s.AbortBash(ctx); err != nil {
		t.Fatalf("AbortBash: %v", err)
	}
	if err := s.SetFollowUpMode(ctx, "one-at-a-time"); err != nil {
		t.Fatalf("SetFollowUpMode: %v", err)
	}
	if err := s.SetFollowUpMode(ctx, "bogus"); !IsKind(err, KindInvalid) {
		t.Fatalf("SetFollowUpMode invalid = %v", err)
	}
}

// TestFireAndForgetDeliveredToHandler: notification-class extension records
// reach an installed handler without going through the dialog path.
func TestFireAndForgetDeliveredToHandler(t *testing.T) {
	var mu sync.Mutex
	notices := 0
	handler := ExtensionUIFunc(func(ctx context.Context, req ExtensionUIRequest) (ExtensionUIResponse, bool) {
		if !isDialogMethod(req.Method) {
			mu.Lock()
			notices++
			mu.Unlock()
		}
		return ExtensionUIResponse{}, true
	})
	s := startMockSession(t, "notify")
	s.opts.ExtensionUI = handler

	ctx, cancel := callCtx(t)
	defer cancel()
	res, err := s.PromptAndWait(ctx, "go", nil)
	if err != nil || res.Text != "MOCK:go" {
		t.Fatalf("PromptAndWait = %+v, %v", res, err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		n := notices
		mu.Unlock()
		if n >= 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fire-and-forget notify never reached the handler")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if s.DialogsAutoCancelled() != 0 {
		t.Fatal("notifications must not count as cancelled dialogs")
	}
}

// TestConcurrentCommandsExerciseCorrelator: simultaneous commands must
// correlate by id, not by arrival order.
func TestConcurrentCommandsExerciseCorrelator(t *testing.T) {
	s := startMockSession(t, "")
	ctx, cancel := callCtx(t)
	defer cancel()

	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var err error
			switch i % 4 {
			case 0:
				_, err = s.State(ctx)
			case 1:
				_, err = s.ThinkingLevels(ctx)
			case 2:
				_, err = s.Messages(ctx)
			case 3:
				_, err = s.Stats(ctx)
			}
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent command failed: %v", err)
		}
	}
}
