# Compatibility

## Tested version

| Item | Value |
| --- | --- |
| `pi.TestedPiVersion` | `1.7.0` |
| Package | `@earendil-works/pi-coding-agent@1.7.0` |
| Go | 1.24+ (developed with 1.27) |

## Why there is no version gate

Pi's RPC protocol has **no version handshake**: no `hello`, no protocol
number in any record. Gating on a version string would be theater, so the
SDK probes instead:

| Probe | Command | Use |
| --- | --- | --- |
| `Client.Version` | `pi --version` | display, logging, explicit checks |
| `InstalledVersionMatches` | `pi --version` vs `TestedPiVersion` | test/preflight drift detection |
| `Client.Commands` | `get_commands` | extension/template/skill surface |
| `Session.ThinkingLevels` | `get_available_thinking_levels` | capability-gated control |
| `Session.State` | `get_state` | model, session, stream flags |

Failures degrade: an unknown response field is ignored (JSON decoding is
field-tolerant), an unknown event type becomes `pi.UnknownEvent` with the raw
record preserved, and a command the installed pi does not recognize returns
`KindCommand` with pi's own error text.

## Wire contracts pinned by tests

The mock fixture protocol in `internal/mockpi` encodes the shapes this SDK
relies on, all verified against pi 1.7.0 docs and live probes:

- record families: command / response / session event / extension UI;
- `response`: `{id, type, command, success, error?, data?}` — correlation by
  id; `success:false` carries pi's message;
- `get_state` / `get_available_models` (`data.models`), `get_commands`,
  `get_session_stats` (tokens report `total`, unlike message usage
  `totalTokens`), `get_messages`, `get_last_assistant_text`;
- `set_model` requires `{provider, modelId}` — split at the first `/`, or use
  `SetModelOn` for hub-style ids that contain slashes;
- `prompt` → `data.disposition` ∈ `started | queued | handled`; completion is
  `agent_settled`, **not** `agent_end`;
- `message_update` deltas are transient; `message_end` is authoritative;
- a successful live run reports `message_end` `stopReason: "stop"` (observed
  1.7.0); the SDK treats every stop reason except `error`/`aborted`/`length`
  as success;
- extension UI: dialog methods block for `extension_ui_response`,
  fire-and-forget methods expect nothing.

## Known gaps / follow-ups

- **Exit codes after RPC shutdown** are not documented by pi; the SDK treats
  any unexpected exit as `KindProcess` and reports the wait error verbatim.
- **Project trust** (`--approve`/`--no-approve`) behavior in RPC mode is
  undocumented; the SDK exposes both flags but does not assume a default.
  Headless callers should pass `NoApprove` explicitly.
- **`ToolCalling` semantics**: pi runs its own tools; caller-supplied function
  tools are not part of the RPC protocol.

## Drifting pi

1. Run the suite against the new pi (`PI_BIN` or PATH override).
2. `InstalledVersionMatches` will report the mismatch — expected, not fatal.
3. New event types surface as `UnknownEvent` (add a typed struct).
4. Response shape changes fail mock assertions — update `internal/mockpi` and
   the typed structs together, then bump `TestedPiVersion`.