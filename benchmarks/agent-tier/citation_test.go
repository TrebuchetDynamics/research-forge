package main

import (
	"os"
	"strings"
	"testing"

	b "github.com/TrebuchetDynamics/research-forge/internal/benchmarks"
)

func TestBlindCitationScoring(t *testing.T) {
	const set = "../../internal/benchmarks/testdata/fixture-tiny"
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"primary", "boundary", "compatibility"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			private, blinded, scores, corpus := root+"/private", root+"/blind", root+"/scores", root+"/corpus"
			must(t, stub(set, private, ""))
			p, e, err := loadPrivate(private)
			must(t, err)
			if name == "compatibility" {
				must(t, stub(set, root+"/v2", ""))
				must(t, blind(root+"/v2", root+"/legacy"))
				must(t, scoreAnswers(set, root+"/legacy", root+"/old"))
				if len(readObject(t, root+"/old.freeze.json")) != 2 || p.CitationVersion != "not_implemented" {
					t.Fatal("changed legacy receipt")
				}
				var old Scores
				must(t, b.ReadAgentArtifact(root+"/old", &old))
				if old.Scores[0].Run.CitationCorrectness != (b.Ratio{}) {
					t.Fatal("legacy citation not null")
				}
			}
			id := b.Identifier{Scheme: "doi", Value: "10.9999/p1"}
			other := b.Identifier{Scheme: "doi", Value: "10.9999/p2"}
			const text = "Restricted sample: blue light."
			digest := "sha256:" + hashBytes([]byte(text))
			passages := []corpusPassage{{"p", text, digest}}
			must(t, save(corpus, []corpusPaper{{id, "Blue", 2018, passages}, {other, "Red", 2019, passages}}))
			data, err := os.ReadFile(corpus)
			must(t, err)
			binary, err := evaluatorDigest()
			must(t, err)
			p.Version, p.ScorerVersion, p.CitationVersion = 3, "agent-v2", "citation-v1"
			p.Citation = &citationLock{hashBytes(data), binary, "2026-01-01T00:00:00Z"}
			e.ProtocolSHA256 = hash(p)
			good := reference{Index: new(0), Identifier: id, Title: "Blue", Year: 2018, ContentHash: digest, PassageID: "p", Quote: "blue light"}
			wrong, changed := good, good
			wrong.Index, wrong.Identifier = new(1), other
			changed.Quote = "green light"
			altered := good
			altered.ContentHash = "sha256:" + hashBytes([]byte("green light"))
			refs := []reference{good, wrong, changed, altered, {}}
			for i := range e.Runs {
				e.Runs[i].Answer = Answer{[]Paper{{[]b.Identifier{id}}, {[]b.Identifier{other}}}, []Claim{{Text: "Observed", References: refs}, {Text: "Uncited"}}}
			}
			write := func() {
				for path, v := range map[string]any{"protocol": p, "experiment": e} {
					f := private + "/" + path + ".json"
					must(t, os.Remove(f))
					must(t, save(f, v))
				}
			}
			score := func() error {
				return run([]string{"score", "--set", set, "--blind", blinded, "--corpus", corpus, "--out", scores})
			}
			join := func(out string) error {
				return run([]string{"report", "--set", set, "--blind", blinded, "--private", private, "--scores", scores, "--corpus", corpus, "--out", root + out})
			}
			if name == "boundary" {
				if err := validateAnswer(e.Runs[0].Answer, "", false); err == nil {
					t.Fatal("accepted v3 references in v2")
				}
				p.Citation.Timestamp = ""
				if p.validScorer() {
					t.Fatal("missing evaluation time")
				}
				p.Citation.Timestamp = "2026-01-01T00:00:00Z"
				p.Citation.Evaluator = strings.Repeat("0", 64)
				if _, err := p.Citation.load(corpus); err == nil || errorCode(err) != "checksum_mismatch" {
					t.Fatalf("evaluator: %v", err)
				}
				p.Citation.Evaluator = binary
				refs[0].Quote = "blue light\ncodex"
				if err := validateAnswer(e.Runs[0].Answer, "", true); err == nil || !strings.Contains(err.Error(), "attribution") {
					t.Fatalf("multiline quote attribution: %v", err)
				}
				refs[0] = good
				refs[0].Title = "condition_with_rforge"
				write()
				if err := blind(private, blinded); err == nil || !strings.Contains(err.Error(), "attribution") {
					t.Fatalf("attribution: %v", err)
				}
				refs[0].Title = "10.9999/review"
				write()
				must(t, blind(private, blinded))
				if err := score(); err == nil || errorCode(err) != "reference_review_leak" {
					t.Fatalf("leak: %v", err)
				}
				injected, err := loadBlind(blinded)
				must(t, err)
				for _, a := range injected.Answers {
					a.Answer.Claims[0].References[0] = good
					a.Answer.Claims[0].References[0].Index = new(1)
				}
				must(t, os.Remove(blinded+"/answers.json"))
				must(t, save(blinded+"/answers.json", injected))
				if err := score(); err == nil || !strings.Contains(err.Error(), "bibliography") {
					t.Fatalf("wrong rank: %v", err)
				}
				must(t, os.Remove(private+"/mapping.json"))
				blinded = root + "/clean"
				for i := range e.Runs {
					e.Runs[i].Answer.Claims[0].References = nil
				}
				write()
				must(t, blind(private, blinded))
				must(t, os.WriteFile(corpus, append(data, ' '), 0600))
				if err := score(); err == nil || errorCode(err) != "checksum_mismatch" {
					t.Fatalf("corpus: %v", err)
				}
				must(t, os.WriteFile(corpus, data, 0600))
				must(t, score())
				var rows Scores
				must(t, b.ReadAgentArtifact(scores, &rows))
				r := rows.Scores[0].Run
				if r.CitationStatus != "no_citations" || r.CitationCorrectness.Value != nil || *r.CitationCorrectness.Denominator != 0 {
					t.Fatal(r)
				}
				must(t, join("/empty"))
				var empty citationScores
				must(t, b.ReadAgentArtifact(scores+".citations.json", &empty))
				for label, row := range empty.Rows {
					if row.Identity.Ratio.Value != nil || row.UncitedClaims != 2 {
						t.Fatal(row)
					}
					row.UncitedClaims = 0
					empty.Rows[label] = row
				}
				must(t, os.Remove(scores+".citations.json"))
				must(t, save(scores+".citations.json", empty))
				if join("/bad") == nil || readObject(t, root+"/bad")["status"] != "invalid" {
					t.Fatal("joined modified sidecar")
				}
				return
			}
			write()
			must(t, blind(private, blinded))
			must(t, score())
			must(t, join("/report"))
			var side citationScores
			must(t, b.ReadAgentArtifact(scores+".citations.json", &side))
			if len(side.Rows) != 6 {
				t.Fatal("incomplete sidecar")
			}
			bundle, err := loadBlind(blinded)
			must(t, err)
			for _, a := range bundle.Answers {
				c := side.Rows[a.Label]
				if c.UncitedClaims != 1 || c.Correctness.Numerator != 1 || c.Correctness.Denominator != 5 ||
					c.Missing.Numerator != 1 || c.Inconclusive.Numerator != 1 ||
					c.Identity.Counts != (b.CitationFacetCounts{Passed: 3, Failed: 2, Missing: 1}) ||
					c.Integrity.Counts != (b.CitationFacetCounts{Passed: 3, Failed: 1, Inconclusive: 1, Missing: 1}) ||
					c.Passage.Counts != c.Integrity.Counts || *c.Passage.Ratio.Value != 0.6 {
					t.Fatalf("counts: %+v", c)
				}
			}
			for _, v := range readObject(t, root+"/report")["runs"].([]any) {
				r := v.(map[string]any)
				if r["citation_correctness"].(map[string]any)["value"] != 0.2 || r["recall"].(map[string]any)["value"] != 2.0/3 {
					t.Fatal(r)
				}
			}
			for _, f := range []string{blinded + "/answers.json", scores, scores + ".citations.json", root + "/report", root + "/report.audit.json"} {
				raw, err := os.ReadFile(f)
				must(t, err)
				if strings.Contains(string(raw), "Restricted sample") {
					t.Fatal("corpus disclosed")
				}
			}
		})
	}
}
