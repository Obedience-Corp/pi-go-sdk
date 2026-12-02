package pi

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// sessionCloseGrace is how long Close waits for pi to exit after stdin EOF
// before sending SIGTERM; Kill follows a shorter grace.
const (
	sessionCloseGrace = 5 * time.Second
	killGrace         = 2 * time.Second
	defaultChanSize   = 256
	maxDiagnostics    = 32
)

// Session is a live child process speaking pi's RPC protocol over stdio.
//
// One prompt runs at a time per session (pi serializes runs). A prompt sent
// while streaming requires PromptOptions.StreamingBehavior; the SDK never
// guesses steer vs follow-up. Events are delivered on Events(); reading that
// channel is the caller's job.
type Session struct {
	client  *Client
	opts    *RunOptions
	binPath string
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	stdout  io.Reader

	writeMu sync.Mutex

	events  chan Event
	dropped atomic.Int64

	listenersMu sync.Mutex
	listeners   map[uint64]func(Event)
	nextListen  atomic.Uint64

	pendingMu sync.Mutex
	pending   map[string]chan rpcResult
	idSeq     atomic.Uint64

	exitOnce  sync.Once
	exitErr   error
	userClose atomic.Bool
	doneCh    chan struct{}

	closeOnce sync.Once

	autoCancelledDialogs atomic.Int64

	diagMu      sync.Mutex
	diagnostics []string
}

