//
// Copyright (c) 2026 Markku Rossi
//
// All rights reserved.
//

package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/peterh/liner"
)

var allowedEnv = map[string]bool{
	"TERM_PROGRAM": true,
	"SHELL":        true,
	"TERM":         true,
	"USER":         true,
	"PATH":         true,
	"HOME":         true,
	"LC_CTYPE":     true,
}

func main() {
	apiKey := os.Getenv("OPENAI_API_KEY")
	if len(apiKey) == 0 {
		fmt.Fprintln(os.Stderr, "OPENAI_API_KEY is not set")
		os.Exit(1)
	}
	agent, err := NewAgent(apiKey, models[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	// Clear all but whitelisted environment variables.
	for _, envvar := range os.Environ() {
		idx := strings.IndexByte(envvar, '=')
		if idx <= 0 {
			continue
		}
		ev := envvar[:idx]
		if !allowedEnv[ev] {
			os.Unsetenv(ev)
		}
	}

	banner := `
**Apply** - _A programmable runtime for LLM agents_.

Type '/exit' to quit.
Control commands start with /, type '/help' for details.
`

	agent.Printf("%s\n", banner)

	rl := liner.NewLiner()
	defer rl.Close()

	for {
		line, err := rl.Prompt("> ")
		if err != nil {
			if err == io.EOF {
				fmt.Println("EOF")
				break
			}
			reportError(err)
			continue
		}
		rl.AppendHistory(line)

		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if line == "/exit" {
			break
		}
		if strings.HasPrefix(line, "/") {
			err = agent.handleControl(line)
			if err != nil {
				reportError(err)
			}
			continue
		}

		answer, err := agent.RunScheme(line)
		if err != nil {
			reportError(err)
			continue
		}

		out, _ := agent.r.Render(answer)

		fmt.Println()
		fmt.Printf("\u21D2 %v\n", strings.TrimSpace(out))
		agent.stats.Print(agent.model, "\u222b")
		agent.PrintContext()
		fmt.Println()
	}
}

func (agent *Agent) handleControl(line string) error {
	switch {
	case strings.HasPrefix(line, "/reset"):
		agent.previousResponseID = ""
		agent.contextSize = 0
		fmt.Printf("context window reset\n")

	default:
		return fmt.Errorf("unknown commmand: %v", line)
	}
	return nil
}

func reportError(err error) {
	fmt.Printf("\u2717 %v\n", err)
}

func warningf(format string, args ...interface{}) {
	fmt.Printf("\u26a0 ")
	fmt.Printf(format, args...)
}
