<h1 align="center">pi Go SDK</h1>

<p align="center">
  <strong>Go SDK for the pi coding harness</strong>
</p>

<p align="center">
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.24%2B-00ADD8?logo=go&amp;logoColor=white" alt="Go 1.24+"></a>
  <a href="https://pkg.go.dev/github.com/Obedience-Corp/pi-go-sdk/pkg/pi"><img src="https://pkg.go.dev/badge/github.com/Obedience-Corp/pi-go-sdk/pkg/pi.svg" alt="Go Reference"></a>
  <img alt="License: Apache-2.0" src="https://img.shields.io/badge/license-Apache--2.0-blue.svg">
</p>

A standard-library-only Go client for [pi](https://pi.dev), the terminal
coding agent. It wraps the installed `pi` binary the same way
`cursor-agent-go` wraps `cursor-agent` and `grok-go-sdk` wraps `grok`:

| Transport | Interface | Use it for |
| --- | --- | --- |
| **RPC** (primary) | `pi --mode rpc`, JSONL over stdio, long-lived | Sessions, streaming, steering, abort, model/thinking control |
| JSON (one shot) | `pi --mode json` | Single prompts with structured events |
| Print helpers | `RunPromptCtx` over JSON mode | Blocking "give me the final text" calls |

Pi's in-process TypeScript SDK stays in Node; this is the subprocess
boundary for Go orchestration systems (Obey, Obey Voice, and anything else
that drives agent harnesses from Go).

> This is an independent Obedience Corp project. It is not affiliated with or
> endorsed by earendil-works / pi.

## Requirements

- Go 1.24 or newer
- pi installed and on `PATH` (or point `PI_BIN` at it)

```bash
pi --version   # compatibility target: see docs/COMPATIBILITY.md
```

## Install

```bash
go get github.com/Obedience-Corp/pi-go-sdk@latest
```

```go
import "github.com/Obedience-Corp/pi-go-sdk/pkg/pi"
```

## Quick start

### One shot

```go
client := pi.NewClient("") // "" locates pi on PATH; prefer pi.LocateBinary() for early failure
result, err := client.RunPromptCtx(ctx, "Summarize this repository", nil)
if err != nil { /* classify with pi.IsKind(err, pi.KindProcess) ... */ }
fmt.Println(result.Text)        // authoritative message_end text
```

### Streaming

```go
events, errs := client.StreamPrompt(ctx, "Review this change", nil)
for ev := range events {
    if u, ok := ev.(*pi.MessageUpdate); ok {
        if d := u.AssistantMessageEvent; d != nil && d.Type == "text_delta" {
            fmt.Print(d.Delta)
        }
    }
}
for err := range errs { if err != nil { log.Println(err) } }
```

### Long-lived session (RPC)

```go
session, err := client.Start(ctx, &pi.RunOptions{NoSession: true})
if err != nil { ... }
defer session.Close()

// Subscribe before prompting if you need events.
go func() {
    for ev := range session.Events() {
        if t, ok := ev.(*pi.ToolExecutionStart); ok {
            log.Println("tool:", t.ToolName)
        }
    }
}()

result, err := session.PromptAndWait(ctx, "Do the thing", nil)
...
_ = session.Abort(ctx)                       // mid-run cancellation
state, _ := session.State(ctx)               // model, session id, streaming flags
models, _ := client.AvailableModels(ctx)     // configured catalog
```

`Prompt` returns as soon as pi accepts the prompt (`started`/`queued`/
`handled`); `PromptAndWait` blocks until `agent_settled`. Steering while a
run is active is explicit — the SDK never guesses `steer` vs `followUp`.

## Safety defaults (read this)

Pi executes its own tools (`read`, `bash`, `edit`, `write`, …) under **pi's**
permission model, not your application's sandbox. Two SDK defaults keep
headless runs safe:

1. **Extension dialogs auto-cancel.** A blocking `select`/`confirm`/`input`/
   `editor` request with no handler is answered `cancelled` immediately, so a
   run can never stall on an invisible prompt. Fire-and-forget notifications
   (`notify`, `setStatus`) are ignored.
2. **Dangerous policies are opt-in and env-guarded.** Install your own
   `pi.ExtensionUIHandler` to answer dialogs deliberately, or import
   `pkg/pi/dangerous` (requires `PI_GO_SDK_DANGEROUS=1`) for an explicit
   auto-approving handler.

Restrict the tool surface itself with `RunOptions`:

```go
&pi.RunOptions{Tools: []string{"read", "grep", "find", "ls"}} // read-only
```

## Errors

Every failure is a `*pi.Error` with a `Kind`:

```text
locate  spawn  protocol  command  invalid  process  cancelled  timeout  closed
```

`pi.IsKind(err, pi.KindCommand)` distinguishes "pi rejected the command"
carrying pi's own message from transport failures. A cancelled context maps
to `cancelled`/`timeout`, never to a generic process error.

## Compatibility

The RPC protocol has no version handshake. The SDK pins
`pi.TestedPiVersion` (currently **1.7.0**), probes capabilities at runtime
(`Version`, `Commands`, `State`), passes unknown event types through as
`pi.UnknownEvent` instead of failing, and documents drift in
[docs/COMPATIBILITY.md](docs/COMPATIBILITY.md).

## Testing

Tests never touch a real model: the package re-executes its own test binary
as a protocol-level pi mock (`internal/mockpi`), covering prompt lifecycle,
dialog cancellation, mid-run crashes, malformed records, >64KiB frames, event
backpressure, and cancellation — all under `-race` with `goleak`.

```bash
just lint        # gofmt + go vet
just test race   # go test -race ./pkg/pi/...
just build all   # library, dangerous, mock binary, examples
just gate        # the release gate
```

## Layout

```text
pkg/pi/              public client (RPC session, one-shot runs, events, errors)
pkg/pi/dangerous/    opt-in auto-approving dialog policy (env-guarded)
internal/mockpi/     protocol-level pi impersonation shared by all tests
test/mockpi/         standalone mock binary (go build ./test/mockpi)
examples/            hello, stream, session
docs/                ARCHITECTURE, CLI_REFERENCE, COMPATIBILITY
```

## License

Apache-2.0