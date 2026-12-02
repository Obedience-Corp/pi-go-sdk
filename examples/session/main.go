// session drives a long-lived RPC session: two prompts that share one
// process, then state and cleanup.
//
//	go run ./examples/session
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/Obedience-Corp/pi-go-sdk/pkg/pi"
)

func main() {
	bin, err := pi.LocateBinary()
	if err != nil {
		fmt.Fprintln(os.Stderr, "locate:", err)
		os.Exit(1)
	}
	client := pi.NewClient(bin)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	// NoSession keeps this example side-effect free; drop it (and set
	// SessionID/SessionDir) for persistent pi sessions.
	session, err := client.Start(ctx, &pi.RunOptions{NoSession: true, Name: "sdk-example"})
	if err != nil {
		fmt.Fprintln(os.Stderr, "start:", err)
		os.Exit(1)
	}
	defer session.Close()

	for _, prompt := range []string{
		"Reply with the word ONE and nothing else.",
		"Reply with the word TWO and nothing else.",
	} {
		result, err := session.PromptAndWait(ctx, prompt, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, "prompt:", err)
			os.Exit(1)
		}
		fmt.Printf("%s  (stop=%s session=%s disposition=%s)\n",
			result.Text, result.StopReason, result.SessionID, result.Disposition)
	}

	state, err := session.State(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "state:", err)
		os.Exit(1)
	}
	var model string
	if state.Model != nil {
		model = state.Model.ID + " (" + state.Model.Provider + ")"
	}
	fmt.Printf("model=%s thinking=%s messages=%d\n",
		model, state.ThinkingLevel, state.MessageCount)
}
