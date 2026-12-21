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
)

type APIRequest struct {
	Model              string `json:"model"`
	Instructions       string `json:"instructions,omitempty"`
	Input              any    `json:"input"`
	Tools              []Tool `json:"tools,omitempty"`
	PreviousResponseID string `json:"previous_response_id,omitempty"`
}

type Message struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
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

func (agent *Agent) Request(ctx context.Context, req APIRequest) (
	*APIResponse, error) {

	data, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost,
		agent.model.URL, bytes.NewReader(data),
	)
	if err != nil {
		return nil, err
	}

	httpReq.Header.Set("Authorization", "Bearer "+agent.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := agent.client.Do(httpReq)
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
