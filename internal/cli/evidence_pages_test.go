package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/TrebuchetDynamics/research-forge/internal/retrieval"
)

func TestEvidenceBytePages(t *testing.T) {
	project := t.TempDir()
	hits := []retrieval.PassageResult{
		{PaperID: "atlas", SectionID: "sea", PassageID: "a", Text: strings.Repeat("潮🌊\"\\\n<>&\x00", 180), Highlights: []string{"preview"}},
		{PaperID: "atlas", SectionID: "air", PassageID: "b", Text: strings.Repeat("wind雪", 170)},
	}
	var fixture atomic.Value
	fixture.Store(hits)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rows []any
		for _, h := range fixture.Load().([]retrieval.PassageResult) {
			rows = append(rows, map[string]any{"_source": h, "payload": h})
		}
		json.NewEncoder(w).Encode(map[string]any{"hits": map[string]any{"hits": rows}, "result": rows})
	}))
	defer server.Close()
	t.Setenv("RFORGE_OPENSEARCH_URL", server.URL)
	t.Setenv("RFORGE_QDRANT_URL", server.URL)
	t.Setenv("RFORGE_EMBEDDING_URL", "")
	type page struct {
		Backend string
		Next    string `json:"next_cursor"`
		Results []struct {
			retrieval.PassageResult
			Start, End  int
			ContentHash string
		}
	}
	run := func(t *testing.T, dir, backend, query, wantErr string, flags ...string) (page, int) {
		t.Helper()
		var out bytes.Buffer
		args := []string{"--json", "--project", dir, "retrieve", "--backend", backend, "--query", query}
		code := Execute(append(args, flags...), &out, &out)
		var env struct {
			OK    bool
			Data  json.RawMessage
			Error struct{ Message string }
		}
		if err := json.Unmarshal(out.Bytes(), &env); err != nil {
			t.Fatal(err, out.String())
		}
		if wantErr != "" {
			if code == 0 || env.OK || !strings.Contains(env.Error.Message, wantErr) {
				t.Fatalf("want %s: %s", wantErr, out.String())
			}
			return page{}, 0
		}
		var p page
		if code != 0 || !env.OK || json.Unmarshal(env.Data, &p) != nil || p.Backend != backend {
			t.Fatal(out.String())
		}
		return p, len(env.Data)
	}
	t.Run("primary", func(t *testing.T) {
		legacy, size := run(t, project, "opensearch", "atlas", "")
		if len(legacy.Results) != 2 || legacy.Results[0].Text != hits[0].Text || len(legacy.Results[0].Highlights) == 0 || legacy.Results[0].ContentHash != "" {
			t.Fatal("legacy results changed")
		}
		flags := []string{"--max-bytes", "1024"}
		i, pos := 0, 0
		for n := 0; n < 64; n++ {
			p, b := run(t, project, "opensearch", "atlas", "", flags...)
			if n == 0 {
				t.Logf("compact data: unpaged %d bytes, first page %d bytes", size, b)
			}
			if b > 1024 || len(p.Results) == 0 {
				t.Fatalf("bad page: %d bytes", b)
			}
			for _, f := range p.Results {
				if i >= len(hits) {
					t.Fatal("extra passage")
				}
				h := hits[i]
				if f.PassageID != h.PassageID || f.PaperID != h.PaperID || f.SectionID != h.SectionID || f.Start != pos || f.End != pos+len(f.Text) || f.Text == "" || !strings.HasPrefix(h.Text[pos:], f.Text) || f.ContentHash != fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(h.Text))) || len(f.Highlights) != 0 {
					t.Fatalf("invalid fragment %+v", f)
				}
				pos = f.End
				if pos == len(h.Text) {
					i++
					pos = 0
				}
			}
			if p.Next == "" {
				if i != len(hits) {
					t.Fatal("early termination")
				}
				return
			}
			flags = []string{"--max-bytes", "1024", "--cursor", p.Next}
		}
		t.Fatal("did not terminate")
	})
	t.Run("boundary", func(t *testing.T) {
		defer fixture.Store(hits)
		p, _ := run(t, project, "opensearch", "atlas", "", "--max-bytes", "1024")
		if p.Next == "" {
			t.Fatal("missing cursor")
		}
		resume := []string{"--max-bytes", "1024", "--cursor", p.Next}
		run(t, project, "opensearch", "other", "cursor", resume...)
		run(t, t.TempDir(), "opensearch", "atlas", "cursor", resume...)
		run(t, project, "qdrant", "atlas", "cursor", resume...)
		run(t, project, "opensearch", "atlas", "cursor", "--cursor", p.Next)
		// Change the offset to another valid rune boundary, keeping the checksum.
		parts := strings.Split(p.Next, ".")
		parts[1] = "3"
		for _, bad := range []string{"garbage", "", p.Next + "0", strings.Join(parts, ".")} {
			run(t, project, "opensearch", "atlas", "cursor", "--max-bytes", "1024", "--cursor", bad)
		}
		for _, bad := range []string{"0", "1023", "65537"} {
			run(t, project, "opensearch", "atlas", "1024", "--max-bytes", bad)
		}
		fixture.Store([]retrieval.PassageResult{hits[1], hits[0]})
		run(t, project, "opensearch", "atlas", "cursor", resume...)
		changed := hits[0]
		changed.Text += "!"
		fixture.Store([]retrieval.PassageResult{changed, hits[1]})
		run(t, project, "opensearch", "atlas", "cursor", resume...)
		fixture.Store([]retrieval.PassageResult{{PaperID: strings.Repeat("<", 1024), Text: "x"}})
		run(t, project, "opensearch", "atlas", "metadata", "--max-bytes", "1024")
		fixture.Store([]retrieval.PassageResult{})
		empty, _ := run(t, project, "opensearch", "atlas", "", "--max-bytes", "65536")
		if empty.Next != "" || empty.Results == nil || len(empty.Results) != 0 {
			t.Fatal(empty)
		}
	})
	t.Run("compatibility", func(t *testing.T) {
		for _, backend := range []string{"sqlite", "opensearch", "qdrant", "hybrid"} {
			p, b := run(t, project, backend, "atlas", "", "--max-bytes", "1024")
			if b > 1024 || backend != "sqlite" && p.Next == "" {
				t.Fatalf("%s: %d bytes cursor %q", backend, b, p.Next)
			}
		}
	})
}
