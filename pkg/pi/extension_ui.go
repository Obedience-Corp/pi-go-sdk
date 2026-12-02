package pi

import (
	"context"
	"encoding/json"
)

// ExtensionUIRequest is an interaction request from an extension running
// inside pi.
//
// Two categories exist (see pi's RPC extension-UI docs):
//
//   - Dialog methods (select, confirm, input, editor) block until the client
//     answers. With no handler installed, the SDK answers cancelled so a
//     headless run can never wedge on a dialog.
//   - Fire-and-forget methods (notify, setStatus, setWidget, setTitle,
//     set_editor_text) expect no answer and are delivered to the handler for
//     display only.
type ExtensionUIRequest struct {
	ID      string `json:"id"`
	Method  string `json:"method"`
	Title   string `json:"title,omitempty"`
	Message string `json:"message,omitempty"`
	// Options are the selectable choices for a select dialog.
	Options []string `json:"options,omitempty"`
	// Placeholder and Prefill apply to input and editor dialogs.
	Placeholder string `json:"placeholder,omitempty"`
	Prefill     string `json:"prefill,omitempty"`
	// TimeoutMS is pi's server-side dialog timeout; when it expires pi
	// resolves with its default value. The SDK does not track it.
	TimeoutMS *int `json:"timeout,omitempty"`
	// NotifyType is info | warning | error for notify.
	NotifyType string `json:"notifyType,omitempty"`
	StatusKey  string `json:"statusKey,omitempty"`
	StatusText string `json:"statusText,omitempty"`
	// Value keeps the full record for methods the SDK does not model.
	Value json.RawMessage `json:"-"`
}

// ExtensionUIResponse is what the SDK sends back for a dialog method.
// Exactly one of Value, Confirmed, or Cancelled should be set; the zero
// response cancels.
type ExtensionUIResponse struct {
	Value     any   `json:"value,omitempty"`
	Confirmed *bool `json:"confirmed,omitempty"`
	Cancelled bool  `json:"cancelled,omitempty"`
}

// ExtensionUIHandler resolves dialog requests. Returning ok=false cancels the
// dialog. Handlers may be called from a background goroutine and must not
// block indefinitely; pi applies its own TimeoutMS when one is set.
type ExtensionUIHandler interface {
	HandleExtensionUI(ctx context.Context, req ExtensionUIRequest) (ExtensionUIResponse, bool)
}

// ExtensionUIFunc adapts a function to ExtensionUIHandler.
type ExtensionUIFunc func(ctx context.Context, req ExtensionUIRequest) (ExtensionUIResponse, bool)

// HandleExtensionUI implements ExtensionUIHandler.
func (f ExtensionUIFunc) HandleExtensionUI(ctx context.Context, req ExtensionUIRequest) (ExtensionUIResponse, bool) {
	return f(ctx, req)
}

func isDialogMethod(method string) bool {
	switch method {
	case "select", "confirm", "input", "editor":
		return true
	}
	return false
}

// cancelResponse is the default dialog answer.
func cancelResponse() ExtensionUIResponse { return ExtensionUIResponse{Cancelled: true} }

func (r ExtensionUIResponse) wire(id string) map[string]any {
	m := map[string]any{"type": "extension_ui_response", "id": id}
	if r.Cancelled || (r.Confirmed == nil && r.Value == nil) {
		m["cancelled"] = true
		return m
	}
	if r.Confirmed != nil {
		m["confirmed"] = *r.Confirmed
	}
	if r.Value != nil {
		m["value"] = r.Value
	}
	return m
}

func boolPtr(v bool) *bool { return &v }
