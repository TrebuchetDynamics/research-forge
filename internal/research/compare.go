package research

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/TrebuchetDynamics/research-forge/internal/library"
)

type CompareOptions struct {
	Dirs, Labels []string
	Out          string
}
type ComparisonPaper struct {
	Title string   `json:"title"`
	ID    string   `json:"id"`
	In    []string `json:"in"`
}
type CompareResult struct {
	Labels   []string          `json:"labels"`
	Papers   []ComparisonPaper `json:"papers"`
	Total    int               `json:"total"`
	Markdown string            `json:"-"`
}

// Shadow only Paper.Identifiers so the other report fields retain strict decoding.
type comparisonRecord struct {
	Paper
	Identifiers library.Identifiers `json:"identifiers"`
}

// DOI and arXiv keep their original display, but never share a key space.
func comparisonID(ids library.Identifiers) (key, display string) {
	if doi := strings.TrimSpace(ids.DOI); doi != "" {
		return "doi:" + ids.Normalized().DOI, doi
	}
	if arxiv := strings.TrimSpace(ids.ArXivID); arxiv != "" {
		return "arxiv:" + arxiv, arxiv
	}
	if doi := library.NoticeDOI(ids.CrossrefID); doi != "" {
		return "doi:" + doi, doi
	}
	key = TypedIdentifier(ids)
	return key, key
}

// TypedIdentifier returns the first scholarly key for records without a DOI or arXiv ID.
func TypedIdentifier(ids library.Identifiers) string {
	normalized := ids.Normalized()
	for _, id := range []struct{ prefix, value string }{
		{"pmid:", normalized.PMID},
		{"pmcid:", normalized.PMCID},
		{"openalex:", normalized.OpenAlexID},
		{"semantic_scholar:", normalized.SemanticScholarID},
		{"ads_bibcode:", normalized.ADSBibcode},
		{"crossref:", strings.TrimSpace(ids.CrossrefID)},
	} {
		if id.value != "" {
			return id.prefix + id.value
		}
	}
	return ""
}

