package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/TrebuchetDynamics/research-forge/internal/filetxn"
	"github.com/TrebuchetDynamics/research-forge/internal/provenance"
	"github.com/TrebuchetDynamics/research-forge/internal/research"
	"github.com/TrebuchetDynamics/research-forge/internal/sources"
)

// executeHistory dispatches subcommands of the history top-level command.
func executeHistory(args []string, stdout, stderr io.Writer, opts globalOptions) int {
	if len(args) == 0 || args[0] != "search" {
		return writeError(stdout, stderr, opts, 2, "usage", "usage: rforge history search <term> --research-dir <dir> [--limit N] [--out <file>]")
	}
	return executeSessionSearch(args[1:], stdout, stderr, opts)
}

// executeSessionSearch searches across all research directories for matching papers.
func executeSessionSearch(args []string, stdout, stderr io.Writer, opts globalOptions) int {
	researchDir := ""
	term := ""
	outFile := ""
	limit := 20

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--research-dir":
			if i+1 < len(args) {
				researchDir = args[i+1]
				i++
			}
		case "--out":
			if i+1 < len(args) {
				outFile = args[i+1]
				i++
			}
		case "--limit":
			if i+1 < len(args) {
				if v, err := fmt.Sscanf(args[i+1], "%d", &limit); err == nil {
					_ = v
				}
				i++
			}
		case "--term":
			if i+1 < len(args) {
				term = args[i+1]
				i++
			}
		default:
			if term == "" && !strings.HasPrefix(args[i], "-") {
				term = args[i]
			}
		}
	}
	if researchDir == "" {
		return writeError(stdout, stderr, opts, 2, "usage", "usage: rforge history search <term> --research-dir <dir> [--limit N] [--out <file>]")
	}
	if term == "" {
		return writeError(stdout, stderr, opts, 2, "missing_term", "search term is required")
	}
	result, err := researchService().History(research.HistoryOptions{ResearchDir: researchDir, Term: term, Limit: limit, Out: outFile})
	if err != nil {
		return writeResearchError(stdout, stderr, opts, err)
	}
	if opts.JSON {
		return writeJSON(stdout, 0, result)
	}
	results := result.Results

	if len(results) == 0 {
		fmt.Fprintf(stdout, "no results for %q in %s\n", term, researchDir)
		return 0
	}
	fmt.Fprintf(stdout, "Found %d result(s) for %q\n\n", len(results), term)
	fmt.Fprintf(stdout, "%-3s %-5s %-20s %s\n", "#", "Year", "Topic", "Title")
	fmt.Fprintln(stdout, strings.Repeat("-", 80))
	for i, r := range results {
		yr := ""
		if r.Year > 0 {
			yr = fmt.Sprintf("%d", r.Year)
		}
		fmt.Fprintf(stdout, "%-3d %-5s %-20s %s\n", i+1, yr, truncateString(r.Topic, 18), r.Title)
		if r.DOI != "" || r.ArXivID != "" {
			id := r.DOI
			if id == "" {
				id = "arXiv:" + r.ArXivID
			}
			fmt.Fprintf(stdout, "      %-5s %-20s %s\n", "", "", id)
		}
	}
	return 0
}

func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-1] + "…"
}

const replicateUsage = `rforge replicate <doi|arxiv-id> [--out <plan.md>] [--record-out <record.json>] [--depth quick|standard|comprehensive]
  rforge replicate --input <v1.json> [--out <plan.md>] [--record-out <record.json>]`

