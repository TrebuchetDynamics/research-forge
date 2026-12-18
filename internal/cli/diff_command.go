package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/TrebuchetDynamics/research-forge/internal/research"
)

const diffUsage = "rforge diff <before-dir> <after-dir>"

func executeDiff(args []string, stdout, stderr io.Writer, opts globalOptions) int {
	if len(args) != 2 || strings.HasPrefix(args[0], "-") || strings.HasPrefix(args[1], "-") {
		return writeError(stdout, stderr, opts, 2, "usage", "usage: "+diffUsage)
	}
	report, err := research.Diff(args[0], args[1])
	if err != nil {
		return writeError(stdout, stderr, opts, 1, "diff_snapshot_invalid", err.Error())
	}
	if opts.JSON {
		return writeJSON(stdout, 0, report)
	}
	fmt.Fprint(stdout, report.Markdown())
	return 0
}
