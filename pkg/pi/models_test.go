package pi

import (
	"context"
	"testing"
	"time"
)

func TestAvailableModelsThroughClient(t *testing.T) {
	c := mockClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	models, err := c.AvailableModels(ctx)
	if err != nil {
		t.Fatalf("AvailableModels: %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("got %d models", len(models))
	}
	if models[0].ID != "mock-model" || models[0].Provider != "mock" || !models[0].Reasoning {
		t.Fatalf("model[0] = %+v", models[0])
	}
	if models[0].ContextWindow != 100000 || models[0].MaxTokens != 8192 {
		t.Fatalf("context fields lost: %+v", models[0])
	}
	if models[0].ThinkingLevelMap == nil || models[0].ThinkingLevelMap["max"] != nil {
		t.Fatalf("thinkingLevelMap nulls must decode to nil pointers: %v", models[0].ThinkingLevelMap)
	}
	if models[1].ID != "mock-mini" {
		t.Fatalf("model[1] = %+v", models[1])
	}

	// Exact (case-insensitive), fuzzy, and miss.
	if got := ModelByFuzzyID(models, "MOCK-MODEL"); got == nil || got.ID != "mock-model" {
		t.Fatalf("exact match = %+v", got)
	}
	if got := ModelByFuzzyID(models, "mini"); got == nil || got.ID != "mock-mini" {
		t.Fatalf("fuzzy match = %+v", got)
	}
	if got := ModelByFuzzyID(models, "gpt-nothing"); got != nil {
		t.Fatalf("miss must be nil, got %+v", got)
	}
}

func TestCommandsThroughClient(t *testing.T) {
	c := mockClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	commands, err := c.Commands(ctx)
	if err != nil {
		t.Fatalf("Commands: %v", err)
	}
	if len(commands) != 1 || commands[0].Name != "fix-tests" {
		t.Fatalf("commands = %+v", commands)
	}
	if commands[0].SourceInfo == nil || commands[0].SourceInfo.Path == "" {
		t.Fatalf("source info lost: %+v", commands[0])
	}
}

func TestVersionThroughMockBinary(t *testing.T) {
	c := mockClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	v, err := c.Version(ctx)
	if err != nil {
		t.Fatalf("Version: %v", err)
	}
	if v != TestedPiVersion {
		t.Fatalf("version = %q, want %q", v, TestedPiVersion)
	}
}
