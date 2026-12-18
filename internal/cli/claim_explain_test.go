package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/TrebuchetDynamics/research-forge/internal/claims"
	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/parsing"
)

func TestExplainClaimTrail(t *testing.T) {
	for _, name := range []string{"primary", "boundary", "compatibility"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			project, dir := filepath.Join(root, "review"), filepath.Join(root, "research", "dust")
			server := openAlexBatchServer(nil, "drift")
			t.Setenv("RFORGE_OPENALEX_URL", server.URL)
			args := []string{"--query", "dust transport", "--sources", "openalex", "--out", dir}
			if name == "boundary" {
				args = append(args, "--query", "token=hiddenvalue")
			}
			code, out, errout := runSearchBatch(t, args...)
			server.Close()
			if code != 0 {
				t.Fatalf("batch: %s %s", out, errout)
			}
			for _, sub := range []string{"data", "parsed"} {
				if err := os.MkdirAll(filepath.Join(project, sub), 0700); err != nil {
					t.Fatal(err)
				}
			}
			c := claims.Claim{ID: "motion", SchemaVersion: "0", Text: "Motion varies."}
			var papers []library.PaperRecord
			for i, doi := range []string{"10.0000/drift", "10.0000/still"} {
				papers = append(papers, library.PaperRecord{Title: "Dust", Identifiers: library.Identifiers{DOI: doi}})
				text := []string{"moves", "stops"}[i]
				d := parsing.EnrichParsedDocumentModel(parsing.ParsedDocument{PaperID: doi, Title: "Dust", ParserName: "fixture", ParserVersion: "1", Sections: []parsing.Section{{Passages: []parsing.Passage{{ID: "p", Text: "Dust " + text + "."}}}}})
				writeJSONForCLITest(t, filepath.Join(project, "parsed", text+".json"), d)
				c.Evidence = append(c.Evidence, claims.EvidenceReference{Identifier: claims.Identifier{Scheme: "doi", Value: "https://doi.org/" + strings.ToUpper(doi)}, Relation: []claims.EvidenceRelation{"supports", "contradicts"}[i], PassageID: "p", ExactText: text, ContentHash: d.Sections[0].Passages[0].ContentHash})
			}
			writeJSONForCLITest(t, filepath.Join(project, "data/library.json"), papers)
			if name != "boundary" {
				if err := c.Approve("Rae", time.Unix(100, 0).UTC(), nil); err != nil {
					t.Fatal(err)
				}
			}
			if err := claims.Append(project, c); err != nil {
				t.Fatal(err)
			}
			writeJSONForCLITest(t, filepath.Join(project, "data/publication-notices.jsonl"), library.PublicationNotice{SchemaVersion: "1", EventID: "correction-1", OriginalDOI: "10.0000/drift", Type: "correction", EvidenceDigest: library.NoticeDigest([]byte("update"))})
			explain := func(extra ...string) string {
				t.Helper()
				before := snapshotRefreshArtifacts(t, root)
				args := append([]string{"--project", project, "claim", "explain", "--id", "motion"}, extra...)
				var b, plain bytes.Buffer
				if code := Execute(append(args, "--json"), &b, &b); code != 0 {
					t.Fatalf("exit %d: %s", code, &b)
				}
				var response struct{ Data any }
				var text any
				if Execute(args, &plain, &plain) != 0 || json.Unmarshal(b.Bytes(), &response) != nil || json.Unmarshal(plain.Bytes(), &text) != nil || !reflect.DeepEqual(response.Data, text) {
					t.Fatalf("text %s vs %s", &plain, &b)
				}
				if !reflect.DeepEqual(before, snapshotRefreshArtifacts(t, root)) {
					t.Fatal("explain modified files")
				}
				for _, s := range []string{"hiddenvalue", "Dust moves", "exactText"} {
					if strings.Contains(b.String(), s) {
						t.Fatal(b.String())
					}
				}
				return b.String()
			}
			require := func(out string, values ...string) {
				t.Helper()
				for _, v := range values {
					if !strings.Contains(out, v) {
						t.Fatalf("missing %s: %s", v, out)
					}
				}
			}
			switch name {
			case "primary":
				require(explain("--research-dir", filepath.Dir(dir)), `"relation":"supports"`, `"relation":"contradicts"`, `"paperId":"10.0000/drift"`, `"paperId":"10.0000/still"`, `"method":"exact","start":5,"end":10`, `"offsets":{"start":12,"end":17`, `"parserName":"fixture"`, `"batch":"dust"`, `"job_id":`, `"rawSha256":`, `"result":1`, `"query":"dust transport"`, `"provenance_level":"engine_verified"`, `"run_id":`, `"reason":"correction"`, `"eventId":"correction-1"`, `"reviewer":"Rae"`, `"reviewCurrent":false`)
			case "boundary":
				if out := explain(); strings.Contains(out, "dust transport") || strings.Contains(out, `"query"`) {
					t.Fatal(out)
				}
				out := explain("--research-dir", dir)
				require(out, `"query":"[redacted]"`, `"discoveryGap":`, `"humanApproval":null`)
				if strings.Count(out, `"source":"openalex"`) != 2 || strings.Count(out, `"candidates":[{`) != 1 {
					t.Fatal(out)
				}
				// A valid but uncommitted extra result must not create a path.
				path := filepath.Join(dir, "results.jsonl")
				data := readFileForCLITest(t, path) + `{"Identifiers":{"DOI":"10.0000/still"}}` + "\n"
				if err := os.WriteFile(path, []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
				out = explain("--research-dir", dir)
				if strings.Count(out, `"source":"openalex"`) != 2 || strings.Count(out, `"candidates":[{`) != 1 || strings.Contains(out, "engine_verified") {
					t.Fatal(out)
				}
			case "compatibility":
				path := filepath.Join(project, "parsed/moves.json")
				if err := os.WriteFile(path, []byte(strings.ReplaceAll(readFileForCLITest(t, path), "Dust moves", "Dust stays")), 0600); err != nil {
					t.Fatal(err)
				}
				require(explain("--research-dir", dir), "hash_mismatch", "content_changed", "engine_verified")
				paths, err := filepath.Glob(filepath.Join(dir, "provenance/runs/*.json"))
				if err != nil || len(paths) != 1 {
					t.Fatal(paths, err)
				}
				if err := os.Remove(paths[0]); err != nil {
					t.Fatal(err)
				}
				writeJSONForCLITest(t, paths[0], map[string]string{"provenance_level": "engine_verified"})
				out := explain("--research-dir", dir)
				require(out, "unverified", "restore", "receipt")
				if strings.Contains(out, "engine_verified") {
					t.Fatal(out)
				}
			}
		})
	}
}
