package research

import (
	"fmt"
	"strings"
)

func (d SnapshotDiff) Markdown() string {
	var b strings.Builder
	b.WriteString("# Search snapshot diff\n\nAdded and unobserved describe search results, not publication or removal.\n")
	for _, side := range []struct {
		label string
		s     snapshot
	}{{"Before", d.Before}, {"After", d.After}} {
		s := side.s
		fmt.Fprintf(&b, "\n## %s — captured %s\n\n", side.label, s.CreatedAt)
		fmt.Fprintf(&b, "- Queries: %q\n- Providers: %q\n- Result cap per query and provider: %d\n", s.Queries, s.Sources, s.Limit)
		if budget := s.Budget; budget.MaxAPICalls > 0 {
			fmt.Fprintf(&b, "- Request cap: %d (%d used); query cap: %d; provider cap: %d\n", budget.MaxAPICalls, s.RequestsUsed, budget.MaxQueryVariants, budget.MaxSources)
		}
		fmt.Fprintf(&b, "- Results: %d; failures: %d; skipped: %d; pending: %d\n", *s.Results, s.Failures, s.Skipped, s.Pending)
		if s.StopReason != "" {
			fmt.Fprintf(&b, "- Stop reason: %s\n", s.StopReason)
		}
		for _, p := range s.Completed {
			fmt.Fprintf(&b, "- %s / %q: %d records\n", p.Source, p.Query, p.Records)
		}
		for _, f := range s.FailedPairs {
			fmt.Fprintf(&b, "- %s / %q: %s\n", f.Source, f.Query, f.Error)
		}
		for _, file := range sortedKeys(s.Checksums) {
			fmt.Fprintf(&b, "- %s SHA-256: `%s`\n", file, s.Checksums[file])
		}
	}
	if len(d.CoverageWarnings) > 0 {
		fmt.Fprintf(&b, "\n**Coverage not comparable:** %s.\n", strings.Join(d.CoverageWarnings, "; "))
	}
	for _, section := range []struct {
		name  string
		works []workDiff
	}{{"Added", d.Added}, {"Changed", d.Changed}, {"Unchanged", d.Unchanged}, {"Unobserved", d.Unobserved}, {"Unresolved", d.Unresolved}} {
		fmt.Fprintf(&b, "\n## %s (%d)\n", section.name, len(section.works))
		for _, w := range section.works {
			fmt.Fprintf(&b, "\n- `%s` — %s: %s\n", w.ID, w.MatchKind, strings.Join(w.Reasons, "; "))
			for _, c := range w.Candidates {
				fmt.Fprintf(&b, "  - %s `%s`: %s\n", c.MatchKind, c.RelatedID, c.Reason)
			}
			if len(w.Fields) > 0 {
				fmt.Fprintf(&b, "  - Changed fields: %s\n", strings.Join(w.Fields, ", "))
			}
			w.Before.render(&b, "Before")
			w.After.render(&b, "After")
		}
	}
	return b.String()
}

func (o observations) render(b *strings.Builder, label string) {
	if len(o.Records) == 0 {
		return
	}
	fmt.Fprintf(b, "  - %s: records %v %v", label, o.Records, o.Sources)
	for _, k := range sortedKeys(o.Values) {
		fmt.Fprintf(b, "; %s: %s", k, strings.Join(o.Values[k], " | "))
	}
	b.WriteByte('\n')
}
