# CLI Reference (SDK-relevant)

`pi --help` on the installed version is authoritative — extensions can
register additional flags. This page maps the SDK surface to the pi CLI
subset it wraps. Verified against pi 1.7.0.

## Launch forms

| SDK call | Launch |
| --- | --- |
| `Session` (`Client.Start`) | `pi --mode rpc [flags]` |
| `RunPromptCtx` / `StreamPrompt` | `pi --mode json [flags] <prompt>` |
| `Client.Version` | `pi --version` |
| `Client.AvailableModels` / `Client.Commands` | short-lived RPC session, no prompt |

`RPC mode rejects @file prompt arguments`; one-shot JSON mode accepts
positional messages. Neither mode is interactive.

## Flag mapping (`RunOptions` → argv)

| RunOptions field | pi flag |
| --- | --- |
| `Provider` + `Model` | `--provider` `--model` (provider requires model) |
| `ThinkingLevel` | `--thinking off\|minimal\|low\|medium\|high\|xhigh\|max` |
| `SessionID` | `--session-id` |
| `SessionPath` | `--session <path\|id>` |
| `Continue` / `Resume` | `--continue` / `--resume` |
| `Fork` | `--fork <path\|id>` |
| `SessionDir` | `--session-dir` |
| `AgentDir` | `--agent-dir` |
| `NoSession` | `--no-session` |
| `Name` | `--name` |
| `Tools` | `--tools` (allowlist; `+name`/`-name` adjust defaults) |
| `ExcludeTools` | `--exclude-tools` |
| `NoTools` / `NoBuiltinTools` | `--no-tools` / `--no-builtin-tools` |
| `NoExtensions` / `NoSkills` / `NoContextFiles` | `--no-extensions` / `--no-skills` / `--no-context-files` |
| `Offline` | `--offline` (also sets `PI_OFFLINE=1`) |
| `Approve` / `NoApprove` | `--approve` / `--no-approve` (project trust) |
| `ExtraArgs` | appended verbatim |

Mutual exclusions are validated client-side and return `KindInvalid` before
any process starts: provider-without-model; more than one of
`--session-id`/`--session`/`--continue`/`--resume`; `--fork` with
`--session`/`--continue`/`--resume`/`--no-session`; `--approve` with
`--no-approve`.

`Session.SetModel` splits `provider/model` at the first `/`. Model ids that
contain slashes themselves (hub-style ids) must use `Session.SetModelOn`.

## Commands the SDK wraps (RPC)

prompt, steer, follow_up, abort, clear_queue, new_session, switch_session,
fork, clone, get_fork_messages, get_entries, get_tree, get_state,
get_messages, get_last_assistant_text, set_session_name, set_model,
get_available_models, set_thinking_level, get_available_thinking_levels,
set_steering_mode, set_follow_up_mode, compact, set_auto_compaction,
set_auto_retry, abort_retry, bash, abort_bash, get_session_stats,
export_html, get_commands.

Anything else (future pi commands) is reachable through
`Session.Do(ctx, command, payload, out)`.

## Subcommands NOT wrapped

`pi install` / `remove` / `uninstall` / `update` / `list` / `config` /
`auth` / `mcp` are package, credential, and MCP administration. They run
outside sessions; call the CLI directly from your own code. Credential
commands (`pi auth print-api-key`, `print-bearer-token`) write secrets to
stdout — never log them.

## Environment

| Variable | Read by | Meaning |
| --- | --- | --- |
| `PI_BIN` | SDK | explicit binary path/name (first precedence) |
| `OBEY_PI_BIN` | SDK | workspace fallback binary |
| `PI_GO_SDK_DANGEROUS` | SDK (`dangerous`) | must be `1` to construct auto-approve policies |
| `PI_CODING_AGENT_DIR` | pi | config directory (default `~/.pi/agent`) |
| `PI_CODING_AGENT_SESSION_DIR` | pi | session storage |
| `PI_OFFLINE` | pi | disable startup network operations |
| provider keys (`ANTHROPIC_API_KEY`, …) | pi | forwarded untouched via the layered environment |

Environment layering for a spawned process: inherited base → `Client.Env` →
`RunOptions.Env` → typed SDK variables. Later entries win.

## Exit behavior

- One-shot JSON: failed/aborted runs are classified from stop reasons and
  exit codes into `KindProcess`; partial text is still returned.
- `pi auth check`: `0` ready, `1` not ready, `2` invalid (CLI only).
- RPC: shutdown is `agent_settled`-driven; the SDK reports any unexpected
  exit as `KindProcess`.