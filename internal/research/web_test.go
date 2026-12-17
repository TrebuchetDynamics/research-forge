package research

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/TrebuchetDynamics/research-forge/internal/sources"
)

type fakeWeb struct {
	reply sources.WebResponse
	got   sources.WebQuery
}

func (f *fakeWeb) Search(_ context.Context, q sources.WebQuery) (sources.WebResponse, error) {
	f.got = q
	return f.reply, nil
}

func TestWigoloSearch(t *testing.T) {
	score := 0.0
	hits := []sources.WebHit{{Title: "First", URL: "https://rank.test/z", Snippet: "untrusted", RelevanceScore: &score}, {Title: "Second", URL: "http://rank.test/a"}}
	q := sources.WebQuery{Query: "  solar cells  "}
	f := &fakeWeb{}
	s := Service{Web: f}
	for _, tc := range []struct {
		status, reason string
		hits           []sources.WebHit
		code           string
	}{
		{"ok", "", hits, ""},
		{"partial", "some_engines_failed", hits, ""},
		{"empty", "no_results", []sources.WebHit{}, ""},
		{"failed", "all_engines_failed", nil, "wigolo_engine_failed"},
		{"unexpected", "", hits, "wigolo_malformed_response"},
		{"empty", "no_results", hits, "wigolo_malformed_response"},
		{"ok", "", nil, "wigolo_malformed_response"},
		{"partial", "some_engines_failed", nil, "wigolo_malformed_response"},
		{"partial", "", hits, "wigolo_malformed_response"},
	} {
		f.reply = sources.WebResponse{Status: tc.status, Reason: tc.reason, EnginesUsed: []string{"index"}, Results: tc.hits}
		got, err := s.WebSearch(t.Context(), q)
		if tc.code != "" {
			checkWebError(t, err, tc.code)
			continue
		}
		if err != nil || got.Provider != "wigolo" || got.Query != q.Query || got.Limit != 5 || f.got != (sources.WebQuery{Query: q.Query, Limit: 5, Category: "general"}) || !reflect.DeepEqual(got.WebResponse, f.reply) {
			t.Fatalf("%s: %+v %+v %v", tc.status, got, f.got, err)
		}
	}
	for _, hit := range []sources.WebHit{{Title: " ", URL: "https://rank.test"}, {Title: "x", URL: "file:///tmp"}, {Title: "x", URL: "https://user@rank.test"}, {Title: "x", URL: "http://:80"}} {
		f.reply = sources.WebResponse{Status: "ok", Results: []sources.WebHit{hit}}
		_, err := s.WebSearch(t.Context(), q)
		checkWebError(t, err, "wigolo_malformed_response")
	}
	t.Setenv("RFORGE_WIGOLO_URL", "")
	_, err := NewWebService().WebSearch(t.Context(), q)
	checkWebError(t, err, "wigolo_unavailable")
	for _, bad := range []sources.WebQuery{{Query: " "}, {Query: "a", Category: "news"}, {Query: "a", Limit: -1}, {Query: "a", Limit: 21}} {
		_, err := s.WebSearch(t.Context(), bad)
		checkWebError(t, err, "wigolo_invalid_input")
	}
}

func checkWebError(t *testing.T, err error, code string) {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) || e.Code != code {
		t.Fatalf("want %s, got %v", code, err)
	}
}
