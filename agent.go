//
// Copyright (c) 2026 Markku Rossi
//
// All rights reserved.
//

package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"charm.land/glamour/v2"
	"charm.land/glamour/v2/ansi"
	"charm.land/glamour/v2/styles"
	"github.com/markkurossi/scheme"
	"github.com/markkurossi/scheme/types"
)

// prompts hold Apply's system prompts.
//
//go:embed prompts/*.md
var prompts embed.FS

// scmSource holds Apply's Scheme source code.
//
//go:embed scm/*.scm
var scmSource embed.FS

type Agent struct {
	model  ModelInfo
	client *http.Client
	apiKey string

	scm             *scheme.Scheme
	scmAgentLoop    scheme.Value
	symID           *scheme.Symbol
	symMessage      *scheme.Symbol
	symFunctionCall *scheme.Symbol

	symUsage           *scheme.Symbol
	symInputTokens     *scheme.Symbol
	symOutputTokens    *scheme.Symbol
	symTotalTokens     *scheme.Symbol
	symCachedTokens    *scheme.Symbol
	symReasoningTokens *scheme.Symbol

	r *glamour.TermRenderer

	previousResponseID string

	contextSize TokenCount
	stats       UsageStats
}

func boolPtr(b bool) *bool {
	return &b
}

func NewAgent(apiKey string, model ModelInfo) (*Agent, error) {

	cfg := styles.NoTTYStyleConfig

	// No indentation for text, keep the default indentation for code
	// blocks.
	zero := uint(0)
	cfg.Document.Margin = &zero
	// cfg.CodeBlock.StyleBlock.Margin = &zero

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
		return nil, err
	}

	agent := &Agent{
		model: model,
		client: &http.Client{
			Timeout: 120 * time.Second,
		},
		apiKey: apiKey,
		r:      r,
	}
	err = agent.initScheme()
	if err != nil {
		return nil, err
	}

	return agent, nil
}

func (agent *Agent) Printf(format string, args ...interface{}) {
	agent.Print(fmt.Sprintf(format, args...))
}

func (agent *Agent) Print(msg string) {
	out, _ := agent.r.Render(msg)
	fmt.Print(out)
}

func (agent *Agent) PrintContext() {
	utilization := float64(agent.contextSize) /
		float64(agent.model.ContextWindow)

	fmt.Printf("\u29c9 %.2f%% \u00b7 %v/%v\n",
		utilization*100, agent.contextSize, agent.model.ContextWindow)
}

