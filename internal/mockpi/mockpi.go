// Package mockpi impersonates the pi binary at the protocol level.
//
// Both the standalone test/mockpi binary and the package pi tests (which
// re-exec their own test binary through TestMain) share this implementation,
// so the fixture protocol can never drift between them.
//
// Behavior is selected with PI_GO_SDK_MOCK_SCRIPT:
//
//	""       fast, well-behaved run
//	"dialog" a blocking extension select dialog before the run events
//	"crash"  the process exits mid-run without agent_settled
//	"hang"   prompt accepted, no run events until abort
//	"flood"  a fast run plus enough events to overflow a bounded channel
//	"junk"   malformed and typeless records before the first response
//	"mega"   a >64KiB message_end record (framing at scale)
//	"slow"   paced deltas (20 x 5ms)
//
// One-shot (--mode json) runs honor additional env knobs:
//
//	MOCKPI_HANG=1  stay alive after the session header (cancellation tests)
//	MOCKPI_EXIT=n  exit code after the run
//	MOCKPI_STOP=x  final stopReason (error/aborted/length override)
//	MOCKPI_LIE=1   stream "STREAMED…" deltas but end with "FINAL" text
package mockpi

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

type mock struct {
	mu        sync.Mutex
	out       io.Writer
	script    string
	lastText  string
	streaming bool
	dialogs   map[string]chan ExtensionUIResponse
	stopped   bool
	exitAfter int
}

// ExtensionUIResponse mirrors the client-side wire shape.
type ExtensionUIResponse struct {
	Value     any   `json:"value,omitempty"`
	Confirmed *bool `json:"confirmed,omitempty"`
	Cancelled bool  `json:"cancelled,omitempty"`
}

// Run executes the mock and returns the process exit code.
func Run(argv []string, in io.Reader, out io.Writer) int {
	if containsArg(argv, "--version") || containsArg(argv, "-v") {
		_, _ = io.WriteString(out, "1.7.0\n")
		return 0
	}
	m := &mock{
		out:     out,
		script:  envOr("PI_GO_SDK_MOCK_SCRIPT", ""),
		dialogs: map[string]chan ExtensionUIResponse{},
	}
	if modeOf(argv) == "json" {
		return m.runOneShot(argv)
	}
	return m.runRPC(in)
}

func modeOf(argv []string) string {
	for i, a := range argv {
		if a == "--mode" && i+1 < len(argv) {
			return argv[i+1]
		}
		if strings.HasPrefix(a, "--mode=") {
			return strings.TrimPrefix(a, "--mode=")
		}
	}
	return ""
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func containsArg(argv []string, want string) bool {
	for _, a := range argv {
		if a == want {
			return true
		}
	}
	return false
}

func envInt(key string) int {
	var n int
	_, _ = fmt.Sscanf(os.Getenv(key), "%d", &n)
	return n
}

// --- record emission ---

func (m *mock) emit(value any) {
	line, err := json.Marshal(value)
	if err != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	_, _ = m.out.Write(append(line, '\n'))
}

func (m *mock) emitRaw(s string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, _ = m.out.Write([]byte(s))
}

func (m *mock) respond(id, command string, success bool, errMsg string, data any) {
	rec := map[string]any{"id": id, "type": "response", "command": command, "success": success}
	if !success {
		rec["error"] = errMsg
	}
	if data != nil {
		rec["data"] = data
	}
	m.emit(rec)
}

// --- fixtures ---

func fixtureModels() map[string]any {
	return map[string]any{"models": []any{
		map[string]any{
			"id": "mock-model", "name": "Mock Model", "api": "mock-api",
			"provider": "mock", "reasoning": true, "input": []string{"text"},
			"cost":          map[string]any{"input": 1.0, "output": 2.0, "cacheRead": 0.1},
			"contextWindow": 100000, "maxTokens": 8192, "type": "chat",
			"thinkingLevelMap": map[string]any{"off": "none", "high": "high", "max": nil},
		},
		map[string]any{"id": "mock-mini", "name": "Mock Mini", "provider": "mock",
			"contextWindow": 32000, "maxTokens": 4096},
	}}
}

func (m *mock) fixtureState() map[string]any {
	return map[string]any{
		"model": map[string]any{
			"id": "mock-model", "name": "Mock Model", "provider": "mock",
			"reasoning": true, "input": []string{"text"},
			"contextWindow": 100000, "maxTokens": 8192, "api": "mock-api",
			"cost": map[string]any{"input": 0.0, "output": 0.0},
		},
		"thinkingLevel":         "medium",
		"isStreaming":           m.isStreaming(),
		"isCompacting":          false,
		"steeringMode":          "one-at-a-time",
		"followUpMode":          "one-at-a-time",
		"sessionId":             "mock-session",
		"autoCompactionEnabled": true,
		"messageCount":          0,
		"pendingMessageCount":   0,
	}
}

func (m *mock) isStreaming() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.streaming
}

