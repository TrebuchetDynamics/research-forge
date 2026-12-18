package knowledge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TrebuchetDynamics/research-forge/internal/analysis"
	"github.com/TrebuchetDynamics/research-forge/internal/evidence"
	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/parsing"
	"github.com/TrebuchetDynamics/research-forge/internal/provenance"
	"github.com/TrebuchetDynamics/research-forge/internal/report"
	"github.com/TrebuchetDynamics/research-forge/internal/screening"
)

func TestBuildProjectKnowledgeGraphMergesSpineArtifacts(t *testing.T) {
	input := ProjectGraphInput{
		LibraryRecords:   []library.PaperRecord{{Title: "Catalyst review", Identifiers: library.Identifiers{DOI: "10.1000/cat"}, SourceRefs: []library.SourceRef{{Source: "zotero", Metadata: map[string]string{"collections": "Hydrogen", "tags": "HER; catalysts", "concepts": "photocatalysis"}}}}},
		CitationEdges:    []CitationEdge{{Source: "10.1000/cat", Target: "10.1000/ref"}},
		ParsedDocuments:  []parsing.ParsedDocument{{PaperID: "10.1000/cat", References: []parsing.Reference{{Title: "Reference paper", DOI: "10.1000/ref"}}}},
		EvidenceItems:    []evidence.EvidenceItem{{PaperID: "10.1000/cat", SchemaName: "outcomes", Values: map[string]string{"outcome": "efficiency"}, Support: evidence.Support{Kind: evidence.SupportPassage, Ref: "p1"}, Status: evidence.StatusAccepted}},
		ScreeningEvents:  []screening.DecisionEvent{{PaperID: "10.1000/cat", Stage: screening.StageTitleAbstract, Decision: screening.DecisionInclude, Reviewer: "r1"}},
		AnalysisRuns:     []analysis.AnalysisRun{{ID: "run1", InputRows: []analysis.InputRow{{PaperID: "10.1000/cat", EffectSize: 0.5}}}},
		ReportTrace:      report.CitationEvidenceTraceView{Claims: []report.ClaimTraceView{{ClaimID: "claim1", PaperID: "10.1000/cat", ClaimText: "Catalysts improve efficiency"}}},
		ProvenanceEvents: []provenance.Event{{ID: "evt1", Action: "source.plan.approved", Target: "10.1000/cat"}},
	}
	graph := BuildProjectKnowledgeGraph(input)
	for _, id := range []string{"paper:10.1000/cat", "collection:Hydrogen", "tag:HER", "concept:photocatalysis", "citation:10.1000/cat->10.1000/ref", "reference:10.1000/cat:0", "evidence:10.1000/cat:0", "screening:10.1000/cat:title_abstract:0", "analysis:run1", "claim:claim1", "provenance:evt1"} {
		if !graph.HasNode(id) {
			t.Fatalf("missing node %s; nodes=%#v", id, graph.Nodes)
		}
	}
	if !graph.HasEdge("paper:10.1000/cat", "tag:HER", "tagged_with") || !graph.HasEdge("claim:claim1", "evidence:10.1000/cat:0", "supported_by") || !graph.HasEdge("analysis:run1", "paper:10.1000/cat", "analyzes") {
		t.Fatalf("missing merged edges: %#v", graph.Edges)
	}
	result := QueryProjectKnowledgeGraph(graph, "catalysts")
	if len(result.Nodes) == 0 || !result.HasNode("tag:catalysts") {
		t.Fatalf("query did not find catalysts tag: %#v", result)
	}
}

