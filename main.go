//
// Copyright (c) 2026 Markku Rossi
//
// All rights reserved.
//

package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"strings"

	"github.com/hymkor/go-multiline-ny"
	"github.com/markkurossi/apply/tavily"
	"github.com/nyaosorg/go-readline-ny/simplehistory"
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

var (
	tavilyApiKey string
)

func main() {
	apiKey := os.Getenv("OPENAI_API_KEY")
	if len(apiKey) == 0 {
		log.Fatalf("OPENAI_API_KEY is not set")
	}
	tavilyApiKey = os.Getenv("TAVILY_API_KEY")
	if len(apiKey) == 0 {
		log.Fatalf("TAVILY_API_KEY is not set")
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

Control commands start with /
- /exit : quit
- /help : show command help

Line editing commands:
- C-m or Enter      : Insert a linefeed
- C-p or UP         : Move to the previous line
- C-n or DOWN       : Move to the next line
- C-j or Meta+Enter : Submit
- C-c               : Abort
- C-D with no chars : Quit
- C-UP   or Meta-P  : Move to the previous history entry
- C-DOWN or Meta-N  : Move to the next history entry
`

	agent.Printf("%s\n", banner)

	ctx := context.Background()

	var ed multiline.Editor
	ed.SetPrompt(func(w io.Writer, lnum int) (int, error) {
		if lnum == 0 {
			return fmt.Fprintf(w, "apply> ")
		}
		return fmt.Fprintf(w, "%4d > ", lnum)
	})

	history := simplehistory.New()
	ed.SetHistory(history)
	ed.SetHistoryCycling(true)

	for {
		lines, err := ed.Read(ctx)
		if err != nil {
			if err == io.EOF {
				fmt.Println("EOF")
				break
			}
			reportError(err)
			continue
		}
		line := strings.Join(lines, "\n")
		line = strings.TrimSpace(line)
		history.Add(line)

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

	case strings.HasPrefix(line, "/search"):
		tavily.Search(tavilyApiKey)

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