func (m *mock) setStreaming(v bool) {
	m.mu.Lock()
	m.streaming = v
	m.mu.Unlock()
}

// --- run emission (shared by rpc prompt and json one-shot) ---

func (m *mock) emitRun(message string) {
	text := "MOCK:" + message
	endText := text
	streamText := text
	if os.Getenv("MOCKPI_LIE") == "1" {
		streamText = "STREAMED answer"
		endText = "FINAL"
	}
	if m.script == "mega" {
		endText = strings.Repeat("x", 1<<20) + "END"
	}
	stop := envOr("MOCKPI_STOP", "end_success")
	usage := map[string]any{"input": 7, "output": 3, "totalTokens": 10,
		"cost": map[string]any{"input": 0.01, "output": 0.02, "total": 0.03}}

	m.emit(map[string]any{"type": "agent_start"})
	m.emit(map[string]any{"type": "turn_start"})
	m.emit(map[string]any{"type": "message_start",
		"message": map[string]any{"role": "user", "content": message}})
	m.emit(map[string]any{"type": "message_end",
		"message": map[string]any{"role": "user", "content": message}})
	m.emit(map[string]any{"type": "message_start",
		"message": map[string]any{"role": "assistant", "content": []any{}, "stopReason": "pending"}})

	paced := m.script == "slow"
	half := len(streamText) / 2
	if half == 0 {
		half = len(streamText)
	}
	deltas := []string{streamText[:half], streamText[half:]}
	if len(deltas) > 1 && deltas[1] == "" {
		deltas = deltas[:1]
	}
	for i, d := range deltas {
		upd := map[string]any{"type": "message_update",
			"assistantMessageEvent": map[string]any{"type": "text_delta", "contentIndex": 0, "delta": d}}
		if i == len(deltas)-1 {
			upd["usage"] = usage
		}
		m.emit(upd)
		if paced {
			time.Sleep(5 * time.Millisecond)
		}
	}
	m.emit(map[string]any{"type": "message_end",
		"message": map[string]any{
			"role": "assistant",
			"content": []any{
				map[string]any{"type": "text", "text": endText},
			},
			"stopReason": stop,
			"usage":      usage,
		}})
	m.setLastText(endText)
	m.emit(map[string]any{"type": "turn_end",
		"message":     map[string]any{"role": "assistant", "content": endText},
		"toolResults": []any{}})
	m.emit(map[string]any{"type": "agent_end", "messages": []any{}, "willRetry": false})

	if m.script == "flood" {
		for i := 0; i < 400; i++ {
			m.emit(map[string]any{"type": "entry_appended",
				"entry": map[string]any{"type": "custom", "id": fmt.Sprintf("%04d", i)}})
		}
	}
	m.emit(map[string]any{"type": "agent_settled", "aborted": false})
	m.setStreaming(false)
}

func (m *mock) setLastText(t string) {
	m.mu.Lock()
	m.lastText = t
	m.mu.Unlock()
}

// --- dialog script ---

