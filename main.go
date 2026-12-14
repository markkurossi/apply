//
// Copyright (c) 2026 Markku Rossi
//
// All rights reserved.
//

package main

import (
	"bytes"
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
	"github.com/peterh/liner"
)

const (
	apiURL = "https://api.openai.com/v1/responses"
)

type ModelInfo struct {
	Name            string
	ContextWindow   TokenCount
	MaxInputTokens  TokenCount
	MaxOutputTokens TokenCount
	KnowledgeCutoff string
	ReasoningTokens bool
	Cost            Cost
}

type TokenCount int

func (tc TokenCount) String() string {
	if tc < 1_000 {
		return strconv.Itoa(int(tc))
	}
	if tc < 1_000_000 {
		return fmt.Sprintf("%.2fk", float64(tc)/1000)
	}
	return fmt.Sprintf("%.2fM", float64(tc)/1_000_000)
}

type Cost struct {
	Input       float64
	CachedInput float64
	CacheWrites float64
	Output      float64
}

var models = []ModelInfo{
	{
		Name:            "gpt-6.2-astra",
		ContextWindow:   1_050_000,
		MaxInputTokens:  922_000,
		MaxOutputTokens: 128_000,
		KnowledgeCutoff: "May 18, 2026",
		ReasoningTokens: true,
		Cost: Cost{
			Input:       8.000,
			CachedInput: 0.400,
			CacheWrites: 10.000,
			Output:      40.000,
		},
	},
	{
		Name:            "gpt-6-luna",
		ContextWindow:   1_050_000,
		MaxOutputTokens: 128_000,
		KnowledgeCutoff: "May 18, 2026",
		ReasoningTokens: true,
		Cost: Cost{
			Input:       0.100,
			CachedInput: 0.010,
			CacheWrites: 0.125,
			Output:      0.500,
		},
	},
}

type Agent struct {
	model  ModelInfo
	client *http.Client
	apiKey string

	r *glamour.TermRenderer

	previousResponseID string

	contextSize TokenCount
	stats       UsageStats
}

type APIRequest struct {
	Model              string `json:"model"`
	Instructions       string `json:"instructions,omitempty"`
	Input              any    `json:"input"`
	Tools              []Tool `json:"tools,omitempty"`
	PreviousResponseID string `json:"previous_response_id,omitempty"`
}

type Tool struct {
	Type        string         `json:"type"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
	Strict      bool           `json:"strict"`
}

type APIResponse struct {
	ID     string       `json:"id"`
	Output []OutputItem `json:"output"`
	Usage  Usage        `json:"usage"`
}

type Usage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
	TotalTokens  int `json:"total_tokens"`

	InputTokensDetails struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"input_tokens_details"`

	OutputTokensDetails struct {
		ReasoningTokens int `json:"reasoning_tokens"`
	} `json:"output_tokens_details"`
}

type UsageStats struct {
	InputTokens     int
	OutputTokens    int
	CachedTokens    int
	ReasoningTokens int
	Requests        int
}

func (u *UsageStats) Add(v Usage) {
	u.InputTokens += v.InputTokens
	u.OutputTokens += v.OutputTokens
	u.CachedTokens += v.InputTokensDetails.CachedTokens
	u.ReasoningTokens += v.OutputTokensDetails.ReasoningTokens
	u.Requests++
}

func (u UsageStats) TotalTokens() int {
	return u.InputTokens + u.OutputTokens
}

func (u UsageStats) Cost(cost Cost) float64 {
	uncached := u.InputTokens - u.CachedTokens

	return (float64(uncached)*cost.Input +
		float64(u.CachedTokens)*cost.CachedInput +
		float64(u.OutputTokens)*cost.Output) / 1_000_000
}

