package dangerous

import (
	"context"
	"errors"
	"testing"

	"github.com/Obedience-Corp/pi-go-sdk/pkg/pi"
)

func TestNewAutoApproverRequiresGuardEnv(t *testing.T) {
	t.Setenv(EnableVar, "")
	if _, err := NewAutoApprover(); !errors.Is(err, ErrGuarded) {
		t.Fatalf("unset guard = %v", err)
	}
	t.Setenv(EnableVar, "false")
	if _, err := NewAutoApprover(); !errors.Is(err, ErrGuarded) {
		t.Fatalf("falsy guard = %v", err)
	}
	t.Setenv(EnableVar, "1")
	if _, err := NewAutoApprover(); err != nil {
		t.Fatalf("enabled guard = %v", err)
	}
}

func TestAutoApproverAnswers(t *testing.T) {
	t.Setenv(EnableVar, "1")
	a, err := NewAutoApprover()
	if err != nil {
		t.Fatalf("NewAutoApprover: %v", err)
	}
	ctx := context.Background()

	resp, ok := a.HandleExtensionUI(ctx, pi.ExtensionUIRequest{Method: "confirm"})
	if !ok || resp.Confirmed == nil || !*resp.Confirmed {
		t.Fatalf("confirm = %+v, %v", resp, ok)
	}

	resp, ok = a.HandleExtensionUI(ctx, pi.ExtensionUIRequest{Method: "select", Options: []string{"Yes", "Allow", "No"}})
	if !ok || resp.Value != "Allow" {
		t.Fatalf("select should prefer Allow: %+v, %v", resp, ok)
	}
	resp, _ = a.HandleExtensionUI(ctx, pi.ExtensionUIRequest{Method: "select", Options: []string{"One", "Two"}})
	if resp.Value != "One" {
		t.Fatalf("select should fall back to the first option: %+v", resp)
	}

	resp, ok = a.HandleExtensionUI(ctx, pi.ExtensionUIRequest{Method: "input"})
	if !ok || resp.Cancelled {
		t.Fatalf("input = %+v, %v", resp, ok)
	}

	resp, ok = a.HandleExtensionUI(ctx, pi.ExtensionUIRequest{Method: "editor", Prefill: "existing"})
	if !ok || resp.Value != "existing" {
		t.Fatalf("editor = %+v, %v", resp, ok)
	}
}
