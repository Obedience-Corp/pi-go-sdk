// stream runs one prompt and prints text deltas as they arrive.
//
//	go run ./examples/stream "Count to five"
package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Obedience-Corp/pi-go-sdk/pkg/pi"
)

func main() {
	prompt := "Count from one to five, comma separated, nothing else."
	if len(os.Args) > 1 {
		prompt = strings.Join(os.Args[1:], " ")
	}

	bin, err := pi.LocateBinary()
	if err != nil {
		fmt.Fprintln(os.Stderr, "locate:", err)
		os.Exit(1)
	}

	client := pi.NewClient(bin)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	events, errs := client.StreamPrompt(ctx, prompt, nil)
	for ev := range events {
		switch e := ev.(type) {
		case *pi.SessionHeader:
			fmt.Fprintf(os.Stderr, "\n[session %s]\n", e.ID)
		case *pi.MessageUpdate:
			if amd := e.AssistantMessageEvent; amd != nil && amd.Type == "text_delta" {
				fmt.Print(amd.Delta)
			}
		case *pi.ToolExecutionStart:
			fmt.Fprintf(os.Stderr, "\n[tool %s]\n", e.ToolName)
		case *pi.AgentEnd:
			fmt.Fprintln(os.Stderr, "\n[run end, willRetry:", e.WillRetry, "]")
		}
	}
	for err := range errs {
		if err != nil {
			fmt.Fprintln(os.Stderr, "\nstream:", err)
			os.Exit(1)
		}
	}
	fmt.Println()
}
