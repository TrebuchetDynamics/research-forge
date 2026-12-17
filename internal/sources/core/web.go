package core

import (
	"errors"
	"strings"
)

// WebQuery carries only caller-controlled search parameters. Zero values select
// five general results; the endpoint and authentication are host settings.
type WebQuery struct {
	Query    string `json:"query"`
	Limit    int    `json:"limit"`
	Category string `json:"category"`
}

func (q WebQuery) Normalize() (WebQuery, error) {
	if q.Limit == 0 {
		q.Limit = 5
	}
	if q.Category == "" {
		q.Category = "general"
	}
	if strings.TrimSpace(q.Query) == "" || q.Limit < 1 || q.Limit > 20 || (q.Category != "general" && q.Category != "papers") {
		return WebQuery{}, errors.New("provide a nonblank query, limit 1–20 and category general or papers")
	}
	return q, nil
}

// WebHit is untrusted provider data, not a verified paper or a URL to fetch.
type WebHit struct {
	Title          string   `json:"title"`
	URL            string   `json:"url"`
	Snippet        string   `json:"snippet"`
	RelevanceScore *float64 `json:"relevance_score,omitempty"`
}

type WebResponse struct {
	Status      string   `json:"status"`
	Reason      string   `json:"reason"`
	EnginesUsed []string `json:"engines_used"`
	Results     []WebHit `json:"results"`
}

var ErrMalformedWebResponse = errors.New("malformed Wigolo search response")

// WigoloDiagnostics describes the web search even when no hit identifies a paper.
type WigoloDiagnostics struct {
	Status         string
	Reason         string
	EffectiveLimit int
	Discarded      int
}
