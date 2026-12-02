package pi

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os/exec"
	"strings"
)

// RunPrompt invites a one-shot run through Json mode and returns the
// authoritative result. It is RunPromptCtx with context.Background().
func (c *Client) RunPrompt(ctx context.Context, prompt string, opts *RunOptions) (*Result, error) {
	return c.RunPromptCtx(ctx, prompt, opts)
}

// RunPromptCtx runs one prompt to completion through a single Json-mode
// process and returns the final assistant text, stop reason, usage, and
// session id. The returned Result is populated whenever a run reached
// message_end, even when the process later exits non-zero.
func (c *Client) RunPromptCtx(ctx context.Context, prompt string, opts *RunOptions) (*Result, error) {
	events, errs := c.StreamPrompt(ctx, prompt, opts)
	res := &Result{Disposition: DispositionStarted}
	var assembled strings.Builder
	for ev := range events {
		switch e := ev.(type) {
		case *SessionHeader:
			res.SessionID = e.ID
		case *MessageUpdate:
			if e.AssistantMessageEvent != nil && e.AssistantMessageEvent.Type == "text_delta" {
				assembled.WriteString(e.AssistantMessageEvent.Delta)
			}
			if e.Usage != nil {
				res.Usage = e.Usage
			}
		case *MessageEnd:
			if e.Message != nil && e.Message.Role == "assistant" {
				res.Text = TextOf(e.Message)
				res.StopReason = e.Message.StopReason
				if e.Message.Usage != nil {
					res.Usage = e.Message.Usage
				}
			}
		}
	}
	if res.Text == "" {
		res.Text = assembled.String()
	}
	var runErr error
	for err := range errs {
		if err != nil {
			runErr = err
			break
		}
	}
	if runErr == nil {
		runErr = stopReasonError(res.StopReason)
	}
	return res, runErr
}

// stopReasonError maps a terminal stop reason onto an error, or nil when the
// run succeeded. "length" reports partial output with an error, matching the
// pi CLI's exit-code behavior.
func stopReasonError(reason string) error {
	switch reason {
	case "error":
		return &Error{Kind: KindProcess, Message: "assistant response ended with an error stop reason"}
	case "aborted":
		return &Error{Kind: KindProcess, Message: "assistant response was aborted"}
	case "length":
		return &Error{Kind: KindProcess, Message: "assistant response hit the output token limit (partial text returned)"}
	case "end_success", "":
		return nil
	default:
		return nil
	}
}

// StreamPrompt runs one prompt through a single Json-mode process and streams
// decoded events. Events are delivered until the channel closes; the error
// channel then closes with at most one diagnostic. Read events first, then
// errors:
//
//	events, errs := client.StreamPrompt(ctx, "hi", nil)
//	for ev := range events { ... }
//	for err := range errs { if err != nil { ... } }
//
// Cancelling ctx kills the process and reports KindCancelled or KindTimeout.
func (c *Client) StreamPrompt(ctx context.Context, prompt string, opts *RunOptions) (<-chan Event, <-chan error) {
	events := make(chan Event, 64)
	errs := make(chan error, 1)

	go func() {
		defer close(errs)
		defer close(events)

		bin, err := c.resolveBinary()
		if err != nil {
			errs <- err
			return
		}
		if err := opts.validate(); err != nil {
			errs <- err
			return
		}
		argv := append([]string{"--mode", "json"}, opts.BuildArgs()...)
		argv = append(argv, prompt)

		cmd := exec.CommandContext(ctx, bin, argv...)
		cmd.Dir = c.runDir(opts)
		cmd.Env = c.BuildEnv(opts, nil)
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			errs <- &Error{Kind: KindSpawn, Message: "stdout pipe", Err: err}
			return
		}
		var stderr strings.Builder
		cmd.Stderr = &stderr
		if err := cmd.Start(); err != nil {
			errs <- &Error{Kind: KindSpawn, Message: "starting pi", Err: err}
			return
		}

		readErr := pumpEvents(ctx, stdout, events)
		waitErr := cmd.Wait()

		switch {
		case ctx.Err() != nil:
			errs <- contextError(ctx.Err())
		case readErr != nil && !isEOF(readErr):
			errs <- &Error{Kind: KindProtocol, Message: "reading event stream", Err: readErr}
		case waitErr != nil:
			errs <- &Error{Kind: KindProcess, Message: exitMessage(waitErr, stderr.String()), Err: waitErr}
		}
	}()

	return events, errs
}

func pumpEvents(ctx context.Context, r io.Reader, events chan<- Event) error {
	reader := bufio.NewReaderSize(r, 64<<10)
	for {
		line, err := reader.ReadBytes('\n')
		line = []byte(strings.TrimRight(string(line), "\r\n"))
		if len(line) > 0 && json.Valid(line) {
			ev, decErr := decodeEvent(line)
			if decErr == nil {
				// Blocking send; ctx cancellation unblocks the pump.
				select {
				case events <- ev:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			// Malformed records are skipped: they are not protocol
			// failures for a one-shot run, pi writes diagnostics to stderr.
		}
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

func isEOF(err error) bool { return err == io.EOF }

func contextError(err error) error {
	if err == context.DeadlineExceeded {
		return &Error{Kind: KindTimeout, Message: "deadline exceeded", Err: err}
	}
	return &Error{Kind: KindCancelled, Message: "context cancelled", Err: err}
}

func exitMessage(waitErr error, stderrTail string) string {
	msg := "pi exited with an error"
	if ee, ok := waitErr.(*exec.ExitError); ok {
		msg = "pi exited " + ee.String()
	}
	if tail := tailStr(stderrTail, 512); tail != "" {
		msg += ": " + tail
	}
	return msg
}

func tailStr(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}
