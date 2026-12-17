package cli

import (
	"fmt"
	"io"
	"path/filepath"

	"github.com/TrebuchetDynamics/research-forge/internal/claims"
	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/sources"
	"github.com/TrebuchetDynamics/research-forge/internal/watch"
)

// Validate the entire approved list before making even the first request.
func watchNoticeInputs(args []string) ([][]string, bool) {
	if len(args) == 2 && args[0] == "--notice-csv" && args[1] != "" {
		return [][]string{{"--csv", args[1]}}, true
	}
	const capRequests = 10
	if len(args)%2 != 0 || len(args) > 2*capRequests {
		return nil, false
	}
	var inputs [][]string
	seen := map[string]bool{}
	for i := 0; i < len(args); i += 2 {
		doi := library.NoticeDOI(args[i+1])
		if args[i] != "--notice-doi" || doi == "" {
			return nil, false
		}
		if !seen[doi] {
			inputs = append(inputs, []string{"--doi", doi})
			seen[doi] = true
		}
	}
	return inputs, true
}

// Each explicit check uses the same idempotent notice ledger and provenance
// as library notices. A failed check never advances the search baseline.
func refreshNotices(project string, run *watch.RefreshRun, inputs [][]string) error {
	run.NoticeCoverage = "unknown"
	for _, input := range inputs {
		check, err := checkNotices(project, input)
		if err != nil {
			return err
		}
		if run.NoticeCoverage != "incomplete" {
			run.NoticeCoverage = check.Coverage
		}
		run.NoticeReview = append(run.NoticeReview, check.Review...)
		if check.failed {
			return fmt.Errorf("notice coverage incomplete: %v", check.Review)
		}
	}
	return nil
}

func watchReport(project string, histories []watch.History) (watch.Report, error) {
	rows, err := claims.ProjectCoverage(project)
	if err != nil {
		return watch.Report{}, err
	}
	return projectImpacts(project, histories, rows)
}

func projectImpacts(project string, histories []watch.History, rows []claims.CoverageRow) (watch.Report, error) {
	notices, err := checkNotices(project, nil)
	if err != nil {
		return watch.Report{}, err
	}
	return watch.Project(histories, notices.Notices, rows), nil
}

type watchDiagnostic struct {
	Name           string
	Wigolo         *sources.WigoloDiagnostics `json:",omitempty"`
	NoticeCoverage string                     `json:",omitempty"`
	NoticeReview   []string                   `json:",omitempty"`
}

func inboxReport(project string) (watch.Report, []watchDiagnostic, error) {
	rows, err := claims.ProjectCoverage(project)
	if err != nil {
		return watch.Report{}, nil, err
	}
	return inboxCoverage(project, rows)
}

func inboxCoverage(project string, rows []claims.CoverageRow) (watch.Report, []watchDiagnostic, error) {
	saved, err := readWatchArray[watch.WatchedSearch](filepath.Join(project, "data", "watched-searches.json"))
	if err != nil {
		return watch.Report{}, nil, err
	}
	var histories []watch.History
	diagnostics := []watchDiagnostic{}
	for _, w := range saved {
		h, err := readWatchArray[watch.RefreshRun](watchHistoryPath(project, w))
		if err != nil {
			return watch.Report{}, nil, err
		}
		if _, err := watch.History(h).LastSeen(w); err != nil {
			return watch.Report{}, nil, err
		}
		if len(h) > 0 {
			histories = append(histories, h)
			r := h[len(h)-1]
			diagnostics = append(diagnostics, watchDiagnostic{w.Name, r.Wigolo, r.NoticeCoverage, r.NoticeReview})
		}
	}
	report, err := projectImpacts(project, histories, rows)
	return report, diagnostics, err
}

func printWatchReport(out io.Writer, report watch.Report, diagnostics []watchDiagnostic) {
	for _, d := range diagnostics {
		if d.Wigolo != nil {
			fmt.Fprintf(out, "%s: Wigolo %s %s, %d discarded\n", d.Name, d.Wigolo.Status, d.Wigolo.Reason, d.Wigolo.Discarded)
		}
		if d.NoticeCoverage != "" {
			fmt.Fprintf(out, "%s: notice coverage %s %v\n", d.Name, d.NoticeCoverage, d.NoticeReview)
		}
	}
	for _, c := range report.Changes {
		fmt.Fprintf(out, "%s\t%s\t%s\t%s -> %s\n", c.Source, c.Reason, c.EventID, c.Prior, c.Current)
	}
	for _, r := range report.Impacts {
		fmt.Fprintf(out, "Review %s (%s)\t%s\t%s\t%s\t%s -> %s\n", r.ClaimID, r.ClaimDigest, r.Source, r.Reason, r.EventID, r.Prior, r.Current)
	}
}
