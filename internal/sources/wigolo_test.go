package sources_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/TrebuchetDynamics/research-forge/internal/sources"
)

func wigoloPapers(t *testing.T, reply sources.WebResponse, limit int) sources.SourceConnector {
	t.Helper()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body map[string]any
		want := map[string]any{"query": "wind maps", "category": "papers", "read": 0.0, "search_depth": "balanced", "max_results": float64(limit)}
		if r.Method != "POST" || r.RequestURI != "/v1/search" || json.NewDecoder(r.Body).Decode(&body) != nil || !reflect.DeepEqual(body, want) {
			t.Errorf("unexpected request: %v", body)
		}
		if reply.Status == "failed" {
			w.WriteHeader(http.StatusBadGateway)
		}
		json.NewEncoder(w).Encode(reply)
	}))
	t.Cleanup(func() {
		server.Close()
		if calls.Load() != 1 {
			t.Errorf("got %d requests, want one", calls.Load())
		}
	})
	t.Setenv("RFORGE_WIGOLO_URL", server.URL)
	t.Setenv("RFORGE_WIGOLO_TOKEN", "")
	return sources.NewWigoloPaperConnector(sources.NewWigoloFromEnv())
}

func TestWigoloPaperProjection(t *testing.T) {
	hits := []sources.WebHit{
		{Title: "Coastal wind", URL: "https://DOI.org/10.4321/Coast.A?ref=web", Snippet: "Open access"},
		{Title: "Inland wind", URL: "https://arxiv.org/abs/2411.01234v12", Snippet: "An alleged abstract"},
		{Title: "Mirror", URL: "https://doi.org.example/10.4321/fake"},
		{Title: "Broken", URL: "https://arxiv.org/abs/2411.0123vX"},
		{Title: "Blog", URL: "https://example.org/blog", Snippet: "10.4321/blog"},
	}
	c := wigoloPapers(t, sources.WebResponse{Status: "ok", Results: hits}, 20)
	for _, q := range []sources.SourceQuery{{Terms: "wind maps", PageCursor: "next"}, {Terms: "wind maps", Filters: map[string]string{"year": "2024"}}} {
		if _, err := sources.RunSearch(t.Context(), c, q); err == nil || err.Error() != "Wigolo does not support filters or cursors" {
			t.Fatalf("unsupported query: %v", err)
		}
	}
	run, err := sources.RunSearch(t.Context(), c, sources.SourceQuery{Terms: "wind maps", Limit: 25})
	want := sources.WigoloDiagnostics{Status: "ok", EffectiveLimit: 20, Discarded: 3}
	if err != nil || run.Connector != "wigolo" || run.Response.Wigolo == nil || *run.Response.Wigolo != want {
		t.Fatalf("run: %+v %v", run, err)
	}
	papers, err := sources.PaperRecords(run.Response)
	if err != nil || len(papers) != 2 || papers[0].Identifiers.DOI != "10.4321/coast.a" || papers[1].Identifiers.ArXivID != "2411.01234" {
		t.Fatalf("papers: %+v %v", papers, err)
	}
	for i, p := range papers {
		if p.Title != hits[i].Title || p.Abstract != "" || p.OpenAccess || len(p.SourceRefs) != 1 || !reflect.DeepEqual(p.URLs, []string{hits[i].URL}) {
			t.Fatalf("paper: %+v", p)
		}
		ref := p.SourceRefs[0]
		if ref.Source != "wigolo" || ref.Metadata["url"] != hits[i].URL || ref.Metadata["status"] != "ok" {
			t.Errorf("ref: %+v", ref)
		}
	}
}

func TestWigoloPaperZeroRecords(t *testing.T) {
	bad := []sources.WebHit{{Title: " ", URL: "https://doi.org/10.1234/a"}}
	for _, u := range []string{"https://doi.org/10.123/a", "https://doi.org/10.1234567890/a", "https://doi.org/10.1234/", "https://doi.org/10.1234/a%20b", "https://doi.org/x/10.1234/a", "https://arxiv.org.example/abs/2401.1234", "https://arxiv.org/abs/2401.1234/pdf", "https://arxiv.org/abs/2401.123456", "https://arxiv.org/abs/2401.123", "https://user@doi.org/10.1234/a"} {
		bad = append(bad, sources.WebHit{Title: "Not eligible", URL: u})
	}
	for _, tc := range []struct {
		reply   sources.WebResponse
		wantErr string
	}{
		{sources.WebResponse{Status: "partial", Reason: "some_engines_failed", Results: bad}, ""},
		{sources.WebResponse{Status: "empty", Reason: "no_results", Results: []sources.WebHit{}}, ""},
		{sources.WebResponse{Status: "failed", Reason: "all_engines_failed"}, "Wigolo HTTP error"},
		{sources.WebResponse{Status: "unknown"}, sources.ErrMalformedWebResponse.Error()},
	} {
		t.Run(tc.reply.Status, func(t *testing.T) {
			c := wigoloPapers(t, tc.reply, 12)
			run, err := sources.RunSearch(t.Context(), c, sources.SourceQuery{Terms: "wind maps", Limit: 12})
			if tc.wantErr != "" {
				if err == nil || err.Error() != tc.wantErr {
					t.Fatalf("error: %v", err)
				}
				return
			}
			want := sources.WigoloDiagnostics{Status: tc.reply.Status, Reason: tc.reply.Reason, EffectiveLimit: 12, Discarded: len(tc.reply.Results)}
			if err != nil || len(run.Response.Records) != 0 || run.Response.Wigolo == nil || *run.Response.Wigolo != want {
				t.Fatalf("response: %+v %v", run.Response, err)
			}
		})
	}
}
