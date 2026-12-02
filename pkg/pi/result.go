package pi

// Result is the authoritative outcome of a one-shot run or a
// Session.PromptAndWait.
type Result struct {
	// Text is the final assistant text from the authoritative message_end
	// (never replayed deltas).
	Text string
	// StopReason is pi's terminal stop reason — live pi 1.7.0 reports
	// "stop" on success; error, aborted, and length are failures (see
	// Result errors) — when known.
	StopReason string
	// Usage is cumulative usage for the final assistant response when the
	// provider reported it.
	Usage *Usage
	// SessionID identifies the pi session backing the run (available for
	// persisted sessions; empty for byte-identical ephemeral runs).
	SessionID string
	// Aborted reports that agent_settled observed an abort.
	Aborted bool
	// Disposition reports how pi accepted the prompt (started, queued,
	// handled). Set by Session.PromptAndWait; one-shot runs are always
	// started.
	Disposition Disposition
}

// Disposition mirrors pi's prompt-response outcome.
type Disposition string

const (
	// DispositionStarted: pi accepted the prompt and a run began.
	DispositionStarted Disposition = "started"
	// DispositionQueued: pi queued the prompt (steering or follow-up).
	DispositionQueued Disposition = "queued"
	// DispositionHandled: an extension consumed the prompt; no run starts
	// for it. Do not wait for agent_settled.
	DispositionHandled Disposition = "handled"
)