func executeReplicate(args []string, stdout, stderr io.Writer, opts globalOptions) int {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprintln(stdout, `Generate a per-result replication plan. --input checks local evidence offline.
--json includes the v1 record with the plan summary; --record-out saves just v1.

Usage:
  `+replicateUsage+`

Examples:
  rforge replicate 10.1136/bmj.n160 --out replan.md
  rforge replicate --input results.json --record-out checks.json`)
		return 0
	}
	usage := func() int { return writeError(stdout, stderr, opts, 2, "usage", "usage: "+replicateUsage) }
	id := args[0]
	if id != "--input" {
		if strings.HasPrefix(id, "-") || strings.TrimSpace(id) == "" {
			return usage()
		}
		args = args[1:]
	}
	flags := map[string]string{}
	for len(args) > 0 {
		if len(args) < 2 || strings.HasPrefix(args[1], "-") || strings.TrimSpace(args[1]) == "" || flags[args[0]] != "" {
			return usage()
		}
		switch args[0] {
		case "--input":
			if id != "--input" {
				return usage()
			}
		case "--out", "--record-out", "--depth":
		default:
			return usage()
		}
		flags[args[0]] = args[1]
		args = args[2:]
	}
	outFile, recordFile := flags["--out"], flags["--record-out"]
	var resolution sources.PaperResolution
	var record research.Replication
	var inputs, codeRepos []string
	var err error
	if input := flags["--input"]; input != "" {
		record, inputs, err = research.ReadReplication(input)
		if err != nil {
			return writeError(stdout, stderr, opts, 2, "replicate_input_invalid", err.Error())
		}
		resolution.Paper.Title = record.PaperID
		for _, result := range record.Results {
			for _, q := range result.Requirements {
				if repo, ok := q.Value.(string); ok && q.Field == "repository" {
					codeRepos = append(codeRepos, repo)
				}
			}
		}
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		resolution, err = sources.ResolvePaper(ctx, sources.NewHTTPClient(sources.HTTPClientOptions{}), id)
		if err != nil {
			return writeError(stdout, stderr, opts, 1, "replicate_resolve_failed", fmt.Sprintf("resolve paper: %v", err))
		}
		if !resolution.Resolved {
			return writeError(stdout, stderr, opts, 1, "replicate_unresolved", fmt.Sprintf("could not resolve %q", id))
		}
		codeRepos = metadataRepositories(resolution)
		record = research.MetadataReplication(id, resolution.OA != nil && resolution.OA.IsOA, codeRepos)
	}
	plan := replicationPlan(resolution, record, codeRepos)
	var outputs []filetxn.Output
	if outFile != "" {
		outputs = append(outputs, filetxn.Output{Path: outFile, Data: []byte(plan), Mode: 0644})
	}
	if recordFile != "" {
		data, err := json.MarshalIndent(record, "", "  ")
		if err != nil {
			return writeError(stdout, stderr, opts, 1, "replicate_write_failed", err.Error())
		}
		outputs = append(outputs, filetxn.Output{Path: recordFile, Data: append(data, '\n'), Mode: 0644})
	}
	if err := prepareReplicationOutputs(inputs, outputs, opts.Project); err != nil {
		return writeError(stdout, stderr, opts, 1, "replicate_write_failed", err.Error())
	}
	failure := "replicate_write_failed"
	err = filetxn.ReplaceAllThen(outputs, func() error {
		if opts.Project == "" {
			return nil
		}
		failure = "provenance_append_failed"
		return recordCLICommand(opts.Project, "replicate", opts, map[string]any{"exitCode": 0})
	})
	if err != nil {
		return writeError(stdout, stderr, opts, 1, failure, err.Error())
	}
	if opts.JSON {
		p := resolution.Paper
		if outFile != "" {
			outFile = filepath.Base(outFile)
		}
		return writeJSON(stdout, 0, map[string]any{
			"paper":    map[string]any{"title": p.Title, "doi": p.Identifiers.DOI, "arxiv": p.Identifiers.ArXivID},
			"oa":       record.OA,
			"code":     codeRepos,
			"planLen":  len(plan),
			"out":      outFile,
			"version":  record.Version,
			"paper_id": record.PaperID,
			"results":  record.Results,
		})
	}
	fmt.Fprint(stdout, plan)
	return 0
}

func prepareReplicationOutputs(inputs []string, outputs []filetxn.Output, project string) error {
	var targets []string
	for _, out := range outputs {
		if err := os.MkdirAll(filepath.Dir(out.Path), 0755); err != nil {
			return err
		}
		targets = append(targets, out.Path)
	}
	// The ledger is also a write target, even when no plan is saved.
	if project != "" {
		targets = append(targets, filepath.Join(project, provenance.EventsRelativePath))
	}
	for _, target := range targets {
		for _, input := range inputs {
			if sameReplicationPath(target, input) {
				return fmt.Errorf("replication outputs must be distinct from each other and all inputs")
			}
		}
		inputs = append(inputs, target)
	}
	return nil
}

// Compare identities for hard links. For missing evidence, walk matching
// components back to an existing directory (possibly reached via an alias).
func sameReplicationPath(a, b string) bool {
	for {
		x, ex := os.Stat(a)
		y, ey := os.Stat(b)
		if ex == nil && ey == nil {
			return os.SameFile(x, y)
		}
		if !os.IsNotExist(ex) || !os.IsNotExist(ey) {
			return false
		}
		if filepath.Base(a) != filepath.Base(b) {
			return false
		}
		pa, pb := replicationParent(a), replicationParent(b)
		if pa == a || pb == b {
			return false
		}
		a, b = pa, pb
	}
}

