// Run from the repository root. Pass --live to make a billable request.
package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "test/consumer/bridge/turn.ts")
	cmd.Env = []string{}
	if len(os.Args) == 2 && os.Args[1] == "--live" {
		cmd.Args = append(cmd.Args, "--live")
		cmd.Env = []string{"MODEL=" + os.Getenv("MODEL"), "OPENAI_API_KEY=" + os.Getenv("OPENAI_API_KEY")}
	}
	cmd.Stdin = strings.NewReader("What is a merge base?")
	cmd.Stderr = os.Stderr
	answer, err := cmd.Output()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Print(string(answer))
}
