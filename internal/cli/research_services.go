package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"

	"github.com/TrebuchetDynamics/research-forge/internal/research"
	"github.com/TrebuchetDynamics/research-forge/internal/sources"
)

func researchService() research.Service {
	return research.Service{
		PrepareSearch: prepareSearch,
		Build:         research.BuildInfo{Version: Version, Commit: Commit, Date: Date},
		Connector:     func(name string) (research.SearchConnector, bool) { return searchConnector(name) },
	}
}

func writeResearchError(stdout, stderr io.Writer, opts globalOptions, err error) int {
	var operation *research.Error
	if errors.As(err, &operation) {
		return writeError(stdout, stderr, opts, operation.ExitCode, operation.Code, operation.Error())
	}
	return writeError(stdout, stderr, opts, 1, "research_failed", err.Error())
}

func executeWebSearch(args []string, stdout, stderr io.Writer, opts globalOptions) int {
	const usage = "usage: rforge search web --query <text> [--limit 1–20]"
	flags, err := parseKeyValueFlags(args, map[string]bool{"--query": true, "--limit": true})
	q := sources.WebQuery{Query: flags["--query"]}
	if err != nil || len(args) != 2*len(flags) || q.Query == "" || strings.HasPrefix(q.Query, "--") {
		return writeError(stdout, stderr, opts, 2, "usage", usage)
	}
	if raw, set := flags["--limit"]; set {
		q.Limit, err = strconv.Atoi(raw)
		if err != nil || q.Limit <= 0 {
			return writeError(stdout, stderr, opts, 2, "usage", usage)
		}
	}
	result, err := research.NewWebService().WebSearch(context.Background(), q)
	if err != nil {
		return writeResearchError(stdout, stderr, opts, err)
	}
	if opts.JSON {
		return writeJSON(stdout, 0, result)
	}
	switch result.Status {
	case "partial":
		fmt.Fprintln(stderr, "warning: partial web results; some search engines failed")
	case "empty":
		fmt.Fprintln(stdout, "No web results.")
	}
	for _, hit := range result.Results {
		fmt.Fprintf(stdout, "%s\t%s\n", cleanWebText(hit.Title), cleanWebText(hit.URL))
	}
	return 0
}

// Keep untrusted web content on one line without terminal control sequences.
func cleanWebText(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, value)
}
