package cli

import (
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/TrebuchetDynamics/research-forge/internal/claims"
	"github.com/TrebuchetDynamics/research-forge/internal/report"
)

func executeClaimManifest(args []string, stdout, stderr io.Writer, opts globalOptions) int {
	flags, err := parseKeyValueFlags(args, map[string]bool{"--in": true, "--spans": true, "--out": true})
	if err != nil || len(args) != 6 || flags["--in"] == "" || flags["--spans"] == "" || flags["--out"] == "" {
		return writeError(stdout, stderr, opts, 2, "usage", "usage: rforge report claim-manifest --in <report.md> --spans <spans.json> --out <manifest.json>")
	}
	fail := func(err error) int {
		return writeError(stdout, stderr, opts, 1, "report_claim_manifest_failed", err.Error())
	}
	data, err := os.ReadFile(flags["--in"])
	if err != nil {
		return fail(err)
	}
	var spans []report.ClaimSpan
	if err := readJSONFile(flags["--spans"], &spans); err != nil {
		return fail(err)
	}
	records, err := claims.List(opts.Project)
	if err != nil {
		return fail(err)
	}
	manifest, err := report.BindClaims(data, spans, records)
	if err != nil {
		return fail(err)
	}
	if err := writeJSONFile(flags["--out"], manifest); err != nil {
		return fail(err)
	}
	if opts.JSON {
		return writeJSON(stdout, 0, map[string]any{"path": flags["--out"], "manifest": manifest})
	}
	fmt.Fprintf(stdout, "wrote %d claims to %s\n", len(spans), flags["--out"])
	return 0
}

func parseReportFinalExport(args []string) (string, string, string, string, bool) {
	strict := slices.Index(args, "--strict")
	allowed := map[string]bool{"--in": true, "--panel": true, "--out": true}
	if strict >= 0 {
		allowed["--manifest"] = true
		args = slices.Concat(args[:strict], args[strict+1:])
	}
	flags, err := parseKeyValueFlags(args, allowed)
	ok := err == nil && len(args) == 2*len(allowed) && flags["--in"] != "" && flags["--panel"] != "" && flags["--out"] != "" && (strict < 0 || flags["--manifest"] != "")
	return flags["--in"], flags["--panel"], flags["--out"], flags["--manifest"], ok
}

func strictExport(project, path string, data []byte, panel report.ClaimTraceabilityPanel) (string, error) {
	var manifest report.ClaimManifest
	if err := readJSONFile(path, &manifest); err != nil {
		return "", err
	}
	records, err := claims.List(project)
	if err != nil {
		return "", err
	}
	rows, events, err := reviewInputs(project)
	if err != nil {
		return "", err
	}
	items, err := loadOptionalEvidenceItems(project)
	if err != nil {
		return "", err
	}
	return report.StrictCoverage(data, manifest, panel, records, rows, events, items)
}
