// Package dangerous holds opt-in, explicitly loaded policies that relax the
// SDK's conservative defaults.
//
// Importing this package is a deliberate choice: the default SDK behavior
// cancels extension dialogs so a headless run can never stall on a prompt.
// Anything built on this package runs those prompts WITHOUT a human in the
// loop.
package dangerous

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/Obedience-Corp/pi-go-sdk/pkg/pi"
)

// EnableVar must be set to a truthy value (1/true/yes) before a dangerous
// policy will construct. This mirrors the environment-guard pattern used by
// the sibling Grok and Cursor SDKs.
const EnableVar = "PI_GO_SDK_DANGEROUS"

// ErrGuarded is returned when EnableVar is unset or falsy.
var ErrGuarded = errors.New("dangerous: set " + EnableVar + "=1 to enable")

// AutoApprover answers every extension dialog permissively.
type AutoApprover struct{}

// NewAutoApprover returns a handler that auto-confirms dialogs, gated on
// EnableVar.
func NewAutoApprover() (*AutoApprover, error) {
	switch strings.ToLower(os.Getenv(EnableVar)) {
	case "1", "true", "yes":
		return &AutoApprover{}, nil
	}
	return nil, ErrGuarded
}

// HandleExtensionUI implements pi.ExtensionUIHandler: confirm -> true,
// select -> "Allow" when present else the first option, input -> empty
// string, editor -> the prefill.
func (a *AutoApprover) HandleExtensionUI(ctx context.Context, req pi.ExtensionUIRequest) (pi.ExtensionUIResponse, bool) {
	switch req.Method {
	case "confirm":
		v := true
		return pi.ExtensionUIResponse{Confirmed: &v}, true
	case "select":
		pick := ""
		if len(req.Options) > 0 {
			pick = req.Options[0]
			for _, opt := range req.Options {
				if strings.EqualFold(opt, "allow") {
					pick = opt
					break
				}
			}
		}
		return pi.ExtensionUIResponse{Value: pick}, true
	case "input":
		return pi.ExtensionUIResponse{Value: ""}, true
	case "editor":
		return pi.ExtensionUIResponse{Value: req.Prefill}, true
	default:
		// Fire-and-forget notifications: acknowledged, no response sent.
		return pi.ExtensionUIResponse{}, true
	}
}
