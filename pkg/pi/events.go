package pi

import (
	"encoding/json"
	"strings"
)

// Event is a decoded record from pi: either a session event from the run
// stream or the session header record of a Json-mode run. Type() returns the
// pi record type. Records the SDK does not know decode to UnknownEvent so a
// newer pi cannot break older clients.
type Event interface {
	Type() string
}

// --- session header (Json mode) ---

// SessionHeader is the first record of a --mode json run. RPC mode does not
// emit it; use Session.State for RPC session identity.
type SessionHeader struct {
	Version   int    `json:"version"`
	ID        string `json:"id"`
	Timestamp string `json:"timestamp"`
	Cwd       string `json:"cwd"`
}

func (SessionHeader) Type() string { return "session" }

// --- agent and turn lifecycle ---

type AgentStart struct{}

func (AgentStart) Type() string { return "agent_start" }

type AgentEnd struct {
	Messages  []Message `json:"messages"`
	WillRetry bool      `json:"willRetry"`
}

func (AgentEnd) Type() string { return "agent_end" }

// AgentSettled means pi has no remaining automatic work (retries, overflow
// recovery, compaction, queued messages) for this run. AgentEnd does not.
type AgentSettled struct {
	Aborted bool `json:"aborted"`
}

func (AgentSettled) Type() string { return "agent_settled" }

type TurnStart struct{}

func (TurnStart) Type() string { return "turn_start" }

type TurnEnd struct {
	Message     *Message        `json:"message"`
	ToolResults json.RawMessage `json:"toolResults"`
}

func (TurnEnd) Type() string { return "turn_end" }

// --- messages ---

type MessageStart struct {
	Message *Message `json:"message"`
}

func (MessageStart) Type() string { return "message_start" }

// MessageUpdate carries a delta-only assistant content update. Assemble text
// from deltas, then replace with the authoritative MessageEnd content.
type MessageUpdate struct {
	Usage                 *Usage                 `json:"usage,omitempty"`
	AssistantMessageEvent *AssistantMessageEvent `json:"assistantMessageEvent,omitempty"`
}

func (MessageUpdate) Type() string { return "message_update" }

// MessageEnd is the authoritative completed message.
type MessageEnd struct {
	Message *Message `json:"message"`
}

func (MessageEnd) Type() string { return "message_end" }

// AssistantMessageEvent is the nested, discriminated streaming update.
type AssistantMessageEvent struct {
	Type         string          `json:"type"`
	ContentIndex int             `json:"contentIndex,omitempty"`
	Delta        string          `json:"delta,omitempty"`
	Content      json.RawMessage `json:"content,omitempty"`
	ToolCall     json.RawMessage `json:"toolCall,omitempty"`
	Reason       string          `json:"reason,omitempty"`
	Error        string          `json:"error,omitempty"`
}

// --- tool execution ---

type ToolExecutionStart struct {
	ToolCallID string          `json:"toolCallId"`
	ToolName   string          `json:"toolName"`
	Args       json.RawMessage `json:"args,omitempty"`
}

func (ToolExecutionStart) Type() string { return "tool_execution_start" }

type ToolExecutionUpdate struct {
	ToolCallID    string          `json:"toolCallId"`
	ToolName      string          `json:"toolName"`
	PartialResult json.RawMessage `json:"partialResult,omitempty"`
}

func (ToolExecutionUpdate) Type() string { return "tool_execution_update" }

type ToolExecutionEnd struct {
	ToolCallID string          `json:"toolCallId"`
	ToolName   string          `json:"toolName"`
	Result     json.RawMessage `json:"result,omitempty"`
	IsError    bool            `json:"isError,omitempty"`
	DurationMS *int64          `json:"durationMs,omitempty"`
}

func (ToolExecutionEnd) Type() string { return "tool_execution_end" }

// --- queue and state ---

type QueueUpdate struct {
	Steering []string `json:"steering"`
	FollowUp []string `json:"followUp"`
}

func (QueueUpdate) Type() string { return "queue_update" }

