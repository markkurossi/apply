//
// Copyright (c) 2026 Markku Rossi
//
// All rights reserved.
//

package main

import (
	"fmt"
	"strconv"
)

type ModelInfo struct {
	Name            string
	URL             string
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

// Explicit context:
//
//	{
//	  "model": "mistral-small-4-0-26-03",
//	  "input": [
//	    {
//	      "role": "user",
//	      "content": "Hi! My name is Alex and I am building a FastAPI backend in Python."
//	    },
//	    {
//	      "role": "assistant",
//	      "content": "Nice to meet you, Alex! How can I help with your FastAPI backend?"
//	    },
//	    {
//	      "role": "user",
//	      "content": "What is my name and what stack am I using?"
//	    }
//	  ]
//	}

var models = []ModelInfo{
	{
		Name:            "gpt-6.2-astra",
		URL:             "https://api.openai.com/v1/responses",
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
		URL:             "https://api.openai.com/v1/responses",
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
	{
		Name:          "mistral-small-4-0-26-03",
		URL:           "https://api.mistral.ai/v1/responses",
		ContextWindow: 256_000,
		Cost: Cost{
			Input:  0.150,
			Output: 0.600,
		},
	},
	{
		Name:          "mistral-large-4-0",
		URL:           "https://api.mistral.ai/v1/responses",
		ContextWindow: 1_000_000,
		Cost: Cost{
			Input:       0.700,
			CachedInput: 0.070,
			Output:      2.100,
		},
	},
	{
		Name:          "ministral-3-14b-25-12",
		URL:           "https://api.mistral.ai/v1/responses",
		ContextWindow: 256_000,
		Cost: Cost{
			Input:  0.200,
			Output: 0.200,
		},
	},
	{
		Name:            "mistral-5-nano",
		URL:             "https://api.mistral.ai/v1/responses",
		ContextWindow:   1_000_000,
		MaxInputTokens:  1_000_000,
		MaxOutputTokens: 256_000,
		Cost: Cost{
			Input:       0.1050,
			CachedInput: 0.0125,
			Output:      0.3000,
		},
	},
}
