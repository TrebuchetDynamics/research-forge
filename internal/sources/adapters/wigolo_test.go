package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TrebuchetDynamics/research-forge/internal/sources/core"
)

func TestWigoloHTTP(t *testing.T) {
	if wigoloHTTP.Transport.(*http.Transport).Proxy != nil || wigoloHTTP.Timeout != 30*time.Second {
		t.Fatal("expected direct transport and 30s deadline")
	}
	q := core.WebQuery{Query: "rain gauges", Limit: 2, Category: "papers"}
	token := t.Name()
	t.Setenv("RFORGE_WIGOLO_TOKEN", token)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "POST" || r.RequestURI != "/v1/search" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("unexpected request or auth")
		}
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil || !reflect.DeepEqual(body, map[string]any{"query": q.Query, "category": "papers", "max_results": 2.0, "read": 0.0, "search_depth": "balanced"}) {
			t.Error("unexpected request body")
		}
		fmt.Fprint(w, `{"status":"ok","engines_used":["index"],"results":[{"title":"Gauge","url":"https://gauge.test","snippet":"abc","relevance_score":0.7}],"answer":"ignored"}`)
	}))
	defer server.Close()
	for _, endpoint := range []string{"", "https://127.0.0.1:80", "http://localhost:3333", "http://192.0.2.1:80", "http://127.0.0.1", "http://[::1]:0", "http://127.0.0.1:65536", strings.Replace(server.URL, "//", "//user@", 1), server.URL + "/extra", server.URL + "?", server.URL + "#"} {
		t.Setenv("RFORGE_WIGOLO_URL", endpoint)
		if NewWigoloFromEnv() != nil {
			t.Errorf("accepted %q", endpoint)
		}
	}
	t.Setenv("RFORGE_WIGOLO_URL", server.URL)
	c := NewWigoloFromEnv()
	if _, err := c.Search(t.Context(), core.WebQuery{Query: " "}); err == nil || calls.Load() != 0 {
		t.Fatal("blank query")
	}
	got, err := c.Search(t.Context(), q)
	if err != nil || calls.Load() != 1 || got.Status != "ok" || len(got.Results) != 1 || got.Results[0].Snippet != "abc" || got.Results[0].RelevanceScore == nil || *got.Results[0].RelevanceScore != 0.7 {
		t.Fatalf("%+v %v", got, err)
	}
	t.Setenv("RFORGE_WIGOLO_TOKEN", "")
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"redirect", 307, "private"},
		{"engine", 502, "private"},
		{"busy", 429, "private"},
		{"json", 200, "private"},
		{"oversize", 200, `{"status":"empty","results":[]}` + strings.Repeat(" ", 2<<20)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var n atomic.Int32
			bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n.Add(1)
				if r.Header.Get("Authorization") != "" {
					t.Error("auth leaked")
				}
				w.Header().Set("Location", server.URL)
				w.Header().Set("X-Private", token)
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer bad.Close()
			t.Setenv("RFORGE_WIGOLO_URL", bad.URL)
			_, err := NewWigoloFromEnv().Search(t.Context(), q)
			if err == nil || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), token) || n.Load() != 1 || calls.Load() != 1 {
				t.Fatal("unsafe failure or unexpected call count")
			}
		})
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { cancel() }))
	defer slow.Close()
	t.Setenv("RFORGE_WIGOLO_URL", slow.URL)
	if _, err := NewWigoloFromEnv().Search(ctx, q); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}
