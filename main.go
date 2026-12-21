//
// Copyright (c) 2026 Markku Rossi
//
// All rights reserved.
//

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"charm.land/glamour/v2"
	"charm.land/glamour/v2/ansi"
	"charm.land/glamour/v2/styles"
	"github.com/markkurossi/scheme"
	"github.com/peterh/liner"
)

type Agent struct {
	model  ModelInfo
	client *http.Client
	apiKey string

	scm             *scheme.Scheme
	scmAgentLoop    scheme.Value
	symID           *scheme.Symbol
	symMessage      *scheme.Symbol
	symFunctionCall *scheme.Symbol

	r *glamour.TermRenderer

	previousResponseID string

	contextSize TokenCount
	stats       UsageStats
}

func boolPtr(b bool) *bool {
	return &b
}

func NewAgent(model ModelInfo) (*Agent, error) {
	key := os.Getenv("OPENAI_API_KEY")
	if key == "" {
		return nil, fmt.Errorf("OPENAI_API_KEY is not set")
	}

	// Start with NoTTYStyleConfig so there are zero hardcoded colors
	cfg := styles.NoTTYStyleConfig

	// Enable standard xterm bold and italic codes
	cfg.Strong = ansi.StylePrimitive{Bold: boolPtr(true)}
	cfg.Emph = ansi.StylePrimitive{Italic: boolPtr(true)}

	// Optional: make headings bold without adding color
	cfg.Heading.Bold = boolPtr(true)
	cfg.H1.Bold = boolPtr(true)
	cfg.H2.Bold = boolPtr(true)
	cfg.H3.Bold = boolPtr(true)

	// Optional: keep inline code clean without background color
	cfg.Code = ansi.StyleBlock{
		StylePrimitive: ansi.StylePrimitive{
			Prefix: "`",
			Suffix: "`",
		},
	}

	r, err := glamour.NewTermRenderer(
		glamour.WithStyles(cfg),
		glamour.WithWordWrap(80),
	)
	if err != nil {
		panic(err)
	}

	agent := &Agent{
		model: model,
		client: &http.Client{
			Timeout: 120 * time.Second,
		},
		apiKey: key,
		r:      r,
	}
	err = agent.InitScheme()
	if err != nil {
		return nil, err
	}

	return agent, nil
}

func (agent *Agent) Printf(format string, args ...interface{}) {
	out, _ := agent.r.Render(fmt.Sprintf(format, args...))
	fmt.Print(out)
}

func (agent *Agent) PrintContext() {
	utilization := float64(agent.contextSize) /
		float64(agent.model.ContextWindow)

	fmt.Printf("\u29c9 %.2f%% \u00b7 %v/%v\n",
		utilization*100, agent.contextSize, agent.model.ContextWindow)
}

func (agent *Agent) Tools() []Tool {
	return []Tool{
		{
			Type:        "function",
			Name:        "calculate",
			Description: "Calculate a mathematical expression involving two numbers.",
			Strict:      true,
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"a": map[string]any{
						"type": "number",
					},
					"b": map[string]any{
						"type": "number",
					},
					"operation": map[string]any{
						"type": "string",
						"enum": []string{
							"add",
							"subtract",
							"multiply",
							"divide",
						},
					},
				},
				"required": []string{
					"a",
					"b",
					"operation",
				},
				"additionalProperties": false,
			},
		},
		{
			Type:        "function",
			Name:        "get_current_time",
			Description: "Get the current UTC date and time.",
			Strict:      true,
			Parameters: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"required":             []string{},
				"additionalProperties": false,
			},
		},
	}
}

func executeTool(name string, arguments string) (string, error) {
	switch name {

	case "calculate":
		var args struct {
			A         float64 `json:"a"`
			B         float64 `json:"b"`
			Operation string  `json:"operation"`
		}

		if err := json.Unmarshal([]byte(arguments), &args); err != nil {
			return "", err
		}

		var result float64

		switch args.Operation {
		case "add":
			result = args.A + args.B

		case "subtract":
			result = args.A - args.B

		case "multiply":
			result = args.A * args.B

		case "divide":
			if args.B == 0 {
				return "", fmt.Errorf("division by zero")
			}
			result = args.A / args.B

		default:
			return "", fmt.Errorf(
				"unknown operation: %s",
				args.Operation,
			)
		}

		return strconv.FormatFloat(
			result, 'f', -1, 64,
		), nil

	case "get_current_time":
		return time.Now().UTC().Format(time.RFC3339), nil

	default:
		return "", fmt.Errorf("unknown tool: %s", name)
	}
}

var systemPrompt = `You are a helpful assistant.
Use available tools when they are useful.
Explain your results clearly.`

func (agent *Agent) Run(ctx context.Context, question string) (string, error) {
	previousResponseID := agent.previousResponseID

	req := APIRequest{
		Model:        agent.model.Name,
		Instructions: systemPrompt,
		Input: []Message{
			Message{
				Role:    "user",
				Content: question,
			},
		},
		Tools:              agent.Tools(),
		PreviousResponseID: previousResponseID,
	}

	const maxIterations = 10

	for iteration := 0; iteration < maxIterations; iteration++ {
		response, err := agent.Request(ctx, req)
		if err != nil {
			return "", err
		}
		agent.previousResponseID = response.ID

		// Account for every API request, including tool calls.
		var stats UsageStats
		stats.Add(response.Usage)
		agent.stats.Add(response.Usage)
		stats.Print(agent.model, "  ∑")

		// Advance the local response chain.
		previousResponseID = response.ID

		var outputs []ToolOutput
		var answer string

		for _, item := range response.Output {
			switch item.Type {
			case "message":
				for _, content := range item.Content {
					if content.Type == "output_text" {
						answer += content.Text
					}
				}

			case "function_call":
				fmt.Printf("  ⚒ %s(%s)\n", item.Name, item.Arguments)
				result, err := executeTool(item.Name, item.Arguments)
				if err != nil {
					result = "Tool error: " + err.Error()
				}

				fmt.Printf("  ↳ %s\n", result)

				outputs = append(outputs, ToolOutput{
					Type:   "function_call_output",
					CallID: item.CallID,
					Output: result,
				})
			}
		}

		// Completed assistant turn: commit conversation state.
		if len(outputs) == 0 {
			agent.previousResponseID = response.ID

			contextTokens := response.Usage.TotalTokens
			if contextTokens == 0 {
				contextTokens = response.Usage.InputTokens +
					response.Usage.OutputTokens
			}
			agent.contextSize = TokenCount(contextTokens)

			return answer, nil
		}

		// Continue with the tool results.
		req = APIRequest{
			Model:              agent.model.Name,
			PreviousResponseID: previousResponseID,
			Instructions:       systemPrompt,
			Input:              outputs,
			Tools:              agent.Tools(),
		}
	}

	return "", fmt.Errorf("maximum agent iterations exceeded")
}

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
	ctx := context.Background()

	agent, err := NewAgent(models[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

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

		answer, err := agent.Run(ctx, line)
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

	case strings.HasPrefix(line, "/scheme"):
		answer, err := agent.RunScheme(line[7:])
		if err != nil {
			return err
		}
		out, _ := agent.r.Render(answer)

		fmt.Println()
		fmt.Printf("\u21D2 %v\n", strings.TrimSpace(out))
		agent.stats.Print(agent.model, "\u222b")
		agent.PrintContext()
		fmt.Println()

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
