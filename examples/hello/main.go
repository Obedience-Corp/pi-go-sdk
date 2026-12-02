// hello runs one prompt to completion and prints the authoritative result.
//
//	go run ./examples/hello "Reply with PONG only"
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
	prompt := "Reply with the word PONG and nothing else."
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

	result, err := client.RunPromptCtx(ctx, prompt, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, "run:", err)
		os.Exit(1)
	}

	fmt.Println(result.Text)
	fmt.Fprintf(os.Stderr, "stop=%s session=%s usage=%+v\n",
		result.StopReason, result.SessionID, result.Usage)
}