func TestBuildProjectKnowledgeGraphFromProjectReadsLocalArtifacts(t *testing.T) {
	project := t.TempDir()
	writeJSON(t, filepath.Join(project, "data", "library.json"), []library.PaperRecord{{Title: "Catalyst review", Identifiers: library.Identifiers{DOI: "10.1000/cat"}, SourceRefs: []library.SourceRef{{Source: "zotero", Metadata: map[string]string{"tags": "catalysts"}}}}})
	writeJSON(t, filepath.Join(project, "data", "citation-graph.json"), map[string]any{"nodes": []map[string]string{{"id": "10.1000/cat"}, {"id": "10.1000/ref"}}, "edges": []map[string]string{{"source": "10.1000/cat", "target": "10.1000/ref"}}})
	writeJSON(t, filepath.Join(project, "parsed", "cat.json"), parsing.ParsedDocument{PaperID: "10.1000/cat", References: []parsing.Reference{{Title: "Reference paper", DOI: "10.1000/ref"}}})
	writeJSON(t, filepath.Join(project, "data", "evidence.items.json"), []evidence.EvidenceItem{{PaperID: "10.1000/cat", SchemaName: "outcomes", Status: evidence.StatusAccepted}})
	writeJSON(t, filepath.Join(project, "data", "screening.events.json"), []screening.DecisionEvent{{PaperID: "10.1000/cat", Stage: screening.StageTitleAbstract, Decision: screening.DecisionInclude}})
	writeJSON(t, filepath.Join(project, "analysis", "run1-run.json"), analysis.AnalysisRun{ID: "run1", InputRows: []analysis.InputRow{{PaperID: "10.1000/cat", EffectSize: 1}}})
	writeJSON(t, filepath.Join(project, "data", "claim-trace.json"), report.CitationEvidenceTraceView{Claims: []report.ClaimTraceView{{ClaimID: "claim1", PaperID: "10.1000/cat", ClaimText: "claim"}}})
	if err := provenance.Append(project, provenance.Event{SchemaVersion: "1", ID: "evt1", Timestamp: "2026-01-01T00:00:00Z", Actor: "tester", Action: "forge.state.transition", Target: "10.1000/cat", Inputs: map[string]any{}, Outputs: map[string]any{}, Warnings: []string{}}); err != nil {
		t.Fatalf("provenance: %v", err)
	}
	graph, err := BuildProjectKnowledgeGraphFromProject(project)
	if err != nil {
		t.Fatalf("BuildProjectKnowledgeGraphFromProject: %v", err)
	}
	for _, id := range []string{"paper:10.1000/cat", "tag:catalysts", "reference:10.1000/cat:0", "evidence:10.1000/cat:0", "screening:10.1000/cat:title_abstract:0", "analysis:run1", "claim:claim1", "provenance:evt1"} {
		if !graph.HasNode(id) {
			t.Fatalf("missing %s", id)
		}
	}
}

func TestLoadProjectKnowledgeGraphFromProjectPrefersGeneratedArtifact(t *testing.T) {
	project := t.TempDir()
	writeJSON(t, filepath.Join(project, "data", "library.json"), []library.PaperRecord{{Title: "Raw", Identifiers: library.Identifiers{DOI: "10.1000/raw"}}})
	writeJSON(t, filepath.Join(project, "data", "knowledge-graph.json"), ProjectKnowledgeGraph{SchemaVersion: "1", Nodes: []KnowledgeNode{{ID: "paper:generated", Kind: "paper", Label: "Generated"}}})
	graph, err := LoadProjectKnowledgeGraphFromProject(project)
	if err != nil {
		t.Fatalf("LoadProjectKnowledgeGraphFromProject: %v", err)
	}
	if !graph.HasNode("paper:generated") || graph.HasNode("paper:10.1000/raw") {
		t.Fatalf("did not prefer generated artifact: %#v", graph.Nodes)
	}
}