func (agent *Agent) initScheme() error {
	wd, err := os.Getwd()
	if err != nil {
		return err
	}

	fs := scheme.NewFileSystem("/work")
	root, err := os.OpenRoot(wd)
	if err != nil {
		return err
	}
	err = fs.Mount("work", scheme.NewFileMount(root, true, true, -1, -1))
	if err != nil {
		return err
	}

	homedir, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	applyHome := filepath.Join(homedir, ".apply")
	err = os.Mkdir(applyHome, 0750)
	if err != nil && !os.IsExist(err) {
		return fmt.Errorf("failed to create %v: %v", applyHome, err)
	}
	root, err = os.OpenRoot(applyHome)
	if err != nil {
		return err
	}
	err = fs.Mount("home", scheme.NewFileMount(root, true, true, -1, -1))
	if err != nil {
		return err
	}
	err = os.Setenv("HOME", "/home")
	if err != nil {
		return err
	}

	goHome := filepath.Join(homedir, "go")
	root, err = os.OpenRoot(goHome)
	if err != nil {
		return err
	}
	err = fs.Mount("go", scheme.NewFileMount(root, true, false, -1, -1))
	if err != nil {
		return err
	}
	err = os.Setenv("GOHOME", "/go")
	if err != nil {
		return err
	}

	params := scheme.Params{
		FS: fs,
	}
	scm, err := scheme.NewWithParams(params)
	if err != nil {
		return err
	}
	env := scm.InteractionEnv()

	agent.symID = env.Intern("id")
	agent.symMessage = env.Intern("message")
	agent.symFunctionCall = env.Intern("function-call")

	agent.symUsage = env.Intern("usage")
	agent.symInputTokens = env.Intern("input-tokens")
	agent.symOutputTokens = env.Intern("output-tokens")
	agent.symTotalTokens = env.Intern("total-tokens")
	agent.symCachedTokens = env.Intern("cachded-tokens")
	agent.symReasoningTokens = env.Intern("reasoning-tokens")

	err = env.DefineBuiltin(nil, scheme.Builtin{
		Name: "llm-call",
		Args: []string{
			"input<pair<symbol,?>",
			"previous-response-id<string>",
		},
		Return: types.Any,
		Native: agent.scmLLMCall,
		Doc: scheme.Scmdoc{
			Doc: `Make a call to the LLM API with <inputs> and <previous-response-id>`,
		},
	})
	if err != nil {
		return err
	}
	err = env.DefineBuiltin(nil, scheme.Builtin{
		Name:   "set-context-size!",
		Args:   []string{"size<int>"},
		Return: types.Any,
		Native: agent.scmSetContextSize,
		Doc: scheme.Scmdoc{
			Doc: `Set the session context window size to size.`,
		},
	})
	if err != nil {
		return err
	}
	err = env.DefineBuiltin(nil, scheme.Builtin{
		Name:   "current-time",
		Return: types.InexactInteger,
		Native: func(scm *scheme.Scheme, args []scheme.Value) (
			scheme.Value, error) {

			// XXX check SRFI time.Now().UTC().Format(time.RFC3339), nil

			return scheme.Int(time.Now().Unix()), nil
		},
		Doc: scheme.Scmdoc{
			Doc: `Returns the current system time as an exact integer representing the number of seconds elapsed since the Unix epoch (1970-01-01 00:00:00 UTC), excluding leap seconds.`,
		},
	})
	if err != nil {
		return err
	}
	err = env.DefineBuiltin(nil, scheme.Builtin{
		Name:   "print",
		Return: types.Any,
		Native: func(scm *scheme.Scheme, args []scheme.Value) (
			scheme.Value, error) {
			// XXX this is agent.scmPrint
			return scheme.Int(time.Now().Unix()), nil
		},
		Doc: scheme.Scmdoc{
			Doc: `Returns the current system time as an exact integer representing the number of seconds elapsed since the Unix epoch (1970-01-01 00:00:00 UTC), excluding leap seconds.`,
		},
	})
	if err != nil {
		return err
	}

	agentScmName := "scm/agent.scm"
	agentScm, err := scmSource.ReadFile(agentScmName)
	if err != nil {
		return err
	}
	v, err := scm.Eval(agentScmName, bytes.NewReader(agentScm))
	if err != nil {
		return err
	}

	agent.scm = scm
	agent.scmAgentLoop = v

	return nil
}

func (agent *Agent) RunScheme(prompt string) (string, error) {
	args := []scheme.Value{
		scheme.List(agent.symMessage, scheme.String(prompt)),
	}

	v, err := agent.scm.Apply(agent.scmAgentLoop, args)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%v", v), nil
}

type ScmToolResult struct {
	Ok     bool          `json:"ok"`
	Result string        `json:"result,omitempty"`
	Error  *ScmToolError `json:"error,omitempty"`
}

type ScmToolError struct {
	Category string           `json:"category"`
	Message  string           `json:"message"`
	Location *ScmToolLocation `json:"location,omitempty"`
}

type ScmToolLocation struct {
	Source string `json:"source"`
	Line   int    `json:"line"`
	Column int    `json:"column,omitempty"`
}

