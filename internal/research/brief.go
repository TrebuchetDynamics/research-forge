package research

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/TrebuchetDynamics/research-forge/internal/search"
	"github.com/TrebuchetDynamics/research-forge/internal/sources"
)

// Paper is a search-result record used by briefs and comparisons.
type Paper struct {
	Title       string   `json:"title"`
	Year        int      `json:"year"`
	Venue       string   `json:"venue"`
	Abstract    string   `json:"abstract"`
	OpenAccess  bool     `json:"openAccess"`
	Source      string   `json:"source"`
	URLs        []string `json:"urls"`
	Identifiers struct {
		DOI     string `json:"DOI"`
		ArXivID string `json:"ArXivID"`
	} `json:"identifiers"`
}

type searchManifest struct {
	published    bool
	StopReason   sources.StopReason `json:"stop_reason"`
	RequestsUsed *int               `json:"requests_used"`
	papers       []Paper
	Queries      []string `json:"queries"`
	Sources      []string `json:"sources"`
	Results      *int     `json:"results"`
	Deduped      *int     `json:"deduped"`
	Failures     int      `json:"failures"`
	CreatedAt    string   `json:"createdAt"`
}

type BriefOptions struct{ SearchDir, Out string }
type BriefResult struct {
	Summary      RunSummary `json:"summary"`
	Topic        string     `json:"topic"`
	Queries      []string   `json:"queries"`
	Sources      []string   `json:"sources"`
	TotalRecords int        `json:"totalRecords"`
	Deduped      int        `json:"deduped"`
	Failures     int        `json:"failures"`
	BriefSize    int        `json:"briefSize"`
	Out          string     `json:"out"`
	Papers       []Paper    `json:"-"`
	Markdown     string     `json:"-"`
}

// Brief builds and optionally persists a compact summary of one search session.
func (s Service) Brief(opts BriefOptions) (BriefResult, error) {
	searchDir, outFile := opts.SearchDir, opts.Out
	var manifest searchManifest
	manifestErr := manifest.read(searchDir)
	// During the first sweep only the incremental checkpoint is published.
	// Never overwrite a saved report if a required aggregate cannot be read.
	if manifestErr != nil && (outFile != "" || manifest.published || !errors.Is(manifestErr, os.ErrNotExist)) {
		return BriefResult{}, manifestErr
	}
	summary, err := s.runSummary(searchDir, nil, &manifest)
	if err != nil {
		return BriefResult{}, failure("brief_checkpoint_read_failed", err)
	}
	if manifestErr != nil && summary.Completed == nil {
		return BriefResult{}, manifestErr
	}
	for i, q := range manifest.Queries {
		manifest.Queries[i] = safeText(q)
	}
	for i, src := range manifest.Sources {
		manifest.Sources[i] = safeText(src)
	}
	papers := manifest.papers
	if summary.Failed != nil {
		manifest.Failures = *summary.Failed
	}
	total, deduped := 0, 0
	if summary.Records != nil {
		total = *summary.Records
	}
	if summary.Deduped != nil {
		deduped = *summary.Deduped
	}
	topic := ""
	if len(manifest.Queries) > 0 {
		topic = manifest.Queries[0]
	}

	// Build the brief
	var sb strings.Builder
	if topic != "" {
		fmt.Fprintf(&sb, "# Research Brief: %s", topic)
		if others := len(manifest.Queries) - 1; others == 1 {
			sb.WriteString(" (+1 other query)")
		} else if others > 1 {
			fmt.Fprintf(&sb, " (+%d other queries)", others)
		}
		sb.WriteString("\n\n")
	} else {
		sb.WriteString("# Research Brief\n\n")
	}

	sb.WriteString("## Summary\n\n")
	fmt.Fprintf(&sb, "- **Queries:** %d\n", len(manifest.Queries))
	fmt.Fprintf(&sb, "- **Sources:** %s\n", strings.Join(manifest.Sources, ", "))
	fmt.Fprintf(&sb, "\n%s\n", summary)
	if manifest.CreatedAt != "" {
		date := manifest.CreatedAt
		if len(date) > 10 {
			date = date[:10]
		}
		fmt.Fprintf(&sb, "- **Searched:** %s\n", date)
	}
	sb.WriteString("\n")

	if len(manifest.Queries) > 1 {
		sb.WriteString("## Queries\n\n")
		for _, q := range manifest.Queries {
			fmt.Fprintf(&sb, "- `%s`\n", q)
		}
		sb.WriteString("\n")
	}

	if ranked, ok := rankedBriefPapers(searchDir); ok {
		papers = ranked
		sb.WriteString("## Top Ranked Papers\n\n")
	} else {
		sb.WriteString("## Most Recent Papers\n\n")
		fmt.Fprintf(&sb, "To rank papers, run `rforge search rank-results --dir %s`.\n\n", searchDir)
		sort.Slice(papers, func(i, j int) bool {
			if papers[i].Year != papers[j].Year {
				return papers[i].Year > papers[j].Year
			}
			return papers[i].Title < papers[j].Title
		})
	}
	sb.WriteString("| # | Title | Year | Venue | OA |\n")
	sb.WriteString("|---|-------|------|-------|----|\n")
	if len(papers) == 0 {
		sb.WriteString("| | _No deduplicated records found_ | | | |\n")
	} else {
		limit := 25
		if len(papers) < limit {
			limit = len(papers)
		}
		for i, p := range papers[:limit] {
			oa := ""
			if p.OpenAccess {
				oa = "🔓"
			}
			title := safeText(p.Title)
			if p.Identifiers.DOI != "" && !sensitive(p.Identifiers.DOI) {
				title = fmt.Sprintf("[%s](https://doi.org/%s)", title, p.Identifiers.DOI)
			} else if p.Identifiers.ArXivID != "" && !sensitive(p.Identifiers.ArXivID) {
				title = fmt.Sprintf("[%s](https://arxiv.org/abs/%s)", title, p.Identifiers.ArXivID)
			}
			yearStr := ""
			if p.Year > 0 {
				yearStr = fmt.Sprintf("%d", p.Year)
			}
			fmt.Fprintf(&sb, "| %d | %s | %s | %s | %s |\n", i+1, title, yearStr, safeText(p.Venue), oa)
		}
	}
	sb.WriteString("\n")

	sb.WriteString("## Gaps & Limitations\n\n")
	sb.WriteString("- **Selected sources:** ")
	if len(manifest.Sources) > 0 {
		sb.WriteString(strings.Join(manifest.Sources, ", "))
	} else {
		sb.WriteString("none listed")
	}
	sb.WriteString("\n")
	if surplus := total - deduped; surplus > 0 {
		fmt.Fprintf(&sb, "- **Deduplication removed** %d duplicate records\n", surplus)
	}
	sb.WriteString("- Title/abstract screening has not been applied\n")
	sb.WriteString("- Full-text review and human inclusion/exclusion decisions are required before drawing conclusions\n\n")

	if summary.Coverage == "complete" {
		sb.WriteString("## Next Steps\n\n```sh\n")
		fmt.Fprintf(&sb, "# Screen records before PDF acquisition\nrforge screen queue --dir %s --out %s/queue.csv\n\n", searchDir, searchDir)
		fmt.Fprintf(&sb, "# Fetch open-access PDFs for included papers (run AFTER screening)\nrforge oa fetch --dir %s\n\n", searchDir)
		fmt.Fprintf(&sb, "# Generate numbered bibliography\nrforge citations build --research-dir %s\n```\n", filepath.Dir(searchDir))
	}
	brief := sb.String()

	if outFile != "" {
		if err := os.MkdirAll(filepath.Dir(outFile), 0o755); err != nil {
			return BriefResult{}, failure("brief_write_failed", err)
		}
		if err := os.WriteFile(outFile, []byte(brief), 0o644); err != nil {
			return BriefResult{}, failure("brief_write_failed", err)
		}
	}

	return BriefResult{
		Topic: topic, Queries: manifest.Queries, Sources: manifest.Sources,
		Summary: summary, TotalRecords: total, Deduped: deduped, Failures: manifest.Failures,
		BriefSize: len(brief), Out: outFile, Papers: papers, Markdown: brief,
	}, nil
}

