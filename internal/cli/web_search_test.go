package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/TrebuchetDynamics/research-forge/internal/research"
)

func TestWigoloCLISearch(t *testing.T) {
	const hits = `"engines_used":["beacon"],"results":[{"title":"Zenith","url":"https://zenith.test"},{"title":"Arc","url":"https://arc.test"}]}`
	const ok = `{"status":"ok",` + hits
	const partial = `{"status":"partial","reason":"some_engines_failed",` + hits
	const empty = `{"status":"empty","reason":"no_results","results":[]}`
	const ranked = "Zenith\thttps://zenith.test\nArc\thttps://arc.test\n"
	t.Setenv("RFORGE_WIGOLO_TOKEN", "")
	academic := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/works" || r.URL.Query().Get("search") != "solar" {
			t.Errorf("unexpected scholarly request %s", r.URL)
		}
		fmt.Fprint(w, `{"results":[{"id":"https://openalex.org/W321","title":"Solar paper"}]}`)
	}))
	defer academic.Close()
	t.Setenv("RFORGE_OPENALEX_URL", academic.URL)
	for _, tc := range []struct {
		name          string
		args          []string
		config, reply string
		limit, exit   int
		want          string
	}{
		{"implicit", []string{"--query", "solar cells"}, "", ok, 5, 0, "ok"},
		{"explicit", []string{"web", "--query", "solar cells"}, "", ok, 5, 0, "ok"},
		{"max", []string{"--limit", "20", "--query", "solar cells"}, "", partial, 20, 0, "partial"},
		{"min", []string{"web", "--query", "solar cells", "--limit", "1"}, "", empty, 1, 0, "empty"},
		{"partial text", []string{"--query", "solar cells"}, "", partial, 5, 0, ranked},
		{"control characters text", []string{"web", "--query", "solar cells"}, "", strings.Replace(ok, "Zenith", `Zenith\nGrid\u001b[2J`, 1), 5, 0, "Zenith Grid [2J\thttps://zenith.test\n"},
		{"empty text", []string{"web", "--query", "solar cells"}, "", empty, 5, 0, "No web results"},
		{"offline", []string{"--query", "solar cells"}, "offline", "", 0, 1, "wigolo_engine_failed"},
		{"unconfigured", []string{"--query", "solar"}, "unset", "", 0, 2, "usage"},
		{"setup", []string{"web", "--query", "solar"}, "unset", "", 0, 1, "wigolo_unavailable"},
		{"invalid URL", []string{"--query", "solar"}, "invalid", "", 0, 1, "wigolo_unavailable"},
		{"named text", []string{"--source", "openalex", "--query", "solar"}, "", "", 0, 0, "Solar paper"},
		{"blank source", []string{"--source", "", "--query", "solar"}, "", "", 0, 2, "usage"},
		{"filter", []string{"--query", "solar", "--filter", "is_oa:true"}, "", "", 0, 2, "usage"},
		{"unknown", []string{"web", "--query", "solar", "--category", "papers"}, "", "", 0, 2, "usage"},
		{"duplicate", []string{"--query", "solar", "--query", "wind"}, "", "", 0, 2, "usage"},
		{"missing value", []string{"--query", "--source"}, "", "", 0, 2, "usage"},
		{"zero", []string{"--query", "solar", "--limit", "0"}, "", "", 0, 2, "usage"},
		{"too many", []string{"web", "--query", "solar", "--limit", "21"}, "", "", 0, 2, "wigolo_invalid_input"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				var body map[string]any
				want := map[string]any{"query": "solar cells", "category": "general", "max_results": float64(tc.limit), "read": 0.0, "search_depth": "balanced"}
				if r.Method != "POST" || r.RequestURI != "/v1/search" || json.NewDecoder(r.Body).Decode(&body) != nil || !reflect.DeepEqual(body, want) {
					t.Errorf("unexpected request %s %s %v", r.Method, r.RequestURI, body)
				}
				fmt.Fprint(w, tc.reply)
			}))
			defer server.Close()
			endpoint := server.URL
			switch tc.config {
			case "unset":
				endpoint = ""
			case "invalid":
				endpoint += "/extra"
			case "offline":
				server.Close()
			}
			t.Setenv("RFORGE_WIGOLO_URL", endpoint)
			args := append([]string{"search"}, tc.args...)
			text := strings.HasSuffix(tc.name, " text")
			if !text {
				args = append([]string{"--json"}, args...)
			}
			var out, stderr bytes.Buffer
			code := Execute(args, &out, &stderr)
			wantCalls := int32(0)
			if tc.reply != "" {
				wantCalls = 1
			}
			if code != tc.exit || calls.Load() != wantCalls {
				t.Fatalf("exit=%d calls=%d stdout=%s stderr=%s", code, calls.Load(), out.String(), stderr.String())
			}
			if text {
				if !strings.Contains(out.String(), tc.want) || (tc.reply == partial && !strings.Contains(stderr.String(), "warning")) {
					t.Fatalf("stdout=%s stderr=%s", out.String(), stderr.String())
				}
				return
			}
			var got struct {
				OK    bool
				Data  research.WebSearchResult
				Error struct{ Code, Message string }
			}
			if json.Unmarshal(out.Bytes(), &got) != nil || got.OK != (code == 0) || stderr.Len() != 0 {
				t.Fatalf("%s %s", out.String(), stderr.String())
			}
			if code != 0 {
				if got.Error.Code != tc.want || (tc.want == "wigolo_unavailable" && !strings.Contains(got.Error.Message, "RFORGE_WIGOLO_URL")) {
					t.Fatal(out.String())
				}
				return
			}
			want := research.WebSearchResult{Provider: "wigolo", Query: "solar cells", Limit: tc.limit}
			if err := json.Unmarshal([]byte(tc.reply), &want.WebResponse); err != nil || !reflect.DeepEqual(got.Data, want) {
				t.Fatal(out.String())
			}
		})
	}
}
