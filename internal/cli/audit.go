package cli

import (
	"flag"
	"fmt"
	"io"

	"github.com/TrebuchetDynamics/research-forge/internal/research"
)

const auditUsage = "rforge audit paper --input <replication.json> --repo <local-dir> --rev <full-commit> --map <bindings.json>"

func executeAudit(args []string, stdout, stderr io.Writer, opts globalOptions) int {
	if len(args) > 0 && (args[0] == "--help" || args[0] == "paper" && len(args) == 2 && args[1] == "--help") {
		if opts.JSON {
			return writeJSON(stdout, 0, map[string]string{"usage": auditUsage})
		}
		fmt.Fprintln(stdout, auditUsage)
		return 0
	}
	fs := flag.NewFlagSet("audit paper", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	input := fs.String("input", "", "replication record")
	repo := fs.String("repo", "", "local repository")
	rev := fs.String("rev", "", "full commit")
	mapping := fs.String("map", "", "human bindings")
	if len(args) == 0 || args[0] != "paper" || fs.Parse(args[1:]) != nil || fs.NArg() != 0 || *input == "" || *repo == "" || *rev == "" || *mapping == "" {
		return writeError(stdout, stderr, opts, 2, "usage", "usage: "+auditUsage)
	}
	report, err := research.AuditPaper(*input, *repo, *rev, *mapping)
	if err != nil {
		return writeError(stdout, stderr, opts, 1, "paper_audit_failed", err.Error())
	}
	if opts.JSON {
		return writeJSON(stdout, 0, report)
	}
	fmt.Fprint(stdout, report.Markdown())
	return 0
}