func replicationParent(path string) string {
	dir, _ := filepath.Split(path)
	if dir == "" {
		return "."
	}
	if len(dir) > 1 {
		return strings.TrimSuffix(dir, string(filepath.Separator))
	}
	return dir
}

func metadataRepositories(resolution sources.PaperResolution) []string {
	p := resolution.Paper
	// Find code repos in URLs and metadata
	var codeRepos []string
	githubRE := regexp.MustCompile(`github\.com/[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+`)
	for _, u := range p.URLs {
		if m := githubRE.FindString(u); m != "" {
			codeRepos = append(codeRepos, m)
		}
	}
	for _, s := range resolution.Sources {
		if m := githubRE.FindString(s.RawRef); m != "" {
			codeRepos = append(codeRepos, m)
		}
	}
	// Deduplicate
	seen := map[string]bool{}
	var uniqueRepos []string
	for _, r := range codeRepos {
		if !seen[r] {
			seen[r] = true
			uniqueRepos = append(uniqueRepos, r)
		}
	}
	return uniqueRepos
}

func replicationPlan(resolution sources.PaperResolution, record research.Replication, codeRepos []string) string {
	p := resolution.Paper
	// Build the plan
	var sb strings.Builder
	sb.WriteString("# Replication Plan\n\n")
	sb.WriteString(fmt.Sprintf("**Paper:** %s\n\n", p.Title))

	if id := p.Identifiers.DOI; id != "" {
		sb.WriteString(fmt.Sprintf("- DOI: [%s](https://doi.org/%s)\n", id, id))
	}
	if id := p.Identifiers.ArXivID; id != "" {
		sb.WriteString(fmt.Sprintf("- arXiv: [%s](https://arxiv.org/abs/%s)\n", id, id))
	}
	if p.Year > 0 {
		sb.WriteString(fmt.Sprintf("- Year: %d\n", p.Year))
	}
	if p.Venue != "" {
		sb.WriteString(fmt.Sprintf("- Venue: %s\n", p.Venue))
	}
	// No publisher — leave out
	sb.WriteString("\n")

	// OA status
	sb.WriteString("## Open Access Status\n\n")
	if record.OA == nil {
		sb.WriteString("- Paper access unknown\n")
	} else if *record.OA {
		sb.WriteString("- ✅ **Open access**")
		if resolution.OA != nil && resolution.OA.PDFURL != "" {
			sb.WriteString(fmt.Sprintf(" ([PDF](%s))", resolution.OA.PDFURL))
		}
		if resolution.OA != nil && resolution.OA.License != "" {
			sb.WriteString(fmt.Sprintf(" — license: %s", resolution.OA.License))
		}
		sb.WriteString("\n")
	} else {
		sb.WriteString("- ⚠️ **No open-access copy detected** — check institutional access\n")
	}
	sb.WriteString("\n")

	// Code repositories
	sb.WriteString("## Code Repositories\n\n")
	if len(codeRepos) > 0 {
		for _, repo := range codeRepos {
			if resolution.Resolved {
				fmt.Fprintf(&sb, "- [%s](https://%s) — uninspected\n", repo, repo)
			} else {
				fmt.Fprintf(&sb, "- %s (see result checks)\n", repo)
			}
		}
	} else {
		sb.WriteString("_No GitHub repositories detected from paper metadata. Use `rforge oss search-plan` or manual lookup._\n")
	}
	sb.WriteString("\n")

	// Method summary from abstract
	sb.WriteString("## Method Summary\n\n")
	if p.Abstract != "" {
		sb.WriteString(p.Abstract + "\n\n")
	} else {
		sb.WriteString("_Abstract not available from source._\n\n")
	}

	sb.WriteString(record.Checklist())
	// Sources
	sb.WriteString("## Sources\n\n")
	if !resolution.Resolved {
		sb.WriteString("- Local v1 record; see per-result sources.\n")
	}
	for _, s := range resolution.Sources {
		sb.WriteString(fmt.Sprintf("- %s: resolved via %s\n", s.Source, s.MatchBy))
	}
	sb.WriteString("\n---\n*Generated by `rforge replicate`. Timestamp: ")
	sb.WriteString(time.Now().UTC().Format(time.RFC3339))
	sb.WriteString("*\n")

	return sb.String()
}