type rpcEnvelope struct {
	ID      string          `json:"id,omitempty"`
	Type    string          `json:"type"`
	Command string          `json:"command,omitempty"`
	Success bool            `json:"success"`
	Error   string          `json:"error,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
}

type rpcResult struct {
	resp rpcEnvelope
	err  error
}

// Start launches pi in RPC mode and returns a live Session. The child runs
// until Close or failure; ctx guards startup, not the session lifetime.
func (c *Client) Start(ctx context.Context, opts *RunOptions) (*Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, contextError(ctx.Err())
	}
	bin, err := c.resolveBinary()
	if err != nil {
		return nil, err
	}
	o := c.effectiveOptions(opts)
	if err := o.validate(); err != nil {
		return nil, err
	}

	s := &Session{
		client:    c,
		opts:      o,
		binPath:   bin,
		events:    make(chan Event, defaultChanSize),
		listeners: map[uint64]func(Event){},
		pending:   map[string]chan rpcResult{},
		doneCh:    make(chan struct{}),
	}

	argv := append([]string{"--mode", "rpc"}, o.BuildArgs()...)
	cmd := exec.Command(bin, argv...)
	cmd.Dir = c.runDir(o)
	cmd.Env = c.BuildEnv(o, nil)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, &Error{Kind: KindSpawn, Message: "stdin pipe", Err: err}
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, &Error{Kind: KindSpawn, Message: "stdout pipe", Err: err}
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, &Error{Kind: KindSpawn, Message: "stderr pipe", Err: err}
	}
	if err := cmd.Start(); err != nil {
		return nil, &Error{Kind: KindSpawn, Message: "starting pi in rpc mode", Err: err}
	}
	s.cmd = cmd
	s.stdin = stdin
	s.stdout = stdout
	go s.readLoop(stdout, stderr)
	return s, nil
}

// Done is closed when the child has been reaped and the session can no
// longer be used.
func (s *Session) Done() <-chan struct{} { return s.doneCh }

// Err reports why the session ended. It is nil after a clean user Close and
// after a clean unexpected exit only when the process really exited zero
// without Close — which counts as unexpected and reports KindProcess.
func (s *Session) Err() error {
	select {
	case <-s.doneCh:
		return s.exitErr
	default:
		return nil
	}
}

func (s *Session) resultErr() error {
	select {
	case <-s.doneCh:
		if s.exitErr != nil {
			return s.exitErr
		}
	default:
		return &Error{Kind: KindClosed, Message: "session is not running"}
	}
	return &Error{Kind: KindClosed, Message: "session closed"}
}

// Events returns the bound event stream. At most DroppedEvents records (the
// oldest non-terminal first) are discarded when the reader falls behind;
// terminal lifecycle events are prioritized but not immune to an abandoned
// reader.
func (s *Session) Events() <-chan Event { return s.events }

// DroppedEvents counts event records the bounded channel discarded.
func (s *Session) DroppedEvents() int64 { return s.dropped.Load() }

// DialogsAutoCancelled counts dialog requests the default policy cancelled
// (i.e. it answered a prompt that would otherwise have stalled pi).
func (s *Session) DialogsAutoCancelled() int64 { return s.autoCancelledDialogs.Load() }

// ProtocolDiagnostics reports malformed or uncorrelated records observed on
// the child's stdout, capped at a small bound.
func (s *Session) ProtocolDiagnostics() []string {
	s.diagMu.Lock()
	defer s.diagMu.Unlock()
	return append([]string(nil), s.diagnostics...)
}

func (s *Session) addDiagnostic(msg string) {
	s.diagMu.Lock()
	if len(s.diagnostics) < maxDiagnostics {
		s.diagnostics = append(s.diagnostics, msg)
	}
	s.diagMu.Unlock()
	s.client.logDiagnostic("pi-go-sdk protocol diagnostic", "detail", msg)
}

// --- process loop ---

func (s *Session) readLoop(stdout io.Reader, stderr io.Reader) {
	var stderrMu sync.Mutex
	var stderrBuf strings.Builder
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := stderr.Read(buf)
			if n > 0 {
				stderrMu.Lock()
				if stderrBuf.Len() < 8192 {
					stderrBuf.Write(buf[:n])
				}
				stderrMu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()

	reader := bufio.NewReader(stdout)
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			trimmed := []byte(strings.TrimRight(string(line), "\r\n"))
			if len(trimmed) > 0 {
				s.handleRecord(trimmed)
			}
		}
		if err != nil {
			break
		}
	}

	waitErr := s.cmd.Wait()

	stderrMu.Lock()
	tail := stderrBuf.String()
	stderrMu.Unlock()

	if waitErr != nil {
		s.finalize(&Error{Kind: KindProcess, Message: exitMessage(waitErr, tail), Err: waitErr})
		return
	}
	if s.userClose.Load() {
		s.finalize(nil)
		return
	}
	msg := "pi exited unexpectedly"
	if t := tailStr(tail, 512); t != "" {
		msg += ": " + t
	}
	s.finalize(&Error{Kind: KindProcess, Message: msg})
}

func (s *Session) finalize(exitErr error) {
	s.exitOnce.Do(func() {
		s.exitErr = exitErr
		s.pendingMu.Lock()
		for id, ch := range s.pending {
			select {
			case ch <- rpcResult{err: exitErr}:
			default:
			}
			delete(s.pending, id)
		}
		s.pendingMu.Unlock()
		close(s.events)
		close(s.doneCh)
	})
}

func (s *Session) handleRecord(line []byte) {
	if !json.Valid(line) {
		s.addDiagnostic("malformed record: " + tailStr(string(line), 120))
		return
	}
	var probe struct {
		Type string `json:"type"`
		ID   string `json:"id,omitempty"`
	}
	if err := json.Unmarshal(line, &probe); err != nil {
		s.addDiagnostic("unparseable record: " + err.Error())
		return
	}
	switch probe.Type {
	case "response":
		var env rpcEnvelope
		if err := json.Unmarshal(line, &env); err != nil {
			s.addDiagnostic("bad response envelope: " + err.Error())
			return
		}
		s.pendingMu.Lock()
		ch := s.pending[env.ID]
		if env.ID == "" || ch == nil {
			s.pendingMu.Unlock()
			s.addDiagnostic("response without matching request id, command=" + env.Command)
			return
		}
		delete(s.pending, env.ID)
		s.pendingMu.Unlock()
		ch <- rpcResult{resp: env}
	case "extension_ui_request":
		s.handleExtensionUI(line)
	default:
		ev, err := decodeEvent(line)
		if err != nil {
			s.addDiagnostic(err.Error())
			return
		}
		s.publish(ev)
	}
}

func (s *Session) publish(ev Event) {
	// Listeners first so internal state transitions never race the bounded
	// channel; handlers must be fast and must not call session methods.
	s.listenersMu.Lock()
	fns := make([]func(Event), 0, len(s.listeners))
	for _, fn := range s.listeners {
		fns = append(fns, fn)
	}
	s.listenersMu.Unlock()
	for _, fn := range fns {
		fn(ev)
	}

	terminal := isTerminalEvent(ev)
	select {
	case s.events <- ev:
		return
	default:
	}
	// Free a slot: oldest non-terminal first, terminal only if unavoidable.
	select {
	case oldest := <-s.events:
		s.dropped.Add(1)
		if isTerminalEvent(oldest) {
			// Put it back if possible; best effort.
			select {
			case s.events <- oldest:
			default:
			}
		}
	default:
	}
	if terminal {
		// Sporadic retries so completions still land on a slow reader.
		for i := 0; i < 8; i++ {
			select {
			case s.events <- ev:
				return
			case <-time.After(time.Millisecond):
			}
		}
	}
	s.dropped.Add(1)
	s.client.logDiagnostic("pi-go-sdk event dropped under backpressure", "type", ev.Type())
}

func (s *Session) addListener(fn func(Event)) uint64 {
	id := s.nextListen.Add(1)
	s.listenersMu.Lock()
	s.listeners[id] = fn
	s.listenersMu.Unlock()
	return id
}

func (s *Session) removeListener(id uint64) {
	s.listenersMu.Lock()
	delete(s.listeners, id)
	s.listenersMu.Unlock()
}

// waitFor subscribes a one-shot waiter and blocks until match, session exit,
// or ctx completion.
func (s *Session) waitFor(ctx context.Context, match func(Event) bool) (Event, error) {
	ch := make(chan Event, 1)
	id := s.addListener(func(ev Event) {
		if match(ev) {
			select {
			case ch <- ev:
			default:
			}
		}
	})
	defer s.removeListener(id)

	select {
	case ev := <-ch:
		return ev, nil
	case <-s.doneCh:
		return nil, s.resultErr()
	case <-ctx.Done():
		return nil, contextError(ctx.Err())
	}
}

// --- writing commands ---

func (s *Session) writeRecord(record map[string]any) error {
	line, err := json.Marshal(record)
	if err != nil {
		return &Error{Kind: KindProtocol, Message: "encoding command " + fmt.Sprint(record["type"]), Err: err}
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if _, err := s.stdin.Write(append(line, '\n')); err != nil {
		select {
		case <-s.doneCh:
			return s.resultErr()
		default:
		}
		return &Error{Kind: KindProcess, Message: "writing to pi stdin", Err: err}
	}
	return nil
}

func (s *Session) dropPending(id string) {
	s.pendingMu.Lock()
	delete(s.pending, id)
	s.pendingMu.Unlock()
}

// send executes one RPC command and decodes data into out when non-nil.
func (s *Session) send(ctx context.Context, command string, payload map[string]any, out any) error {
	select {
	case <-s.doneCh:
		return s.resultErr()
	default:
	}

	id := fmt.Sprintf("req-%d", s.idSeq.Add(1))
	ch := make(chan rpcResult, 1)
	s.pendingMu.Lock()
	s.pending[id] = ch
	s.pendingMu.Unlock()

	record := make(map[string]any, len(payload)+2)
	for k, v := range payload {
		record[k] = v
	}
	record["id"] = id
	record["type"] = command
	if err := s.writeRecord(record); err != nil {
		s.dropPending(id)
		return err
	}

	select {
	case res := <-ch:
		if res.err != nil {
			return res.err
		}
		if !res.resp.Success {
			return commandError(command, res.resp.Error)
		}
		if out != nil && len(res.resp.Data) > 0 {
			if err := json.Unmarshal(res.resp.Data, out); err != nil {
				return &Error{Kind: KindProtocol, Command: command, Message: "decoding response data", Err: err}
			}
		}
		return nil
	case <-ctx.Done():
		s.dropPending(id)
		return contextError(ctx.Err())
	case <-s.doneCh:
		s.dropPending(id)
		return s.resultErr()
	}
}

// Do runs an RPC command with a caller-supplied payload, decoding data into
// out. It is the escape hatch for commands without typed wrappers (for
// example export_html): payload may be nil, a map, or a JSON-marshalable
// struct.
func (s *Session) Do(ctx context.Context, command string, payload any, out any) error {
	if command == "" {
		return validateRequest(fmt.Errorf("Do requires a command name"))
	}
	var m map[string]any
	switch p := payload.(type) {
	case nil:
	case map[string]any:
		m = p
	default:
		raw, err := json.Marshal(p)
		if err != nil {
			return validateRequest(err)
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			return validateRequest(err)
		}
	}
	return s.send(ctx, command, m, out)
}

// --- extension UI dispatch ---

func (s *Session) handleExtensionUI(line []byte) {
	var req ExtensionUIRequest
	if err := json.Unmarshal(line, &req); err != nil {
		s.addDiagnostic("bad extension_ui_request: " + err.Error())
		return
	}
	req.Value = append(json.RawMessage(nil), line...)
	handler := s.opts.ExtensionUI

	if isDialogMethod(req.Method) {
		if handler == nil {
			// Default policy: cancel immediately. A dialog with no answer
			// stalls pi, so this is what keeps headless runs alive.
			s.autoCancelledDialogs.Add(1)
			if err := s.writeRecord(cancelResponse().wire(req.ID)); err != nil {
				s.addDiagnostic("failed to cancel dialog: " + err.Error())
			}
			return
		}
		// Handler calls run off the reader goroutine so a slow handler
		// cannot stall response routing.
		go func() {
			resp, ok := handler.HandleExtensionUI(context.Background(), req)
			if !ok {
				resp = cancelResponse()
			}
			if err := s.writeRecord(resp.wire(req.ID)); err != nil {
				s.addDiagnostic("failed to answer dialog: " + err.Error())
			}
		}()
		return
	}
	if handler != nil {
		go func() { _, _ = handler.HandleExtensionUI(context.Background(), req) }()
	}
}

// --- lifecycle ---

// Close shuts the child down: stdin EOF first (pi disposes and exits), then
// SIGTERM, then SIGKILL, each bounded. Close is idempotent and safe from any
// goroutine; it returns only after the process has been reaped.
func (s *Session) Close() error {
	s.closeOnce.Do(func() {
		s.userClose.Store(true)
		if s.stdin != nil {
			_ = s.stdin.Close()
		}
		select {
		case <-s.doneCh:
			return
		case <-time.After(sessionCloseGrace):
		}
		_ = s.cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-s.doneCh:
		case <-time.After(killGrace):
			_ = s.cmd.Process.Kill()
		}
	})
	<-s.doneCh
	return nil
}

// --- core commands ---

// Prompt submits a prompt. It returns when pi accepts (started), queues
// (queued), or an extension consumes (handled) it — not when the run
// finishes. Use PromptAndWait for completion, Steer/FollowUp while running.
func (s *Session) Prompt(ctx context.Context, prompt string, opts *PromptOptions) (Disposition, error) {
	payload, err := promptPayload(prompt, opts)
	if err != nil {
		return "", err
	}
	var data struct {
		Disposition string `json:"disposition"`
	}
	if err := s.send(ctx, "prompt", payload, &data); err != nil {
		return "", err
	}
	d := Disposition(data.Disposition)
	if d == "" {
		d = DispositionStarted
	}
	return d, nil
}

// PromptAndWait prompts and blocks until agent_settled, session exit, or ctx
// completion. The event subscription is installed before the prompt is sent,
// so a fast completion cannot be missed. Returns when Disposition is handled
// (no run starts for that prompt). Result text comes from the authoritative
// message_end, not replayed deltas.
func (s *Session) PromptAndWait(ctx context.Context, prompt string, opts *PromptOptions) (*Result, error) {
	var mu sync.Mutex
	var deltas strings.Builder
	var lastEnd *Message
	var lastUsage *Usage
	settled := make(chan bool, 1)

	id := s.addListener(func(ev Event) {
		switch e := ev.(type) {
		case *MessageUpdate:
			mu.Lock()
			if amd := e.AssistantMessageEvent; amd != nil && amd.Type == "text_delta" {
				deltas.WriteString(amd.Delta)
			}
			if e.Usage != nil {
				lastUsage = e.Usage
			}
			mu.Unlock()
		case *MessageEnd:
			mu.Lock()
			if e.Message != nil && e.Message.Role == "assistant" {
				lastEnd = e.Message
			}
			mu.Unlock()
		case *AgentSettled:
			select {
			case settled <- e.Aborted:
			default:
			}
		}
	})
	defer s.removeListener(id)

	disp, err := s.Prompt(ctx, prompt, opts)
	res := &Result{Disposition: disp}
	if err != nil {
		return nil, err
	}
	if disp == DispositionHandled {
		return res, nil
	}

	select {
	case aborted := <-settled:
		mu.Lock()
		res.Aborted = aborted
		if lastEnd != nil {
			res.Text = TextOf(lastEnd)
			res.StopReason = lastEnd.StopReason
			if lastEnd.Usage != nil {
				res.Usage = lastEnd.Usage
			} else {
				res.Usage = lastUsage
			}
		} else {
			res.Text = deltas.String()
			res.Usage = lastUsage
		}
		mu.Unlock()
	case <-s.doneCh:
		return res, s.resultErr()
	case <-ctx.Done():
		return res, contextError(ctx.Err())
	}

	// Best-effort session identity; catalog errors do not fail a settled run.
	var st State
	if err := s.send(ctx, "get_state", nil, &st); err == nil {
		res.SessionID = st.SessionID
	} else if ctx.Err() != nil {
		return res, contextError(ctx.Err())
	}
	return res, nil
}

// Steer queues a message for delivery after the current assistant tool batch.
func (s *Session) Steer(ctx context.Context, prompt string) error {
	payload, err := promptPayload(prompt, nil)
	if err != nil {
		return err
	}
	return s.send(ctx, "steer", payload, nil)
}

// FollowUp queues a message for delivery when the agent goes idle.
func (s *Session) FollowUp(ctx context.Context, prompt string) error {
	payload, err := promptPayload(prompt, nil)
	if err != nil {
		return err
	}
	return s.send(ctx, "follow_up", payload, nil)
}

// WaitIdle blocks until agent_settled: pi will not continue automatically.
func (s *Session) WaitIdle(ctx context.Context) error {
	_, err := s.waitFor(ctx, func(ev Event) bool { _, ok := ev.(*AgentSettled); return ok })
	return err
}

// Abort stops the active operation. Its response follows pi's rule: answered
// only once the session is idle again.
func (s *Session) Abort(ctx context.Context) error {
	return s.send(ctx, "abort", nil, nil)
}

// State snapshots model selection, run flags, and session identity.
func (s *Session) State(ctx context.Context) (State, error) {
	var st State
	if err := s.send(ctx, "get_state", nil, &st); err != nil {
		return State{}, err
	}
	return st, nil
}

// Messages returns the current conversation messages.
func (s *Session) Messages(ctx context.Context) ([]Message, error) {
	var data struct {
		Messages []Message `json:"messages"`
	}
	if err := s.send(ctx, "get_messages", nil, &data); err != nil {
		return nil, err
	}
	return data.Messages, nil
}

// LastAssistantText returns the text of the last assistant message ("" when
// there is none).
func (s *Session) LastAssistantText(ctx context.Context) (string, error) {
	var data struct {
		Text *string `json:"text"`
	}
	if err := s.send(ctx, "get_last_assistant_text", nil, &data); err != nil {
		return "", err
	}
	if data.Text == nil {
		return "", nil
	}
	return *data.Text, nil
}

// SetModel switches models by provider/model id. The first path segment is
// the provider ("anthropic/claude-sonnet-4-5"); hub-style ids that are not
// provider-prefixed must go through SetModelOn.
func (s *Session) SetModel(ctx context.Context, id string) error {
	provider, modelID := SplitModelID(id)
	if provider == "" || modelID == "" {
		return validateRequest(fmt.Errorf("SetModel requires a provider/model id, got %q; use SetModelOn for ambiguous ids", id))
	}
	return s.SetModelOn(ctx, provider, modelID)
}

// SetModelOn switches models when the id cannot be split reliably (model ids
// themselves contain slashes).
func (s *Session) SetModelOn(ctx context.Context, provider, modelID string) error {
	return s.send(ctx, "set_model", map[string]any{"provider": provider, "modelId": modelID}, nil)
}

// SplitModelID splits "provider/model" at the first slash; empty when there
// is no slash.
func SplitModelID(id string) (provider, model string) {
	if i := strings.IndexByte(id, '/'); i > 0 && i < len(id)-1 {
		return id[:i], id[i+1:]
	}
	return "", ""
}

// SetThinkingLevel sets the reasoning level (off…max), clamped by pi to the
// model. A thinking_level_changed event follows.
func (s *Session) SetThinkingLevel(ctx context.Context, level string) error {
	return s.send(ctx, "set_thinking_level", map[string]any{"level": level}, nil)
}

// ThinkingLevels lists the levels the current model exposes.
func (s *Session) ThinkingLevels(ctx context.Context) ([]string, error) {
	var data struct {
		Levels []string `json:"levels"`
	}
	if err := s.send(ctx, "get_available_thinking_levels", nil, &data); err != nil {
		return nil, err
	}
	return data.Levels, nil
}

// Compact compacts the conversation. Optional instructions guide the
// summary; results are observable through compaction_end events.
func (s *Session) Compact(ctx context.Context, instructions string) error {
	payload := map[string]any{}
	if instructions != "" {
		payload["customInstructions"] = instructions
	}
	return s.send(ctx, "compact", payload, nil)
}

// Bash runs a shell command inside the session; output streams as
// bash_execution_update events and the final response is returned.
func (s *Session) Bash(ctx context.Context, command string) (BashResult, error) {
	var res BashResult
	if err := s.send(ctx, "bash", map[string]any{"command": command}, &res); err != nil {
		return BashResult{}, err
	}
	return res, nil
}

// Stats returns token, cost, and context-window statistics for the session.
func (s *Session) Stats(ctx context.Context) (Stats, error) {
	var st Stats
	if err := s.send(ctx, "get_session_stats", nil, &st); err != nil {
		return Stats{}, err
	}
	return st, nil
}

// NewSession starts a fresh session. Returns an error when an extension
// cancels the switch.
func (s *Session) NewSession(ctx context.Context) error {
	var data struct {
		Cancelled bool `json:"cancelled"`
	}
	if err := s.send(ctx, "new_session", nil, &data); err != nil {
		return err
	}
	if data.Cancelled {
		return commandError("new_session", "cancelled by extension")
	}
	return nil
}

// --- session-tree commands ---

// SwitchSession loads a different session file by path.
func (s *Session) SwitchSession(ctx context.Context, sessionPath string) error {
	var data struct {
		Cancelled bool `json:"cancelled"`
	}
	if err := s.send(ctx, "switch_session", map[string]any{"sessionPath": sessionPath}, &data); err != nil {
		return err
	}
	if data.Cancelled {
		return commandError("switch_session", "cancelled by extension")
	}
	return nil
}

// ForkResult reports a fork's outcome.
type ForkResult struct {
	Text      string `json:"text,omitempty"`
	Cancelled bool   `json:"cancelled,omitempty"`
}

// Fork creates a new branch from a previous user message entry.
func (s *Session) Fork(ctx context.Context, entryID string) (ForkResult, error) {
	var res ForkResult
	if err := s.send(ctx, "fork", map[string]any{"entryId": entryID}, &res); err != nil {
		return ForkResult{}, err
	}
	return res, nil
}

// Clone duplicates the active branch into a new session.
func (s *Session) Clone(ctx context.Context) (ForkResult, error) {
	var res ForkResult
	if err := s.send(ctx, "clone", nil, &res); err != nil {
		return ForkResult{}, err
	}
	return res, nil
}

// ForkMessage is a fork candidate (a previous user message).
type ForkMessage struct {
	EntryID string `json:"entryId"`
	Text    string `json:"text"`
}

// ForkMessages lists user messages available to fork from.
func (s *Session) ForkMessages(ctx context.Context) ([]ForkMessage, error) {
	var data struct {
		Messages []ForkMessage `json:"messages"`
	}
	if err := s.send(ctx, "get_fork_messages", nil, &data); err != nil {
		return nil, err
	}
	return data.Messages, nil
}

// EntriesResult is one page of the append-only entry log.
type EntriesResult struct {
	Entries []json.RawMessage `json:"entries"`
	LeafID  *string           `json:"leafId,omitempty"`
}

// Entries returns session entries in append order. Pass since (the last
// entry id you have) as a durable cursor; it is empty for a full read.
func (s *Session) Entries(ctx context.Context, since string) (EntriesResult, error) {
	payload := map[string]any{}
	if since != "" {
		payload["since"] = since
	}
	var res EntriesResult
	if err := s.send(ctx, "get_entries", payload, &res); err != nil {
		return EntriesResult{}, err
	}
	return res, nil
}

// TreeNode is one node of the session tree.
type TreeNode struct {
	Entry          json.RawMessage `json:"entry"`
	Children       []TreeNode      `json:"children,omitempty"`
	Label          *string         `json:"label,omitempty"`
	LabelTimestamp *string         `json:"labelTimestamp,omitempty"`
}

// Tree is the get_tree payload: possibly several roots, plus the active leaf.
type Tree struct {
	Tree   []TreeNode `json:"tree"`
	LeafID *string    `json:"leafId,omitempty"`
}

// GetTree returns the session entry tree for branch navigation.
func (s *Session) GetTree(ctx context.Context) (Tree, error) {
	var t Tree
	if err := s.send(ctx, "get_tree", nil, &t); err != nil {
		return Tree{}, err
	}
	return t, nil
}

// SetSessionName sets the session display name (state.sessionName).
func (s *Session) SetSessionName(ctx context.Context, name string) error {
	return s.send(ctx, "set_session_name", map[string]any{"name": name}, nil)
}

// --- modes, compaction, retries ---

// SetSteeringMode sets delivery for queued steer messages: "all" or
// "one-at-a-time".
func (s *Session) SetSteeringMode(ctx context.Context, mode string) error {
	if err := validateRunMode(mode); err != nil {
		return err
	}
	return s.send(ctx, "set_steering_mode", map[string]any{"mode": mode}, nil)
}

// SetFollowUpMode sets delivery for queued follow-up messages.
func (s *Session) SetFollowUpMode(ctx context.Context, mode string) error {
	if err := validateRunMode(mode); err != nil {
		return err
	}
	return s.send(ctx, "set_follow_up_mode", map[string]any{"mode": mode}, nil)
}

func validateRunMode(mode string) error {
	switch mode {
	case "all", "one-at-a-time":
		return nil
	}
	return validateRequest(fmt.Errorf("invalid queue mode %q", mode))
}

// SetAutoCompaction toggles automatic compaction near the context limit.
func (s *Session) SetAutoCompaction(ctx context.Context, enabled bool) error {
	return s.send(ctx, "set_auto_compaction", map[string]any{"enabled": enabled}, nil)
}

// SetAutoRetry toggles automatic retry on transient provider errors.
func (s *Session) SetAutoRetry(ctx context.Context, enabled bool) error {
	return s.send(ctx, "set_auto_retry", map[string]any{"enabled": enabled}, nil)
}

// AbortRetry cancels a pending or in-progress auto-retry.
func (s *Session) AbortRetry(ctx context.Context) error {
	return s.send(ctx, "abort_retry", nil, nil)
}

// ClearedQueueResult is what clear_queue removed.
type ClearedQueueResult struct {
	Steering []string `json:"steering"`
	FollowUp []string `json:"followUp"`
}

// ClearQueue removes queued steering and follow-up messages (returning their
// text so a TUI can restore it to an editor).
func (s *Session) ClearQueue(ctx context.Context) (ClearedQueueResult, error) {
	var res ClearedQueueResult
	if err := s.send(ctx, "clear_queue", nil, &res); err != nil {
		return ClearedQueueResult{}, err
	}
	return res, nil
}

// AbortBash aborts a running bash command.
func (s *Session) AbortBash(ctx context.Context) error {
	return s.send(ctx, "abort_bash", nil, nil)
}

// ExportHTML exports the session file to HTML and returns the path.
func (s *Session) ExportHTML(ctx context.Context, outputPath string) (string, error) {
	payload := map[string]any{}
	if outputPath != "" {
		payload["outputPath"] = outputPath
	}
	var data struct {
		Path string `json:"path"`
	}
	if err := s.send(ctx, "export_html", payload, &data); err != nil {
		return "", err
	}
	return data.Path, nil
}

// --- probes (also used by Client) ---

func (s *Session) availableModels(ctx context.Context) ([]ModelInfo, error) {
	var data struct {
		Models []ModelInfo `json:"models"`
	}
	if err := s.send(ctx, "get_available_models", nil, &data); err != nil {
		return nil, err
	}
	return data.Models, nil
}

func (s *Session) commands(ctx context.Context) ([]CommandInfo, error) {
	var data struct {
		Commands []CommandInfo `json:"commands"`
	}
	if err := s.send(ctx, "get_commands", nil, &data); err != nil {
		return nil, err
	}
	return data.Commands, nil
}
