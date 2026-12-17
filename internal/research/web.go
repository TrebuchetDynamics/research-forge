package research

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/TrebuchetDynamics/research-forge/internal/sources"
)

type WebConnector interface {
	Search(context.Context, sources.WebQuery) (sources.WebResponse, error)
}

// NewWebService configures the same optional local provider for any host adapter.
func NewWebService() Service {
	if client := sources.NewWigoloFromEnv(); client != nil {
		return Service{Web: client}
	}
	return Service{}
}

type WebSearchResult struct {
	Provider string `json:"provider"`
	Query    string `json:"query"`
	Limit    int    `json:"limit"`
	sources.WebResponse
}

func (s Service) WebSearch(ctx context.Context, q sources.WebQuery) (WebSearchResult, error) {
	q, err := q.Normalize()
	if err != nil {
		return WebSearchResult{}, invalid("wigolo_invalid_input", err.Error())
	}
	if s.Web == nil {
		return WebSearchResult{}, failure("wigolo_unavailable", errors.New("set RFORGE_WIGOLO_URL to an HTTP loopback IP and port"))
	}
	reply, err := s.Web.Search(ctx, q)
	if errors.Is(err, sources.ErrMalformedWebResponse) {
		return WebSearchResult{}, failure("wigolo_malformed_response", sources.ErrMalformedWebResponse)
	}
	if err != nil || reply.Status == "failed" {
		cause := ctx.Err()
		if cause == nil {
			cause = errors.New("Wigolo search failed")
		}
		return WebSearchResult{}, failure("wigolo_engine_failed", cause)
	}
	if !validWebResponse(reply, q.Limit) {
		return WebSearchResult{}, failure("wigolo_malformed_response", sources.ErrMalformedWebResponse)
	}
	return WebSearchResult{Provider: "wigolo", Query: q.Query, Limit: q.Limit, WebResponse: reply}, nil
}

func validWebResponse(r sources.WebResponse, limit int) bool {
	if r.Status == "empty" {
		return r.Reason == "no_results" && r.Results != nil && len(r.Results) == 0
	}
	if !(r.Status == "ok" && r.Reason == "" || r.Status == "partial" && r.Reason == "some_engines_failed") {
		return false
	}
	if len(r.Results) == 0 || len(r.Results) > limit {
		return false
	}
	for _, hit := range r.Results {
		u, err := url.Parse(hit.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || strings.TrimSpace(hit.Title) == "" {
			return false
		}
	}
	return true
}
