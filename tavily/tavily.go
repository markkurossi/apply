//
// Copyright (c) 2027 Markku Rossi
//
// All rights reserved.
//

package tavily

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
)

const (
	SearchURL = "https://api.tavily.com/search"
)

type SearchReq struct {
	Query                    string   `json:"query"`
	SearchDepth              string   `json:"omitempty,search_depth"`
	ChunksPerSource          int      `json:"omitempty,chunks_per_source"`
	MaxResults               int      `json:"omitempty,max_results"`
	Topic                    string   `json:"omitempty,topic"`
	TimeRange                string   `json:"omitempty,time_range"`
	StartDate                string   `json:"omitempty,start_date"`
	EndDate                  string   `json:"omitempty,end_date"`
	IncludePublishedDate     bool     `json:"omitempty,include_published_date"`
	FilterByPublishedDate    bool     `json:"omitempty,filter_by_published_date"`
	MaxAgeHours              int      `json:"omitempty,max_age_hours"`
	IncludeAnswer            any      `json:"omitempty,include_answer"`
	IncludeRawContent        any      `json:"omitempty,include_raw_content"`
	IncludeImages            bool     `json:"omitempty,include_images"`
	IncludeImageDescriptions bool     `json:"omitempty,include_image_descriptions"`
	IncludeFavicon           bool     `json:"omitempty,include_favicon"`
	IncludeDomains           []string `json:"omitempty,include_domains"`
	ExcludeDomains           []string `json:"omitempty,exclude_domains"`
	IncludeDomainsMode       string   `json:"omitempty,include_domains_mode"`
	Country                  string   `json:"omitempty,country"`
	Language                 string   `json:"omitempty,language"`
	FilterByLanguage         bool     `json:"omitempty,filter_by_language"`
	AutoParameters           bool     `json:"omitempty,auto_parameters"`
	ExactMatch               bool     `json:"omitempty,exact_match"`
	IncludeUsage             bool     `json:"omitempty,include_usage"`
	SafeSearch               bool     `json:"omitempty,safe_search"`
}

type SearchResp struct {
	Query          string         `json:"query"`
	Answer         string         `json:"answer"`
	Images         []Image        `json:"images"`
	Results        []Result       `json:"results"`
	ResponseTime   float64        `json:"response_time"`
	AutoParameters AutoParameters `json:"auto_parameters"`
	Usage          Usage          `json:"usage"`
	RequestID      string         `json:"request_id"`
}

type Image struct {
	URL         string `json:"url"`
	Description string `json:"description"`
}

type Result struct {
	Title         string  `json:"title"`
	URL           string  `json:"url"`
	Content       string  `json:"content"`
	Score         float64 `json:"score"`
	RawContent    string  `json:"raw_content"`
	PublishedDate string  `json:"published_date"`
	Favicon       string  `json:"favicon"`
	Images        []Image `json:"images"`
	ID            string  `json:"id"`
}

type AutoParameters struct {
	Topic       string `json:"topic"`
	SearchDepth string `json:"search_depth"`
}

type Usage struct {
	Credits int `json:"credits"`
}

func Search(apiKey string) {
	searchReq := &SearchReq{
		Query:              "who is Leo Messi?",
		IncludeDomainsMode: "prefer", // default: "restrict"

		// These are the defaults and could be excluded?
		SearchDepth:     "basic",
		ChunksPerSource: 3,
		MaxResults:      10,
		Topic:           "general",
	}
	data, err := json.Marshal(searchReq)
	if err != nil {
		log.Fatal(err)
	}
	req, _ := http.NewRequest("POST", SearchURL, bytes.NewReader(data))

	req.Header.Add("Authorization", "Bearer "+apiKey)
	req.Header.Add("Content-Type", "application/json")

	res, _ := http.DefaultClient.Do(req)

	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)

	fmt.Println(string(body))
}
