# Architecture

## Shape

The SDK is a process wrapper. It never speaks to a pi server itself: it
spawns the installed `pi` binary, passes overrides through argv and the
environment, and decodes what pi writes to stdout.

```
your code
   |
   |  pi.Client / pi.Session
   v
exec.CommandContext ---> pi --mode rpc   (long-lived JSONL session)
                    \--> pi --mode json  (one-shot event stream)
                    \--> pi --version    (capability/version probe)

stdin  <-- command   {"id":"req-1","type":"prompt","message":"..."}
stdout --> response  {"id":"req-1","type":"response","command":"prompt",...}
       --> event     {"type":"message_update","assistantMessageEvent":{...}}
       --> ui        {"type":"extension_ui_request","id":"...","method":"select",...}
```

`LocateBinary` resolves `$PI_BIN`, then `$OBEY_PI_BIN`, then `pi` on `$PATH`
with a guard that skips directories named `pi` (which `exec.LookPath`
accepts). The SDK never hardcodes `~/.pi/agent`; config indirection is
`RunOptions.AgentDir` / pi's own environment.

## Packages

| Path | Contents |
| --- | --- |
| `pkg/pi` | public client surface |
| `pkg/pi/dangerous` | auto-approving dialog handler, gated on `PI_GO_SDK_DANGEROUS` |
| `internal/mockpi` | protocol-level pi impersonation (shared by tests and the standalone mock) |
| `test/mockpi` | `main` wrapper for manual protocol runs |
| `examples` | compile-verified against the public API |

Inside `pkg/pi`:

| File | Responsibility |
| --- | --- |
| `pi.go` | package doc, `TestedPiVersion` |
| `locate.go` | binary resolution and the executable-file guard |
| `options.go` | `RunOptions`, flag building, env layering, validation, prompt payload |
| `client.go` | `Client`, `Version`, catalog/command probes |
| `run.go` | one-shot `RunPromptCtx` / `StreamPrompt` over `--mode json` |
| `session.go` | RPC transport, command correlator, lifecycle, all typed commands |
| `events.go` | typed event taxonomy, `decodeEvent`, `UnknownEvent` passthrough |
| `extension_ui.go` | dialog/notification requests, default-cancel policy |
| `state.go` / `models.go` / `result.go` | snapshots, catalog, run results |
| `errors.go` | `Error`, `Kind`, `Classify`/`IsKind` |

## Session process model

One `Session` owns exactly one child process:

- **Reader**: a single goroutine reads stdout with `bufio.Reader.ReadBytes('\n')`
  (no 64KiB token limit — a multi-megabyte `message_end` must survive),
  classifies each record as `response`, `extension_ui_request`, or event, and
  never stops until EOF.
- **Writer**: a mutex serializes commands; ids are monotonic (`req-1`, …).
- **Correlator**: `map[id]chan rpcResult`; a response with no match becomes a
  protocol diagnostic instead of a hang. Command handling is asynchronous, so
  correlation is by id, never by order.
- **Dispatch**: listeners (internal state machines such as `PromptAndWait`)
  run first and synchronously — they must be fast and must not call session
  methods. Then the record goes to the bounded `Events()` channel: on
  overflow the oldest non-terminal record is dropped and counted in
  `DroppedEvents()`; terminal lifecycle events get bounded retries. A slow
  or absent consumer can therefore never stall pi (pi honors stdout
  backpressure).
- **Extension UI**: dialog requests are answered inline by the default
  cancel policy, or handed to an installed `ExtensionUIHandler` on a
  goroutine so a slow handler cannot stall routing. Fire-and-forget records
  are delivered for display only.
- **Shutdown**: `Close` closes stdin (pi disposes and exits), then escalates
  SIGTERM → SIGKILL with bounded grace, and returns only after the process is
  reaped. An unexpected exit fails all in-flight commands with `KindProcess`,
  closes `Events()`, and makes later calls fail fast.

## One-shot model

`StreamPrompt` builds `pi --mode json` per call: the session header becomes
`*SessionHeader`, pi's JSONL event stream is decoded with the same event
taxonomy, and transport/process failures arrive on the error channel after
events close. `RunPromptCtx` assembles the authoritative result (text from
`message_end`, never replayed deltas) and classifies stop reasons (`error`,
`aborted`, `length`) and exit codes as `KindProcess`.

## Test architecture

There is no live-model dependency in CI. `TestMain` re-executes the test
binary in mock mode (`PI_GO_SDK_MOCK=1`), so every session test drives the
full transport against `internal/mockpi`. Scripts select behaviors: fast run,
blocking dialog, mid-run crash, malformed records, oversized frames, event
flood, and a hanging run for cancellation. The same code powers the
standalone `test/mockpi` binary, so the fixture protocol cannot drift.