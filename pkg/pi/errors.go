package pi

import (
	"context"
	"errors"
	"os/exec"
	"strings"
)

// Kind classifies SDK failures so callers can branch without parsing strings.
type Kind string

const (
	// KindLocate: no usable pi binary was found.
	KindLocate Kind = "locate"
	// KindSpawn: the process could not be started.
	KindSpawn Kind = "spawn"
	// KindProtocol: a malformed or unclassifiable protocol record.
	KindProtocol Kind = "protocol"
	// KindCommand: pi rejected a command (response success:false) or the
	// request was invalid before it was sent.
	KindCommand Kind = "command"
	// KindInvalid: caller-side validation failed before any process ran.
	KindInvalid Kind = "invalid"
	// KindProcess: the child exited unexpectedly or reported a failed run.
	KindProcess Kind = "process"
	// KindCancelled: the caller's context was cancelled.
	KindCancelled Kind = "cancelled"
	// KindTimeout: the caller's context deadline expired.
	KindTimeout Kind = "timeout"
	// KindClosed: the session was already closed or became so mid-call.
	KindClosed Kind = "closed"
)

// Error is the SDK's error type. It satisfies errors.Is/As and unwraps to
// the underlying cause when one exists.
type Error struct {
	Kind    Kind
	Command string // RPC command name, when the error came from a response
	Message string
	Err     error
}

func (e *Error) Error() string {
	var sb strings.Builder
	sb.WriteString("pi: ")
	sb.WriteString(string(e.Kind))
	if e.Command != "" {
		sb.WriteString(" (")
		sb.WriteString(e.Command)
		sb.WriteString(")")
	}
	if e.Message != "" {
		sb.WriteString(": ")
		sb.WriteString(e.Message)
	}
	if e.Err != nil && e.Err.Error() != e.Message {
		sb.WriteString(": ")
		sb.WriteString(e.Err.Error())
	}
	return sb.String()
}

func (e *Error) Unwrap() error { return e.Err }

func (e *Error) Is(target error) bool {
	var t *Error
	if errors.As(target, &t) {
		return t.Kind == e.Kind
	}
	return false
}

func newError(kind Kind, message string, err error) *Error {
	return &Error{Kind: kind, Message: message, Err: err}
}

func commandError(command, message string) *Error {
	return &Error{Kind: KindCommand, Command: command, Message: message}
}

// ValidateRequest reports whether the caller's request is malformed before
// any process is started.
func validateRequest(err error) *Error {
	return &Error{Kind: KindInvalid, Message: err.Error(), Err: err}
}

// Classify maps an arbitrary error onto a Kind. It returns the error's own
// Kind when it is already a *Error, context cancellation and deadline
// expiry, exec failures, and a generic process fallback otherwise.
func Classify(err error) Kind {
	if err == nil {
		return ""
	}
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	switch {
	case errors.Is(err, context.Canceled):
		return KindCancelled
	case errors.Is(err, context.DeadlineExceeded):
		return KindTimeout
	case errors.Is(err, exec.ErrNotFound):
		return KindLocate
	}
	return KindProcess
}

// KindOf reports the Kind of err, including nil (which has no Kind).
func KindOf(err error) Kind { return Classify(err) }

// IsKind reports whether err carries the given Kind.
func IsKind(err error, kind Kind) bool { return Classify(err) == kind }