// parseLocation parses error location string in format:
//
//	"<source>:<line>[:<column>]"
func parseLocation(loc string) *ScmToolLocation {
	parts := strings.Split(loc, ":")

	if len(parts) > 2 {
		line, err := strconv.Atoi(parts[len(parts)-2])
		if err != nil {
			line, err := strconv.Atoi(parts[len(parts)-1])
			if err != nil {
				return nil
			}
			return &ScmToolLocation{
				Source: strings.Join(parts[:len(parts)-1], ":"),
				Line:   line,
			}
		}
		col, err := strconv.Atoi(parts[len(parts)-1])
		if err != nil {
			return nil
		}
		return &ScmToolLocation{
			Source: strings.Join(parts[:len(parts)-2], ":"),
			Line:   line,
			Column: col,
		}
	}
	if len(parts) > 1 {
		line, err := strconv.Atoi(parts[len(parts)-1])
		if err != nil {
			return nil
		}
		return &ScmToolLocation{
			Source: parts[0],
			Line:   line,
		}
	}
	return nil
}

func (agent *Agent) scmLLMCall(scm *scheme.Scheme, args []scheme.Value) (
	scheme.Value, error) {

	inputs, ok := scheme.ListValues(args[0])
	if !ok || len(inputs) < 2 {
		return nil, fmt.Errorf("invalid LLM input: %v", args)
	}
	prevID, ok := args[1].(scheme.String)
	if !ok {
		return nil, fmt.Errorf("invalid previous-response-id: %v", args[1])
	}

	req := APIRequest{
		Model:              agent.model.Name,
		PreviousResponseID: string(prevID),
		Tools:              agentTools,
	}

	if scheme.IsSymbol(inputs[0], "message") {
		var msgs []Message
		if len(prevID) == 0 {
			systemPrompt, err := prompts.ReadFile("prompts/system.md")
			if err != nil {
				return nil, err
			}

			msgs = append(msgs, Message{
				Role:    "developer",
				Content: string(systemPrompt),
			})
		}
		for i := 1; i < len(inputs); i++ {
			prompt, ok := inputs[i].(scheme.String)
			if !ok {
				return nil, fmt.Errorf("invalid message string: %v", inputs[i])
			}
			msgs = append(msgs, Message{
				Role:    "user",
				Content: prompt,
			})
		}
		req.Input = msgs
	} else if scheme.IsSymbol(inputs[0], "tool-result") {
		var outputs []ToolOutput

		// Process all tool call result.
		for i := 1; i < len(inputs); i++ {
			result, ok := scheme.ListValues(inputs[i])
			if !ok || len(result) < 3 {
				return nil, fmt.Errorf("invalid tool result: %v", inputs[i])
			}

			callID, ok := result[0].(scheme.String)
			if !ok {
				return nil, fmt.Errorf("invalid call ID: %v", result[0])
			}
			output := ToolOutput{
				Type:   "function_call_output",
				CallID: string(callID),
			}
			var scmResult *ScmToolResult

			success, ok := result[1].(scheme.Boolean)
			if !ok {
				return nil, fmt.Errorf("invalid succes: %v", result[1])
			}
			if success {
				// (<call-id> #t "<output-value>")
				val, ok := result[2].(scheme.String)
				if !ok {
					return nil, fmt.Errorf("invalid scheme result: %v",
						result[2])
				}
				scmResult = &ScmToolResult{
					Ok:     true,
					Result: string(val),
				}
			} else {
				// (<call-id> #f <category> <message> <location>)
				if len(result) != 5 {
					return nil, fmt.Errorf("invalid failed tool result: %v",
						result)
				}
				cat, ok := result[2].(scheme.String)
				if !ok {
					return nil, fmt.Errorf("invalid error category: %v",
						result[2])
				}
				msg, ok := result[3].(scheme.String)
				if !ok {
					return nil, fmt.Errorf("invalid error message: %v",
						result[3])
				}
				loc, ok := result[4].(scheme.String)
				if !ok {
					return nil, fmt.Errorf("invalid error location: %v",
						result[4])
				}
				scmResult = &ScmToolResult{
					Ok: false,
					Error: &ScmToolError{
						Category: string(cat),
						Message:  string(msg),
						Location: parseLocation(string(loc)),
					},
				}
			}
			data, err := json.Marshal(scmResult)
			if err != nil {
				return nil, err
			}
			output.Output = string(data)

			outputs = append(outputs, output)
		}
		req.Input = outputs
	} else {
		return nil, fmt.Errorf("invalid request type: %v", inputs[0])
	}

	ctx := context.Background()
	resp, err := agent.Request(ctx, req)
	if err != nil {
		return nil, err
	}

	// Account for every API request, including tool calls.
	var stats UsageStats
	stats.Add(resp.Usage)
	agent.stats.Add(resp.Usage)
	stats.Print(agent.model, "  ∑")

	var result scheme.ListBuilder

	result.Add(scheme.NewPair(agent.symID, scheme.String(resp.ID)))

	for _, item := range resp.Output {
		switch item.Type {
		case "message":
			var lb scheme.ListBuilder
			for _, content := range item.Content {
				lb.AddPair(scheme.NewPair(
					scheme.String(content.Type),
					scheme.String(content.Text)))
			}
			result.Add(scheme.NewPair(agent.symMessage, lb.B()))

		case "function_call":
			var lb scheme.ListBuilder

			args, err := jsonToAssoc(item.Arguments)
			if err != nil {
				return nil, err
			}
			lb.Add(scheme.String(item.Name), scheme.String(item.CallID), args)

			result.Add(scheme.NewPair(agent.symFunctionCall, lb.B()))
		}
	}

	// Usage status.
	var lb scheme.ListBuilder
	lb.Add(scheme.NewPair(agent.symInputTokens,
		scheme.Int(resp.Usage.InputTokens)))
	lb.Add(scheme.NewPair(agent.symOutputTokens,
		scheme.Int(resp.Usage.OutputTokens)))
	lb.Add(scheme.NewPair(agent.symTotalTokens,
		scheme.Int(resp.Usage.TotalTokens)))
	lb.Add(scheme.NewPair(agent.symCachedTokens,
		scheme.Int(resp.Usage.InputTokensDetails.CachedTokens)))
	lb.Add(scheme.NewPair(agent.symReasoningTokens,
		scheme.Int(resp.Usage.OutputTokensDetails.ReasoningTokens)))
	result.Add(scheme.NewPair(agent.symUsage, lb.B()))

	return result.B(), nil
}

