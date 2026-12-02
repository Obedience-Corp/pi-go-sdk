// Package pi is a Go client for the pi coding harness.
//
// The SDK wraps the installed pi binary. Its primary transport is pi's RPC
// mode — a long-lived subprocess speaking JSONL commands, responses, and
// events over stdio — with one-shot print/JSON helpers for simple runs.
//
//	client, err := pi.NewClient("")           // "" locates `pi` on PATH
//	if err != nil { ... }
//	result, err := client.RunPromptCtx(ctx, "hello", nil)
//
// Version policy, transport details, and the tested pi version live in
// docs/COMPATIBILITY.md. The design reference for this module is the
// pi-go-sdk workitem in the Obedience Corp camp.
package pi

// TestedPiVersion is the pi release this SDK was developed and tested
// against. The RPC protocol has no version handshake; see
// Client.Version and Client.Commands for capability probing.
const TestedPiVersion = "1.7.0"