func (u UsageStats) Print(model ModelInfo, prefix string) {
	msg := prefix
	if u.InputTokens > 0 {
		msg += fmt.Sprintf(" %d\u2191", u.InputTokens)
	}
	if u.OutputTokens > 0 {
		msg += fmt.Sprintf(" %d\u2193", u.OutputTokens)
	}
	if u.ReasoningTokens > 0 {
		msg += fmt.Sprintf(" %d\u2234", u.ReasoningTokens)
	}

	msg += fmt.Sprintf(" \u00b7 $%.6f", u.Cost(model.Cost))
	fmt.Println(msg)
}

type OutputItem struct {
	Type      string `json:"type"`
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
	Content   []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
}

type ToolOutput struct {
	Type   string `json:"type"`
	CallID string `json:"call_id"`
	Output string `json:"output"`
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

	md := "Context **window** is at *62%* (`128k` limit)."
	out, _ := r.Render(md)
	fmt.Print(out)

	return &Agent{
		model: model,
		client: &http.Client{
			Timeout: 120 * time.Second,
		},
		apiKey: key,

		r: r,
	}, nil
}

func (a *Agent) PrintContext() {
	utilization := float64(a.contextSize) / float64(a.model.ContextWindow)

	fmt.Printf("\u29c9 %.2f%% \u00b7 %v/%v\n",
		utilization*100, a.contextSize, a.model.ContextWindow)
}

func (a *Agent) Request(ctx context.Context, req APIRequest) (
	*APIResponse, error) {

	data, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL,
		bytes.NewReader(data),
	)
	if err != nil {
		return nil, err
	}

	httpReq.Header.Set("Authorization", "Bearer "+a.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := a.client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("OpenAI API returned %s: %s", resp.Status, body)
	}

	var result APIResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}

	a.previousResponseID = result.ID

	return &result, nil
}

func (a *Agent) Tools() []Tool {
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

func (a *Agent) Run(ctx context.Context, question string) (string, error) {
	instructions := `You are a helpful assistant.
Use available tools when they are useful.
Explain your results clearly.`

	previousResponseID := a.previousResponseID

	req := APIRequest{
		Model:              a.model.Name,
		Instructions:       instructions,
		Input:              question,
		Tools:              a.Tools(),
		PreviousResponseID: previousResponseID,
	}

	const maxIterations = 10

	for iteration := 0; iteration < maxIterations; iteration++ {
		response, err := a.Request(ctx, req)
		if err != nil {
			return "", err
		}

		// Account for every API request, including tool calls.
		var stats UsageStats
		stats.Add(response.Usage)
		a.stats.Add(response.Usage)
		stats.Print(a.model, "  ∑")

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
				fmt.Printf("  ⚒ %s(%s)\n",
					item.Name, item.Arguments)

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
			a.previousResponseID = response.ID

			contextTokens := response.Usage.TotalTokens
			if contextTokens == 0 {
				contextTokens = response.Usage.InputTokens +
					response.Usage.OutputTokens
			}
			a.contextSize = TokenCount(contextTokens)

			return answer, nil
		}

		// Continue with the tool results.
		req = APIRequest{
			Model:              a.model.Name,
			PreviousResponseID: previousResponseID,
			Instructions:       instructions,
			Input:              outputs,
			Tools:              a.Tools(),
		}
	}

	return "", fmt.Errorf("maximum agent iterations exceeded")
}

func main() {
	ctx := context.Background()

	agent, err := NewAgent(models[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	fmt.Println("Apply - A programmable runtime for LLM agents.")
	fmt.Println()
	fmt.Println("Type '/exit' to quit.")
	fmt.Println("Control commands start with /, type /help for details.")
	fmt.Println()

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
		if line == "/exit" {
			break
		}
		if line == "/reset" {
			agent.previousResponseID = ""
			agent.contextSize = 0

			fmt.Printf("context window reset\n")
			continue
		}
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "/") {
			err = handleControl(line)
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

func handleControl(line string) error {
	switch line {
	default:
		return fmt.Errorf("unknown commmand: %v", line)
	}
}

func reportError(err error) {
	fmt.Printf("\u2717 %v\n", err)
}

func warningf(format string, args ...interface{}) {
	fmt.Printf("\u26a0 ")
	fmt.Printf(format, args...)
}
