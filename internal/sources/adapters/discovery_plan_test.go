package adapters

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/TrebuchetDynamics/research-forge/internal/protocol"
	"github.com/TrebuchetDynamics/research-forge/internal/sources/core"
	"github.com/TrebuchetDynamics/research-forge/internal/sources/transport"
)

func TestDiscoveryPlanRequests(t *testing.T) {
	plan, err := protocol.CompileDiscoveryPlan("Rain?", []protocol.SearchConcept{
		{ID: "a", Term: "rain", Expansions: []protocol.QueryExpansionSuggestion{{
			ID: "x", SuggestedTerm: "wet weather", ReviewerApproved: true,
			SourceTextLinks: []protocol.SourceTextLink{{ID: "s", Text: "wet weather"}},
		}}},
		{ID: "b", Term: "city"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range plan.Rows {
		t.Run(row.Source, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				key := map[string]string{"arxiv": "search_query", "pubmed": "term", "openalex": "search"}[row.Source]
				if key == "" {
					key = "query"
				}
				got := r.URL.Query().Get(key)
				reply := `{}`
				switch row.Source {
				case "arxiv":
					reply = `<feed/>`
				case "wigolo":
					var body struct{ Query, Category string }
					if json.NewDecoder(r.Body).Decode(&body) != nil || body.Category != "papers" {
						t.Error("expected papers POST")
					}
					got = body.Query
					reply = `{"status":"empty","reason":"no_results","results":[]}`
				}
				if got != row.Query {
					t.Errorf("%s: wire %q != preview %q", key, got, row.Query)
				}
				fmt.Fprint(w, reply)
			}))
			defer server.Close()
			t.Setenv("RFORGE_WIGOLO_URL", server.URL)
			t.Setenv("RFORGE_WIGOLO_TOKEN", "")
			client := transport.NewHTTPClient(transport.HTTPClientOptions{BaseURL: server.URL, Timeout: time.Second})
			for _, c := range []core.SourceConnector{
				NewOpenAlexConnector(client), NewCrossrefConnector(client), NewPubMedConnector(client),
				NewEuropePMCConnector(client), NewArXivConnector(client), NewSemanticScholarConnector(client),
				NewWigoloPaperConnector(NewWigoloFromEnv()),
			} {
				if c.Name() == row.Source {
					if _, err := c.Search(t.Context(), core.SourceQuery{Terms: row.Query, Limit: 1}); err != nil {
						t.Fatal(err)
					}
					return
				}
			}
			t.Fatal("no matching connector")
		})
	}
}
