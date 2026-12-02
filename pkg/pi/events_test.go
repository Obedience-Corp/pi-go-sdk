package pi

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestDecodeEventKnownTypes(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{`{"type":"agent_start"}`, "*pi.AgentStart"},
		{`{"type":"agent_settled","aborted":true}`, "*pi.AgentSettled"},
		{`{"type":"turn_end","toolResults":[]}`, "*pi.TurnEnd"},
		{`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"hi"}}`, "*pi.MessageUpdate"},
		{`{"type":"message_end","message":{"role":"assistant","content":"ok"}}`, "*pi.MessageEnd"},
		{`{"type":"tool_execution_end","toolCallId":"c1","toolName":"bash","durationMs":null}`, "*pi.ToolExecutionEnd"},
		{`{"type":"queue_update","steering":["a"],"followUp":["b"]}`, "*pi.QueueUpdate"},
		{`{"type":"session_info_changed","name":null}`, "*pi.SessionInfoChanged"},
		{`{"type":"thinking_level_changed","level":"high"}`, "*pi.ThinkingLevelChanged"},
		{`{"type":"compaction_start","reason":"threshold"}`, "*pi.CompactionStart"},
		{`{"type":"auto_retry_start","attempt":1,"maxAttempts":3}`, "*pi.AutoRetryStart"},
		{`{"type":"auto_retry_end","success":false,"finalError":"dead"}`, "*pi.AutoRetryEnd"},
		{`{"type":"bash_execution_update","id":"req-9","delta":"hi"}`, "*pi.BashExecutionUpdate"},
		{`{"type":"extension_error","error":"boom"}`, "*pi.ExtensionError"},
		{`{"type":"session","version":3,"id":"abc","cwd":"/w"}`, "*pi.SessionHeader"},
	}
	for _, tc := range cases {
		ev, err := decodeEvent([]byte(tc.raw))
		if err != nil {
			t.Errorf("decode(%s): %v", tc.raw, err)
			continue
		}
		got := fmt.Sprintf("%T", ev)
		if got != tc.want {
			t.Errorf("decode(%s) = %s, want %s", tc.raw, got, tc.want)
		}
		if ev.Type() == "" {
			t.Errorf("decoded %T has empty Type()", ev)
		}
	}
}

func TestDecodeEventDurationNull(t *testing.T) {
	ev, err := decodeEvent([]byte(`{"type":"tool_execution_end","toolCallId":"c","toolName":"bash","durationMs":null}`))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	end, ok := ev.(*ToolExecutionEnd)
	if !ok {
		t.Fatalf("got %T", ev)
	}
	if end.DurationMS != nil {
		t.Fatalf("durationMs null must decode to nil, got %v", *end.DurationMS)
	}
}

func TestDecodeEventUnknownPassthrough(t *testing.T) {
	raw := []byte(`{"type":"brand_new_event","payload":{"keep":true}}`)
	ev, err := decodeEvent(raw)
	if err != nil {
		t.Fatalf("unknown events must not error: %v", err)
	}
	u, ok := ev.(UnknownEvent)
	if !ok {
		t.Fatalf("got %T, want UnknownEvent", ev)
	}
	if u.TypeName != "brand_new_event" {
		t.Fatalf("TypeName = %q", u.TypeName)
	}
	if !json.Valid(u.Raw) || !strings.Contains(string(u.Raw), "brand_new_event") {
		t.Fatalf("Raw not preserved: %s", u.Raw)
	}
}

func TestDecodeEventMalformed(t *testing.T) {
	if _, err := decodeEvent([]byte("{oops")); err == nil {
		t.Fatal("malformed JSON must error")
	} else if !IsKind(err, KindProtocol) {
		t.Fatalf("want KindProtocol, got: %v", err)
	}
}

func TestDecodeEventTypeless(t *testing.T) {
	ev, err := decodeEvent([]byte(`{"payload":1}`))
	if err != nil {
		t.Fatalf("typeless records are unknowns, not errors: %v", err)
	}
	u, ok := ev.(UnknownEvent)
	if !ok || u.TypeName != "" {
		t.Fatalf("got %#v", ev)
	}
}

func TestTextOf(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{"string content", `"just text"`, "just text"},
		{"blocks", `[{"type":"text","text":"a"},{"type":"thinking","text":"secret"},{"type":"text","text":"b"}]`, "ab"},
		{"empty array", `[]`, ""},
		{"invalid", `{not json`, ""},
	}
	for _, tc := range cases {
		m := &Message{Role: "assistant", Content: json.RawMessage(tc.content)}
		if got := TextOf(m); got != tc.want {
			t.Errorf("%s: TextOf = %q, want %q", tc.name, got, tc.want)
		}
	}
	if got := TextOf(nil); got != "" {
		t.Errorf("nil message = %q", got)
	}
}

func TestTerminalEventClassification(t *testing.T) {
	terminal := []Event{AgentSettled{}, MessageEnd{}, AgentEnd{}, CompactionEnd{}, TurnEnd{}}
	for _, ev := range terminal {
		if !isTerminalEvent(ev) {
			t.Errorf("%v must be terminal", ev.Type())
		}
	}
	non := []Event{AgentStart{}, TurnStart{}, MessageStart{}, ThinkingLevelChanged{}}
	for _, ev := range non {
		if isTerminalEvent(ev) {
			t.Errorf("%v must not be terminal", ev.Type())
		}
	}
}
