package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/TrebuchetDynamics/research-forge/internal/research"
)

// executeLit parses and displays a persisted literature synthesis.
func executeLit(args []string, stdout, stderr io.Writer, opts globalOptions) int {
	const usage = "usage: rforge lit --research-dir <dir> [--out <dir>] [--project <dir> [--questions <file>]]"
	request := research.LitOptions{Project: opts.Project}
	flags := map[string]*string{
		"--research-dir": &request.ResearchDir,
		"--out":          &request.Out,
		"--project":      &request.Project,
		"--questions":    &request.Questions,
	}
	for i := 0; i < len(args); i += 2 {
		dest := flags[args[i]]
		if dest == nil || *dest != "" || i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") || strings.TrimSpace(args[i+1]) == "" {
			return writeError(stdout, stderr, opts, 2, "usage", usage)
		}
		*dest = args[i+1]
	}
	if request.ResearchDir == "" || request.Questions != "" && request.Project == "" {
		return writeError(stdout, stderr, opts, 2, "usage", usage)
	}
	if request.Out == "" {
		request.Out = request.ResearchDir
	}
	result, err := researchService().Lit(request)
	if err != nil {
		return writeResearchError(stdout, stderr, opts, err)
	}
	if opts.JSON {
		return writeJSON(stdout, 0, result)
	}
	fmt.Fprintf(stdout, "wrote LIT.md and LIT.provenance.json to %s (%d recurring terms; see Coverage gaps)\n", request.Out, result.KeywordThemes)
	return 0
}