func TestReadProjectKnowledgeGraphArtifactRejectsSymlink(t *testing.T) {
	project := t.TempDir()
	dataDir := filepath.Join(project, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatalf("create data directory: %v", err)
	}
	outsidePath := filepath.Join(t.TempDir(), "outside-knowledge-graph.json")
	writeJSON(t, outsidePath, ProjectKnowledgeGraph{
		SchemaVersion: "1",
		Nodes:         []KnowledgeNode{{ID: "external-private", Kind: "paper", Label: "External private graph"}},
	})
	artifactPath := filepath.Join(dataDir, "knowledge-graph.json")
	if err := os.Symlink(outsidePath, artifactPath); err != nil {
		t.Skipf("symlinks are unavailable: %v", err)
	}

	if graph, err := ReadProjectKnowledgeGraphArtifact(project); err == nil {
		t.Fatalf("ReadProjectKnowledgeGraphArtifact returned external graph through symlink: %#v", graph)
	}
	info, err := os.Lstat(artifactPath)
	if err != nil {
		t.Fatalf("lstat knowledge graph artifact: %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("knowledge graph read replaced the symlink: mode=%v", info.Mode())
	}
}

func writeJSON(t *testing.T, path string, value any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestKnowledgeGraphOptionalCitationInput(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		wantErr     bool
	}{
		{"absent", "", false},
		{"empty edges", `{"edges":[]}`, false},
		{"malformed", `{"edges":`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := t.TempDir()
			path := filepath.Join(project, "data", "citation-graph.json")
			if err := os.Mkdir(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if tc.input != "" {
				if err := os.WriteFile(path, []byte(tc.input), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			for name, build := range map[string]func(string) (ProjectKnowledgeGraph, error){
				"builder":  BuildProjectKnowledgeGraphFromProject,
				"fallback": LoadProjectKnowledgeGraphFromProject,
			} {
				graph, err := build(project)
				if tc.wantErr {
					if err == nil || !strings.Contains(err.Error(), path) {
						t.Errorf("%s: expected citation path error, got %v", name, err)
					}
				} else if err != nil || len(graph.Edges) != 0 {
					t.Errorf("%s: edges=%v error=%v", name, graph.Edges, err)
				}
			}
		})
	}
}

func TestKnowledgeGraphOptionalProjectInputs(t *testing.T) {
	for _, tc := range []struct {
		path, empty, legacy, valid, node string
	}{
		{path: "data/library.json", empty: "[]"},
		{path: "data/screening.events.json", empty: "[]"},
		{"data/evidence.items.json", "[]", "data/evidence.json", `[{"PaperID":"p1","Status":"accepted"}]`, "evidence:p1:0"},
		{"data/claim-trace.json", `{"claims":[]}`, "data/report-trace.json", `{"claims":[{"claimId":"c1","paperId":"p1"}]}`, "claim:c1"},
		{provenance.EventsRelativePath, "", "data/provenance.jsonl", `{"id":"evt1","target":"p1"}`, "provenance:evt1"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			project := t.TempDir()
			write := func(relative, content string) {
				t.Helper()
				path := filepath.Join(project, relative)
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			check := func(badPath, wantNode string) {
				t.Helper()
				for name, build := range map[string]func(string) (ProjectKnowledgeGraph, error){"builder": BuildProjectKnowledgeGraphFromProject, "fallback": LoadProjectKnowledgeGraphFromProject} {
					graph, err := build(project)
					switch {
					case badPath != "":
						if err == nil || !strings.Contains(err.Error(), filepath.Join(project, badPath)) {
							t.Errorf("%s: expected error naming %s, got %v", name, badPath, err)
						}
					case err != nil:
						t.Errorf("%s: %v", name, err)
					case wantNode != "" && !graph.HasNode(wantNode):
						t.Errorf("%s: missing %s in %v", name, wantNode, graph.Nodes)
					case wantNode == "" && len(graph.Nodes) != 0:
						t.Errorf("%s: unexpected nodes %v", name, graph.Nodes)
					}
				}
			}
			check("", "")
			if tc.legacy != "" {
				write(tc.legacy, `{`)
				check(tc.legacy, "")
				write(tc.legacy, tc.valid)
				check("", tc.node)
			}
			write(tc.path, tc.empty)
			check("", "")
			write(tc.path, `{`)
			check(tc.path, "")
			writeJSON(t, filepath.Join(project, "data", "knowledge-graph.json"), ProjectKnowledgeGraph{SchemaVersion: "1", Nodes: []KnowledgeNode{{ID: "paper:generated"}}})
			if graph, err := LoadProjectKnowledgeGraphFromProject(project); err != nil || !graph.HasNode("paper:generated") {
				t.Errorf("generated graph: %v, err=%v", graph, err)
			}
		})
	}
}