func (agent *Agent) scmSetContextSize(scm *scheme.Scheme, args []scheme.Value) (
	scheme.Value, error) {
	size, ok := args[0].(scheme.Int)
	if !ok {
		return nil, fmt.Errorf("invalid context size: %v", args[0])
	}
	agent.contextSize = TokenCount(size)

	return nil, nil
}

func jsonToAssoc(input string) (scheme.Value, error) {
	args := make(map[string]any)
	err := json.Unmarshal([]byte(input), &args)
	if err != nil {
		return nil, err
	}

	return mapToValue(args)
}

func mapToValue(m map[string]any) (scheme.Value, error) {
	var lb scheme.ListBuilder

	for key, value := range m {
		var sv scheme.Value
		switch v := value.(type) {
		case string:
			sv = scheme.String(v)
		default:
			return nil, fmt.Errorf("unsupported value %v[%T]", v, v)
		}
		lb.AddPair(scheme.NewPair(scheme.String(key), sv))
	}
	return lb.B(), nil
}

var agentTools = []Tool{
	{
		Type: "function",
		Name: "scheme_eval",
		Description: `Evaluate Scheme source code 'src'.
The source code evaluated in R6RS compatible Scheme environment and
its result is returned as the tool result.

On successful call, the result is a JSON object in format:

{
    "ok":true,
    "result":"<result value of the Scheme evaluation>"
}

On failure, the result is a JSON object in format:

{
    "ok":false,
    "error":{
        "category":"<error category>",
        "message":"<error message>",
        "location":{
            "source":"<scheme source name>",
            "line":line,
            "column":column
        }
    }
}
`,
		Strict: true,
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"src": map[string]any{
					"type": "string",
				},
			},
			"required":             []string{"src"},
			"additionalProperties": false,
		},
	},
}