type EntryAppended struct {
	Entry json.RawMessage `json:"entry"`
}

func (EntryAppended) Type() string { return "entry_appended" }

// SessionInfoChanged reports a display-name change; Name nil clears it.
type SessionInfoChanged struct {
	Name *string `json:"name,omitempty"`
}

func (SessionInfoChanged) Type() string { return "session_info_changed" }

type ThinkingLevelChanged struct {
	Level string `json:"level"`
}

func (ThinkingLevelChanged) Type() string { return "thinking_level_changed" }

// --- compaction ---

type CompactionStart struct {
	Reason string `json:"reason"` // manual | threshold | overflow
}

func (CompactionStart) Type() string { return "compaction_start" }

type CompactionEnd struct {
	Reason       string          `json:"reason,omitempty"`
	Result       json.RawMessage `json:"result,omitempty"`
	Aborted      bool            `json:"aborted,omitempty"`
	WillRetry    bool            `json:"willRetry,omitempty"`
	ErrorMessage string          `json:"errorMessage,omitempty"`
}

func (CompactionEnd) Type() string { return "compaction_end" }

// --- retries ---

type AutoRetryStart struct {
	Attempt      int    `json:"attempt"`
	MaxAttempts  int    `json:"maxAttempts"`
	DelayMS      int    `json:"delayMs,omitempty"`
	ErrorMessage string `json:"errorMessage,omitempty"`
}

func (AutoRetryStart) Type() string { return "auto_retry_start" }

type AutoRetryEnd struct {
	Success    bool   `json:"success"`
	Attempt    int    `json:"attempt,omitempty"`
	FinalError string `json:"finalError,omitempty"`
}

func (AutoRetryEnd) Type() string { return "auto_retry_end" }

type SummarizationRetryScheduled struct {
	Attempt      int    `json:"attempt"`
	MaxAttempts  int    `json:"maxAttempts"`
	DelayMS      int    `json:"delayMs,omitempty"`
	ErrorMessage string `json:"errorMessage,omitempty"`
}

func (SummarizationRetryScheduled) Type() string { return "summarization_retry_scheduled" }

type SummarizationRetryAttemptStart struct {
	Source string `json:"source"` // compaction | branchSummary
	Reason string `json:"reason,omitempty"`
}

func (SummarizationRetryAttemptStart) Type() string { return "summarization_retry_attempt_start" }

type SummarizationRetryFinished struct{}

func (SummarizationRetryFinished) Type() string { return "summarization_retry_finished" }

// --- RPC-only ---

// BashExecutionUpdate streams output chunks for a bash command; ID echoes the
// originating command id when one was supplied.
type BashExecutionUpdate struct {
	ID    *string `json:"id,omitempty"`
	Delta string  `json:"delta,omitempty"`
}

func (BashExecutionUpdate) Type() string { return "bash_execution_update" }

type ExtensionError struct {
	ExtensionPath string `json:"extensionPath,omitempty"`
	Event         string `json:"event,omitempty"`
	Error         string `json:"error,omitempty"`
}

func (ExtensionError) Type() string { return "extension_error" }

// UnknownEvent preserves a record the SDK does not decode. Never substituted
// for a decode failure of a known type; it is a pure passthrough.
type UnknownEvent struct {
	TypeName string
	Raw      json.RawMessage
}

func (e UnknownEvent) Type() string { return e.TypeName }

// isTerminalEvent reports events that signal completion. The bounded events
// channel drops the oldest non-terminal record first under backpressure.
func isTerminalEvent(ev Event) bool {
	switch ev.Type() {
	case "agent_settled", "compaction_end", "message_end", "agent_end", "turn_end":
		return true
	}
	return false
}