// Saved group indexes address results.jsonl, not the deduplicated snapshot.
func rankedBriefPapers(dir string) ([]Paper, bool) {
	data, err := os.ReadFile(filepath.Join(dir, search.RankedResultsFile))
	var ranking search.RankedDiscovery
	if err != nil || json.Unmarshal(data, &ranking) != nil || ranking.Groups == nil {
		return nil, false
	}
	raw, err := os.ReadFile(filepath.Join(dir, "results.jsonl"))
	if err != nil || ranking.Checksums["results.jsonl"] != fmt.Sprintf("%x", sha256.Sum256(raw)) {
		return nil, false
	}
	var rows [][]byte
	for line := range bytes.SplitSeq(raw, []byte("\n")) {
		if len(bytes.TrimSpace(line)) > 0 {
			rows = append(rows, line)
		}
	}
	papers := make([]Paper, 0, len(ranking.Groups))
	for _, group := range ranking.Groups {
		if len(group.RecordIndexes) == 0 {
			return nil, false
		}
		// The ranker uses the first record as the group's representative.
		index := group.RecordIndexes[0]
		var paper Paper
		if index < 0 || index >= len(rows) || json.Unmarshal(rows[index], &paper) != nil || !paper.hasTitle() {
			return nil, false
		}
		papers = append(papers, paper)
	}
	return papers, true
}

func (m *searchManifest) read(dir string) error {
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return failure("brief_manifest_read_failed", err)
	}
	m.published = true
	if err := json.Unmarshal(data, m); err != nil {
		return failure("brief_manifest_parse_failed", err)
	}
	path := filepath.Join(dir, "results-deduped.jsonl")
	rows, err := os.ReadFile(path)
	if err != nil {
		return failure("brief_results_read_failed", err)
	}
	m.papers, err = decodeReportResults(rows, path)
	if err != nil {
		return failure("brief_results_parse_failed", err)
	}
	return nil
}
