# Changelog

All notable changes to this project are documented here.
Format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/);
versioning follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.1.1] - 2026-12-02

### Added

- `RunOptions.AppendSystemPrompt` (`--append-system-prompt`) for
  host-controlled additive system-prompt text. First consumer: the Obey
  `piharness` adapter, which appends the skills index, campaign orientation,
  and mode fragments on every turn.

## [0.1.0] - 2026-12-01

First release. Wraps pi `1.7.0` (`pi.TestedPiVersion`).

### Added

- **RPC session transport** (`Client.Start` → `pi --mode rpc`): JSONL command
  correlation by id, typed event decoding, `Prompt` / `PromptAndWait` /
  `Steer` / `FollowUp` / `WaitIdle` / `Abort`, and graceful shutdown
  (stdin EOF → SIGTERM → SIGKILL escalation).
- **Typed command surface**: state, messages, last-assistant-text, model and
  thinking-level control, compact, bash, stats, session tree
  (`new_session`, `switch_session`, `fork`, `clone`, entries, tree),
  queue modes, auto-retry, export, `get_commands` probe, plus `Session.Do`
  as an escape hatch for unwrapped commands.
- **One-shot transports**: `RunPromptCtx` (authoritative result, stop-reason
  and exit-code classification) and `StreamPrompt` (event channel) over
  `--mode json`.
- **Event taxonomy** matching pi's JSON stream, with `UnknownEvent`
  passthrough so newer pi releases cannot break older clients.
- **Safety defaults**: extension dialogs (`select`/`confirm`/`input`/`editor`)
  are auto-cancelled when no handler is installed, so headless runs cannot
  stall on an invisible prompt; fire-and-forget notifications are delivered
  to an installed handler only.
- **`pkg/pi/dangerous`**: explicit auto-approving dialog policy, gated on
  `PI_GO_SDK_DANGEROUS=1`.
- **Error model**: `*pi.Error` with `Kind` (`locate`, `spawn`, `protocol`,
  `command`, `invalid`, `process`, `cancelled`, `timeout`, `closed`),
  `IsKind`/`Classify`.
- **Binary resolution**: `PI_BIN` → `OBEY_PI_BIN` → `PATH`, with a guard that
  rejects directories and non-executable entries.
- **Options**: provider/model/thinking, session selection and persistence,
  tool allowlist/denylist, resource toggles, project trust
  (`--approve`/`--no-approve`), offline mode, env layering; mutually exclusive
  combinations rejected client-side as `KindInvalid` before any process runs.
- **Testing**: protocol-level `internal/mockpi` shared by the package tests
  (via test-binary re-exec) and the standalone `test/mockpi` binary; scripts
  cover blocking dialogs, mid-run crashes, malformed records, >64KiB frames,
  event floods, and hanging runs; all under `-race` with `goleak`.
- **Opt-in live gate**: `PI_LIVE=1 go test -run TestLiveIntegration ./pkg/pi`
  drives the installed pi for release verification.
- **Tooling**: modular `justfile` (`lint`, `test race`, `build all`,
  `coverage`, `gate`), examples (`hello`, `stream`, `session`), and docs
  (`ARCHITECTURE`, `CLI_REFERENCE`, `COMPATIBILITY`).

### Known limitations

- The RPC protocol has no version handshake; compatibility is probe-based
  (see `docs/COMPATIBILITY.md`).
- Project-trust behavior in RPC mode is undocumented upstream; the SDK
  exposes both flags but does not assume a default.
- Pi runs its own tools under pi's permission model; restricting them is the
  caller's job (`RunOptions.Tools` / `ExcludeTools`).