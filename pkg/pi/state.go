package pi

// State is the get_state snapshot: model selection, run flags, queue modes,
// and session identity.
type State struct {
	Model                 *ModelInfo `json:"model,omitempty"`
	ThinkingLevel         string     `json:"thinkingLevel,omitempty"`
	IsStreaming           bool       `json:"isStreaming"`
	IsCompacting          bool       `json:"isCompacting"`
	SteeringMode          string     `json:"steeringMode,omitempty"`
	FollowUpMode          string     `json:"followUpMode,omitempty"`
	SessionFile           *string    `json:"sessionFile,omitempty"`
	SessionID             string     `json:"sessionId,omitempty"`
	SessionName           *string    `json:"sessionName,omitempty"`
	AutoCompactionEnabled *bool      `json:"autoCompactionEnabled,omitempty"`
	MessageCount          int        `json:"messageCount"`
	PendingMessageCount   int        `json:"pendingMessageCount"`
}

// Stats is the get_session_stats snapshot: per-session token and cost totals
// plus the current context-window usage.
type Stats struct {
	SessionFile       string        `json:"sessionFile,omitempty"`
	SessionID         string        `json:"sessionId,omitempty"`
	UserMessages      int           `json:"userMessages"`
	AssistantMessages int           `json:"assistantMessages"`
	ToolCalls         int           `json:"toolCalls"`
	ToolResults       int           `json:"toolResults"`
	TotalMessages     int           `json:"totalMessages"`
	Tokens            StatsTokens   `json:"tokens"`
	Cost              float64       `json:"cost"`
	ContextUsage      *ContextUsage `json:"contextUsage,omitempty"`
}

// StatsTokens is pi's stats token card. Unlike message Usage (which reports
// totalTokens), stats reports the sum under "total".
type StatsTokens struct {
	Input      int `json:"input,omitempty"`
	Output     int `json:"output,omitempty"`
	CacheRead  int `json:"cacheRead,omitempty"`
	CacheWrite int `json:"cacheWrite,omitempty"`
	Total      int `json:"total,omitempty"`
}

// ContextUsage is the target-shape estimator that pi uses for compaction
// decisions and its footer.
type ContextUsage struct {
	Tokens        *int `json:"tokens,omitempty"`
	ContextWindow int  `json:"contextWindow,omitempty"`
	Percent       *int `json:"percent,omitempty"`
}

// BashResult mirrors the pi bash-command response. Output may be truncated
// while the full stream was delivered as bash_execution_update events.
type BashResult struct {
	Output          string `json:"output"`
	ExitCode        int    `json:"exitCode"`
	Cancelled       bool   `json:"cancelled"`
	Truncated       bool   `json:"truncated"`
	FullOutputPath  string `json:"fullOutputPath,omitempty"`
	FullOutputError string `json:"fullOutputError,omitempty"`
}

// CommandInfo describes one entry of the discoverable command surface
// (extension commands, prompt templates, skills) — pi's capability probe.
type CommandInfo struct {
	Name        string        `json:"name"`
	Description string        `json:"description,omitempty"`
	Source      string        `json:"source,omitempty"` // extension | prompt | skill
	SourceInfo  *ResourceInfo `json:"sourceInfo,omitempty"`
}

// ResourceInfo locates the resource that registered a command.
type ResourceInfo struct {
	Path    string `json:"path,omitempty"`
	Source  string `json:"source,omitempty"`
	Scope   string `json:"scope,omitempty"`
	Origin  string `json:"origin,omitempty"`
	BaseDir string `json:"baseDir,omitempty"`
}
