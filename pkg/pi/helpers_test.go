package pi

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/Obedience-Corp/pi-go-sdk/internal/mockpi"
	"go.uber.org/goleak"
)

// TestMain lets this package's test binary double as the pi mock: the SDK
// re-executes os.Executable() with the session's argv, and the child takes
// the mock path before any flag parsing happens.
func TestMain(m *testing.M) {
	if os.Getenv("PI_GO_SDK_MOCK") == "1" {
		os.Exit(mockpi.Run(os.Args[1:], os.Stdin, os.Stdout))
	}
	os.Exit(m.Run())
}

// mockClient returns a client whose binary is this test executable running in
// mock mode.
func mockClient(t *testing.T) *Client {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	c := NewClient(exe)
	c.Env = []string{"PI_GO_SDK_MOCK=1"}
	return c
}

// startMockSession starts an RPC session running the given mock script.
func startMockSession(t *testing.T, script string) *Session {
	t.Helper()
	// Registered before Close so it runs after Close (cleanups are LIFO):
	// every session this helper opens must be goroutine-clean by test end.
	t.Cleanup(func() { goleak.VerifyNone(t) })
	c := mockClient(t)
	env := []string{}
	if script != "" {
		env = append(env, "PI_GO_SDK_MOCK_SCRIPT="+script)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	s, err := c.Start(ctx, &RunOptions{NoSession: true, Env: env})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// callCtx returns a bounded context so a protocol regression fails the test
// instead of hanging it.
func callCtx(t *testing.T) (context.Context, context.CancelFunc) {
	t.Helper()
	return context.WithTimeout(context.Background(), 10*time.Second)
}
