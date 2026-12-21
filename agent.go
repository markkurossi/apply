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

	"github.com/markkurossi/scheme"
	"github.com/markkurossi/scheme/types"
)

func (agent *Agent) InitScheme() error {
	params := scheme.Params{}
	scm, err := scheme.NewWithParams(params)
	if err != nil {
		return err
	}
	env := scm.InteractionEnv()

	agent.symID = env.Intern("id")
	agent.symMessage = env.Intern("message")
	agent.symFunctionCall = env.Intern("function-call")

	err = env.DefineBuiltin(scheme.Builtin{
		Name: "llm-call",
		Args: []string{
			"input<pair<symbol,?>",
			"previous-response-id<string>",
		},
		Return: types.Any,
		Native: agent.scmLLMCall,
		Doc: scheme.Scmdoc{
			Name: "llm-call",
			Type: "procedure",
			Doc:  `Make a call to the LLM API with <inputs> and <previous-response-id>`,
		},
	})
	if err != nil {
		return err
	}

	v, err := scm.EvalFile("agent.scm")
	if err != nil {
		return err
	}
	fmt.Printf("agent.scm \u21D2 %v\n", v)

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
		Tools:              schemeTools,
	}

	if scheme.IsSymbol(inputs[0], "message") {
		var msgs []Message
		if len(prevID) == 0 {
			msgs = append(msgs, Message{
				Role:    "developer",
				Content: systemPrompt,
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
		for i := 1; i < len(inputs); i++ {
			pair, ok := inputs[i].(scheme.Pair)
			if !ok {
				return nil, fmt.Errorf("invalid tool result: %v", inputs[i])
			}
			callID, ok := pair.Car().(scheme.String)
			if !ok {
				return nil, fmt.Errorf("invalid call ID: %v", pair.Car())
			}
			result, ok := pair.Cdr().(scheme.String)
			if !ok {
				return nil, fmt.Errorf("invalid call result: %v", pair.Cdr())
			}
			outputs = append(outputs, ToolOutput{
				Type:   "function_call_output",
				CallID: string(callID),
				Output: string(result),
			})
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
			var cb scheme.ListBuilder
			for _, content := range item.Content {
				cb.AddPair(scheme.NewPair(
					scheme.String(content.Type),
					scheme.String(content.Text)))
			}
			result.Add(scheme.NewPair(agent.symMessage, cb.B()))

		case "function_call":
			var cb scheme.ListBuilder

			args, err := jsonToAssoc(item.Arguments)
			if err != nil {
				return nil, err
			}
			cb.Add(scheme.String(item.Name), scheme.String(item.CallID), args)

			result.Add(scheme.NewPair(agent.symFunctionCall, cb.B()))
		}
	}

	return result.B(), nil
}

func jsonToAssoc(input string) (scheme.Value, error) {
	args := make(map[string]any)
	err := json.Unmarshal([]byte(input), &args)
	if err != nil {
		return nil, err
	}
	fmt.Printf("args: %v\n", args)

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

var schemeTools = []Tool{
	{
		Type: "function",
		Name: "scheme_eval",
		Description: `Evaluate Scheme source code 'src'.
The source code evaluated in R6RS compatible Scheme environment and
its result is returned as the tool result. The result can be:
 - result: result of the successful Scheme code evaluation
 - error: Scheme error message.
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
