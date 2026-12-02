package pi

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestLiveIntegration drives the real installed pi. It is skipped unless
// PI_LIVE=1 so the default suite stays hermetic and free of model spend; the
// mock suite remains the CI gate. Run it before releases:
//
//	PI_LIVE=1 go test -run TestLiveIntegration ./pkg/pi -v
//
// It verifies exactly the user outcome: locate, probe, prompt, settle, close.
func TestLiveIntegration(t *testing.T) {
	if os.Getenv("PI_LIVE") != "1" {
		t.Skip("set PI_LIVE=1 to run against the installed pi (spends a small model call)")
	}

	bin, err := LocateBinary()
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	client := NewClient(bin)

	probeCtx, cancelProbe := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelProbe()
	version, err := client.Version(probeCtx)
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	if version == "" {
		t.Fatal("empty version")
	}
	if version != TestedPiVersion {
		t.Logf("NOTE: installed pi is %s, tested version is %s (probe-based compatibility applies)",
			version, TestedPiVersion)
	}

	models, err := client.AvailableModels(probeCtx)
	if err != nil {
		t.Fatalf("available models: %v", err)
	}
	if len(models) == 0 {
		t.Fatal("expected a non-empty model catalog")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	session, err := client.Start(ctx, &RunOptions{NoSession: true})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer session.Close()

	result, err := session.PromptAndWait(ctx,
		"Reply with the single word LIVE and nothing else.", nil)
	if err != nil {
		t.Fatalf("prompt: %v", err)
	}
	if result.Text == "" {
		t.Fatal("empty assistant text")
	}
	if result.Disposition != DispositionStarted {
		t.Fatalf("disposition = %q", result.Disposition)
	}
	t.Logf("live result: %q stop=%s session=%s usage=%+v",
		result.Text, result.StopReason, result.SessionID, result.Usage)

	state, err := session.State(ctx)
	if err != nil {
		t.Fatalf("state after run: %v", err)
	}
	if state.SessionID == "" {
		t.Fatal("state missing session id")
	}
}