func (m *mock) handlePrompt(id, message string) {
	switch m.script {
	case "notify":
		m.respond(id, "prompt", true, "", map[string]any{"disposition": "started"})
		m.emit(map[string]any{"type": "extension_ui_request", "id": "note-1",
			"method": "notify", "message": "running", "notifyType": "info"})
		m.setStreaming(true)
		m.emitRun(message)
		return
	case "dialog":
		m.respond(id, "prompt", true, "", map[string]any{"disposition": "started"})
		dialogID := "dlg-1"
		wait := make(chan ExtensionUIResponse, 1)
		m.mu.Lock()
		m.dialogs[dialogID] = wait
		m.mu.Unlock()
		// Server-side default resolution: pi would auto-resolve at timeout.
		time.AfterFunc(2500*time.Millisecond, func() {
			wait <- ExtensionUIResponse{Cancelled: true}
		})
		m.emit(map[string]any{"type": "extension_ui_request", "id": dialogID,
			"method": "select", "title": "Allow dangerous command?",
			"options": []string{"Allow", "Block"}, "timeout": 2500})
		go func() {
			<-wait // resolved by the client or by timeout above
			m.setStreaming(true)
			m.emitRun(message)
		}()
		return
	case "crash":
		m.respond(id, "prompt", true, "", map[string]any{"disposition": "started"})
		m.setStreaming(true)
		m.emit(map[string]any{"type": "agent_start"})
		// Die mid-run without agent_settled so the SDK observes a crash,
		// not a silent hang: the process must actually exit.
		m.mu.Lock()
		m.stopped = true
		m.exitAfter = 3
		m.mu.Unlock()
		return
	case "hang":
		m.setStreaming(true)
		m.respond(id, "prompt", true, "", map[string]any{"disposition": "started"})
		return
	default:
		m.setStreaming(true)
		m.respond(id, "prompt", true, "", map[string]any{"disposition": "started"})
		m.emitRun(message)
	}
}

// --- rpc loop ---

func (m *mock) runRPC(in io.Reader) int {
	if m.script == "junk" {
		m.emitRaw("this is not json\n")
		m.emitRaw("{\"no_type_field\":true}\n")
	}
	reader := bufio.NewReader(in)
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			m.handleCommand([]byte(strings.TrimRight(string(line), "\r\n")))
		}
		m.mu.Lock()
		stopped := m.stopped
		code := m.exitAfter
		m.mu.Unlock()
		if stopped {
			return code
		}
		if err != nil {
			return exitCode()
		}
	}
}