// Compare builds the identifier-indexed union and overlap of search sessions.
func (s Service) Compare(opts CompareOptions) (CompareResult, error) {
	dirs, labels, outFile := opts.Dirs, opts.Labels, opts.Out
	if len(dirs) < 2 {
		return CompareResult{}, invalid("usage", "at least two search directories are required")
	}
	if len(labels) == 0 {
		labels = make([]string, len(dirs))
		for i, d := range dirs {
			labels[i] = filepath.Base(d)
		}
	}
	if len(labels) != len(dirs) {
		return CompareResult{}, invalid("label_count_mismatch", fmt.Sprintf("got %d labels for %d dirs", len(labels), len(dirs)))
	}

	seenLabels := make(map[string]struct{}, len(labels))
	for _, label := range labels {
		if _, exists := seenLabels[label]; exists {
			return CompareResult{}, invalid("duplicate_labels", fmt.Sprintf("duplicate comparison label %q; use --labels with distinct labels for each directory", label))
		}
		seenLabels[label] = struct{}{}
	}

	type compareRow struct {
		Key, Title, ID string
		Matches        []bool
		Abstract       bool
	}
	union := map[string]*compareRow{}
	counts := make([]int, len(dirs))
	for i, d := range dirs {
		resultsPath := filepath.Join(d, "results-deduped.jsonl")
		data, err := os.ReadFile(resultsPath)
		if err != nil {
			return CompareResult{}, failure(fmt.Sprintf("compare_read_%d_failed", i), err)
		}
		papers, err := decodeTitledResults[comparisonRecord](data, resultsPath)
		if err != nil {
			return CompareResult{}, failure(fmt.Sprintf("compare_read_%d_failed", i), err)
		}
		counts[i] = len(papers)
		for _, p := range papers {
			key, id := comparisonID(p.Identifiers)
			if key == "" {
				continue
			}
			r := union[key]
			if r == nil {
				r = &compareRow{Key: key, Title: p.Title, ID: id, Matches: make([]bool, len(dirs))}
				union[key] = r
			}
			r.Matches[i] = true
			r.Abstract = r.Abstract || p.Abstract != ""
		}
	}

	rows := make([]*compareRow, 0, len(union))
	for _, row := range union {
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool {
		ci, cj := countTrue(rows[i].Matches), countTrue(rows[j].Matches)
		if ci != cj {
			return ci > cj
		}
		if rows[i].Title == rows[j].Title {
			return rows[i].Key < rows[j].Key
		}
		return rows[i].Title < rows[j].Title
	})

	// Build markdown output
	var sb strings.Builder
	sb.WriteString("# Comparison\n\n")
	for i, d := range dirs {
		fmt.Fprintf(&sb, "- **%s:** `%s` (%d papers)\n", labels[i], d, counts[i])
	}
	sb.WriteString("\n")

	// Overlap table
	sb.WriteString("## Paper Overlap\n\n| # | Title |")
	for _, l := range labels {
		fmt.Fprintf(&sb, " %s |", l)
	}
	sb.WriteString(" ID | Abs |\n")
	sb.WriteString("|---|------|")
	for range labels {
		sb.WriteString("-----|")
	}
	sb.WriteString("-----|-----|\n")

	if len(rows) == 0 {
		sb.WriteString("| | _No overlapping identifiers_ |")
		for range labels {
			sb.WriteString(" |")
		}
		sb.WriteString(" | |\n")
	} else {
		for i, r := range rows {
			absSym := ""
			if r.Abstract {
				absSym = "✓"
			}
			fmt.Fprintf(&sb, "| %d | %s |", i+1, r.Title)
			for _, m := range r.Matches {
				sym := " "
				if m {
					sym = "✓"
				}
				fmt.Fprintf(&sb, " %s |", sym)
			}
			fmt.Fprintf(&sb, " %s | %s |\n", r.ID, absSym)
		}
	}
	sb.WriteString("\n")

	// Summary
	sb.WriteString("## Summary\n\n")
	totalOverlap := 0
	for _, r := range rows {
		if countTrue(r.Matches) == len(dirs) {
			totalOverlap++
		}
	}
	uniqueOnly := 0
	for _, r := range rows {
		if countTrue(r.Matches) == 1 {
			uniqueOnly++
		}
	}
	fmt.Fprintf(&sb, "- **Total unique papers across all dirs:** %d\n", len(rows))
	fmt.Fprintf(&sb, "- **In all directories:** %d\n", totalOverlap)
	fmt.Fprintf(&sb, "- **Unique to one directory:** %d\n", uniqueOnly)
	for i := range dirs {
		shared := 0
		for _, r := range rows {
			if r.Matches[i] && countTrue(r.Matches) > 1 {
				shared++
			}
		}
		onlyIn := 0
		for _, r := range rows {
			if countTrue(r.Matches) == 1 && r.Matches[i] {
				onlyIn++
			}
		}
		fmt.Fprintf(&sb, "- **%s:** %d papers (%d shared, %d unique)\n", labels[i], counts[i], shared, onlyIn)
	}

	// Gap analysis
	sb.WriteString("\n## Gaps\n\n")
	for i := range dirs {
		var missingTitle []string
		for _, r := range rows {
			if !r.Matches[i] {
				missingTitle = append(missingTitle, r.Title)
				if len(missingTitle) >= 5 {
					break
				}
			}
		}
		if len(missingTitle) > 0 {
			fmt.Fprintf(&sb, "- **%s missing** from %s: ", missingTitle[0], labels[i])
			if len(missingTitle) > 1 {
				fmt.Fprintf(&sb, " (+ %d more)", len(missingTitle)-1)
			}
			sb.WriteString("\n")
		}
	}
	sb.WriteString("\n")

	result := sb.String()

	if outFile != "" {
		if err := os.MkdirAll(filepath.Dir(outFile), 0o755); err != nil {
			return CompareResult{}, failure("compare_write_failed", err)
		}
		if err := os.WriteFile(outFile, []byte(result), 0o644); err != nil {
			return CompareResult{}, failure("compare_write_failed", err)
		}
	}

	items := make([]ComparisonPaper, len(rows))
	for i, r := range rows {
		in := []string{}
		for j, m := range r.Matches {
			if m {
				in = append(in, labels[j])
			}
		}
		items[i] = ComparisonPaper{Title: r.Title, ID: r.ID, In: in}
	}
	return CompareResult{Labels: labels, Papers: items, Total: len(items), Markdown: result}, nil
}
func countTrue(vals []bool) int {
	n := 0
	for _, v := range vals {
		if v {
			n++
		}
	}
	return n
}

// ReadPaperResults reads deduped paper results from a search dir.
func ReadPaperResults(searchDir string) ([]Paper, error) {
	var papers []Paper
	data, err := os.ReadFile(filepath.Join(searchDir, "results-deduped.jsonl"))
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var p Paper
		if err := json.Unmarshal([]byte(line), &p); err == nil && p.Title != "" {
			papers = append(papers, p)
		}
	}
	return papers, nil
}
