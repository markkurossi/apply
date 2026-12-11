//
// Copyright (c) 2026 Markku Rossi
//
// All rights reserved.
//

package main

import (
	"bufio"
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
)

const (
	apiURL = "https://api.openai.com/v1/responses"
	model  = "gpt-6-luna"
)

type Agent struct {
	client *http.Client
	apiKey string

	stats UsageStats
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

type Cost struct {
	Input       float64
	CachedInput float64
	Output      float64
}

var (
	GPT62AstraCost = Cost{
		Input:       8.00,
		CachedInput: 0.40,
		Output:      40.00,
	}

	GPT6LunaCost = Cost{
		Input:       0.10,
		CachedInput: 0.01,
		Output:      0.50,
	}
)

func (u UsageStats) Cost(cost Cost) float64 {
	uncached := u.InputTokens - u.CachedTokens

	return (float64(uncached)*cost.Input +
		float64(u.CachedTokens)*cost.CachedInput +
		float64(u.OutputTokens)*cost.Output) / 1_000_000
}

func (u UsageStats) Print(prefix string) {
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
	msg += fmt.Sprintf(" \u00b7 $%.6f", u.Cost(GPT6LunaCost))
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

func NewAgent() (*Agent, error) {
	key := os.Getenv("OPENAI_API_KEY")
	if key == "" {
		return nil, fmt.Errorf("OPENAI_API_KEY is not set")
	}

	return &Agent{
		client: &http.Client{
			Timeout: 120 * time.Second,
		},
		apiKey: key,
	}, nil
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

	req := APIRequest{
		Model:        model,
		Instructions: instructions,
		Input:        question,
		Tools:        a.Tools(),
	}

	const maxIterations = 10

	var stats UsageStats

	for iteration := 0; iteration < maxIterations; iteration++ {
		response, err := a.Request(ctx, req)
		if err != nil {
			return "", err
		}

		stats.Add(response.Usage)
		a.stats.Add(response.Usage)
		stats.Print("\u2211")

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
				fmt.Printf("\u2692 %s(%s)\n", item.Name, item.Arguments)

				result, err := executeTool(item.Name, item.Arguments)
				if err != nil {
					result = "Tool error: " + err.Error()
				}

				fmt.Printf("\u21B3 %s\n", result)

				outputs = append(outputs, ToolOutput{
					Type:   "function_call_output",
					CallID: item.CallID,
					Output: result,
				})
			}
		}

		// No more tool calls: return the final answer.
		if len(outputs) == 0 {
			return answer, nil
		}

		// Continue the conversation with tool results.
		req = APIRequest{
			Model:              model,
			PreviousResponseID: response.ID,
			Instructions:       instructions,
			Input:              outputs,
			Tools:              a.Tools(),
		}
	}

	return "", fmt.Errorf("maximum agent iterations exceeded")
}

func main() {
	ctx := context.Background()

	agent, err := NewAgent()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	fmt.Println("Go Agent")
	fmt.Println("Type 'exit' to quit.")
	fmt.Println()

	reader := bufio.NewReader(os.Stdin)

	for {
		fmt.Print("> ")

		question, err := reader.ReadString('\n')
		if err != nil && len(question) == 0 {
			break
		}

		question = strings.TrimSpace(question)

		if question == "exit" {
			break
		}

		if question == "" {
			continue
		}

		answer, err := agent.Run(ctx, question)
		if err != nil {
			fmt.Println("Error:", err)
			continue
		}

		fmt.Println()
		fmt.Println("\u21D2 ", answer)
		agent.stats.Print("\u222b")
		fmt.Println()
	}
}