func (m *mock) handleCommand(line []byte) {
	if len(line) == 0 || !json.Valid(line) {
		m.emit(map[string]any{"type": "response", "command": "parse",
			"success": false, "error": "Failed to parse command"})
		return
	}
	var cmd struct {
		ID   string          `json:"id"`
		Type string          `json:"type"`
		Data json.RawMessage `json:"-"`
	}
	if err := json.Unmarshal(line, &cmd); err != nil {
		m.emit(map[string]any{"type": "response", "command": "parse",
			"success": false, "error": "Failed to parse command"})
		return
	}
	var fields map[string]any
	_ = json.Unmarshal(line, &fields)

	switch cmd.Type {
	case "prompt":
		msg, _ := fields["message"].(string)
		m.handlePrompt(cmd.ID, msg)
	case "steer", "follow_up":
		m.respond(cmd.ID, cmd.Type, true, "", map[string]any{"disposition": "queued"})
	case "get_state":
		m.respond(cmd.ID, cmd.Type, true, "", m.fixtureState())
	case "get_available_models":
		m.respond(cmd.ID, cmd.Type, true, "", fixtureModels())
	case "get_available_thinking_levels":
		m.respond(cmd.ID, cmd.Type, true, "", map[string]any{"levels": []string{"off", "low", "medium", "high"}})
	case "get_commands":
		m.respond(cmd.ID, cmd.Type, true, "", map[string]any{"commands": []any{
			map[string]any{"name": "fix-tests", "description": "Fix the failing tests",
				"source": "prompt", "sourceInfo": map[string]any{"path": "/tmp/fix-tests.md"}}}})
	case "get_session_stats":
		m.respond(cmd.ID, cmd.Type, true, "", map[string]any{
			"sessionId": "mock-session", "userMessages": 1, "assistantMessages": 1,
			"totalMessages": 2, "tokens": map[string]any{"input": 7, "output": 3, "total": 10},
			"cost":         0.03,
			"contextUsage": map[string]any{"tokens": 10, "contextWindow": 100000, "percent": 1}})
	case "get_messages":
		m.respond(cmd.ID, cmd.Type, true, "", map[string]any{"messages": []any{
			map[string]any{"role": "user", "content": "hi"},
			map[string]any{"role": "assistant", "content": "hello"}}})
	case "get_last_assistant_text":
		m.mu.Lock()
		text := m.lastText
		m.mu.Unlock()
		if text == "" {
			m.respond(cmd.ID, cmd.Type, true, "", map[string]any{"text": nil})
		} else {
			m.respond(cmd.ID, cmd.Type, true, "", map[string]any{"text": text})
		}
	case "set_model":
		provider, _ := fields["provider"].(string)
		modelID, _ := fields["modelId"].(string)
		if modelID == "" || provider == "" {
			m.respond(cmd.ID, cmd.Type, false, "Model not found: undefined/undefined", nil)
		} else if modelID == "not-a-model" {
			m.respond(cmd.ID, cmd.Type, false, fmt.Sprintf("Model not found: %s/%s", provider, modelID), nil)
		} else {
			m.respond(cmd.ID, cmd.Type, true, "", nil)
		}
	case "set_thinking_level":
		m.respond(cmd.ID, cmd.Type, true, "", nil)
		level, _ := fields["level"].(string)
		m.emit(map[string]any{"type": "thinking_level_changed", "level": level})
	case "set_steering_mode", "set_follow_up_mode", "set_auto_compaction",
		"set_auto_retry", "abort_retry", "set_session_name", "abort_bash":
		m.respond(cmd.ID, cmd.Type, true, "", nil)
	case "new_session", "switch_session", "clone":
		m.respond(cmd.ID, cmd.Type, true, "", map[string]any{"cancelled": false})
	case "fork":
		m.respond(cmd.ID, cmd.Type, true, "", map[string]any{"text": "first prompt", "cancelled": false})
	case "get_fork_messages":
		m.respond(cmd.ID, cmd.Type, true, "", map[string]any{"messages": []any{}})
	case "get_entries":
		m.respond(cmd.ID, cmd.Type, true, "", map[string]any{"entries": []any{}, "leafId": nil})
	case "get_tree":
		m.respond(cmd.ID, cmd.Type, true, "", map[string]any{"tree": []any{}, "leafId": nil})
	case "clear_queue":
		m.respond(cmd.ID, cmd.Type, true, "", map[string]any{"steering": []any{}, "followUp": []any{}})
	case "export_html":
		m.respond(cmd.ID, cmd.Type, true, "", map[string]any{"path": "/tmp/session.html"})
	case "compact":
		m.respond(cmd.ID, cmd.Type, true, "", map[string]any{"summary": "compressed", "tokensBefore": 100})
	case "bash":
		m.respond(cmd.ID, cmd.Type, true, "", map[string]any{
			"output": "mock output\n", "exitCode": 0, "cancelled": false, "truncated": false})
		upd := map[string]any{"type": "bash_execution_update", "delta": "mock output\n"}
		if cmd.ID != "" {
			upd["id"] = cmd.ID
		}
		m.emit(upd)
	case "abort":
		if m.isStreaming() {
			m.setStreaming(false)
			m.emit(map[string]any{"type": "agent_settled", "aborted": true})
		}
		m.respond(cmd.ID, cmd.Type, true, "", nil)
	case "extension_ui_response":
		id, _ := fields["id"].(string)
		m.mu.Lock()
		ch := m.dialogs[id]
		delete(m.dialogs, id)
		m.mu.Unlock()
		if ch != nil {
			var resp ExtensionUIResponse
			_ = json.Unmarshal(line, &resp)
			select {
			case ch <- resp:
			default:
			}
		}
	default:
		m.respond(cmd.ID, cmd.Type, false, fmt.Sprintf("unknown command %q", cmd.Type), nil)
	}
}

// --- one-shot json mode ---

func (m *mock) runOneShot(argv []string) int {
	m.emit(map[string]any{"type": "session", "version": 3, "id": "mock-session",
		"timestamp": "2026-12-01T00:00:00.000Z", "cwd": "/tmp"})
	if os.Getenv("MOCKPI_HANG") == "1" {
		time.Sleep(60 * time.Second)
		return exitCode()
	}
	message := positionalPrompt(argv)
	m.emitRun(message)
	return exitCode()
}

func exitCode() int { return envInt("MOCKPI_EXIT") }

// positionalPrompt extracts the trailing message arguments the way the CLI
// does: flags take their values, the rest are messages.
func positionalPrompt(argv []string) string {
	needsValue := map[string]bool{
		"--mode": true, "--model": true, "--provider": true, "--thinking": true,
		"--session": true, "--session-id": true, "--session-dir": true,
		"--agent-dir": true, "--name": true, "--tools": true, "--exclude-tools": true,
		"--export": true, "--system-prompt": true, "--append-system-prompt": true,
		"--models": true, "--use-theme": true, "--tui-mode": true,
	}
	var positional []string
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		if a == "--" {
			positional = append(positional, argv[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") {
			if needsValue[a] {
				i++
			}
			continue
		}
		positional = append(positional, a)
	}
	return strings.Join(positional, " ")
}