// decodeEvent maps one JSON record to its Event. Unknown types become
// UnknownEvent; structurally broken JSON returns an error.
func decodeEvent(raw []byte) (Event, error) {
	var probe struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil, &Error{Kind: KindProtocol, Message: "unparseable record", Err: err}
	}
	t := probe.Type
	if t == "" {
		return UnknownEvent{TypeName: "", Raw: raw}, nil
	}
	unmarshal := func(target Event) (Event, error) {
		if err := json.Unmarshal(raw, target); err != nil {
			return nil, &Error{Kind: KindProtocol, Message: "decoding " + t, Err: err}
		}
		return target, nil
	}
	switch t {
	case "session":
		return unmarshal(&SessionHeader{})
	case "agent_start":
		return unmarshal(&AgentStart{})
	case "agent_end":
		return unmarshal(&AgentEnd{})
	case "agent_settled":
		return unmarshal(&AgentSettled{})
	case "turn_start":
		return unmarshal(&TurnStart{})
	case "turn_end":
		return unmarshal(&TurnEnd{})
	case "message_start":
		return unmarshal(&MessageStart{})
	case "message_update":
		return unmarshal(&MessageUpdate{})
	case "message_end":
		return unmarshal(&MessageEnd{})
	case "tool_execution_start":
		return unmarshal(&ToolExecutionStart{})
	case "tool_execution_update":
		return unmarshal(&ToolExecutionUpdate{})
	case "tool_execution_end":
		return unmarshal(&ToolExecutionEnd{})
	case "queue_update":
		return unmarshal(&QueueUpdate{})
	case "entry_appended":
		return unmarshal(&EntryAppended{})
	case "session_info_changed":
		return unmarshal(&SessionInfoChanged{})
	case "thinking_level_changed":
		return unmarshal(&ThinkingLevelChanged{})
	case "compaction_start":
		return unmarshal(&CompactionStart{})
	case "compaction_end":
		return unmarshal(&CompactionEnd{})
	case "auto_retry_start":
		return unmarshal(&AutoRetryStart{})
	case "auto_retry_end":
		return unmarshal(&AutoRetryEnd{})
	case "summarization_retry_scheduled":
		return unmarshal(&SummarizationRetryScheduled{})
	case "summarization_retry_attempt_start":
		return unmarshal(&SummarizationRetryAttemptStart{})
	case "summarization_retry_finished":
		return unmarshal(&SummarizationRetryFinished{})
	case "bash_execution_update":
		return unmarshal(&BashExecutionUpdate{})
	case "extension_error":
		return unmarshal(&ExtensionError{})
	default:
		return UnknownEvent{TypeName: t, Raw: append(json.RawMessage(nil), raw...)}, nil
	}
}

// Usage is cumulative provider-reported usage for an assistant response.
type Usage struct {
	Input       int        `json:"input,omitempty"`
	Output      int        `json:"output,omitempty"`
	CacheRead   int        `json:"cacheRead,omitempty"`
	CacheWrite  int        `json:"cacheWrite,omitempty"`
	TotalTokens int        `json:"totalTokens,omitempty"`
	Cost        *UsageCost `json:"cost,omitempty"`
}

// UsageCost is a provider-reported cost breakdown in US dollars.
type UsageCost struct {
	Input      float64 `json:"input,omitempty"`
	Output     float64 `json:"output,omitempty"`
	CacheRead  float64 `json:"cacheRead,omitempty"`
	CacheWrite float64 `json:"cacheWrite,omitempty"`
	Total      float64 `json:"total,omitempty"`
}

// Message is a transcript message. Content is the pi content shape: either a
// plain string or an array of typed blocks.
type Message struct {
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content,omitempty"`
	StopReason string          `json:"stopReason,omitempty"`
	Usage      *Usage          `json:"usage,omitempty"`
}

// TextOf joins the text blocks of a message's content. A string content is
// returned as-is; thinking and other non-text blocks are skipped.
func TextOf(m *Message) string {
	if m == nil {
		return ""
	}
	var direct string
	if err := json.Unmarshal(m.Content, &direct); err == nil {
		return direct
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(m.Content, &blocks); err != nil {
		return ""
	}
	var sb strings.Builder
	for _, b := range blocks {
		if b.Type == "text" {
			sb.WriteString(b.Text)
		}
	}
	return sb.String()
}
