package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/TrebuchetDynamics/research-forge/internal/filetxn"
	"github.com/TrebuchetDynamics/research-forge/internal/oss"
	"github.com/TrebuchetDynamics/research-forge/internal/provenance"
)

const ossUsage = "usage: rforge oss <search-plan|search|inventory-check|inventory-report|inventory-roadmap|inventory-drift|inventory-refresh|inventory-policy|add|list|clone|refresh|scan|disposition|report|note|license-check>"
const ossSearchUsage = "rforge oss search --query <text> [--sources github,gitlab,codeberg] [--limit N] --out <dir>"

func executeOSSSearch(args []string, stdout, stderr io.Writer, opts globalOptions) int {
	usage := func() int { return writeError(stdout, stderr, opts, 2, "usage", "usage: "+ossSearchUsage) }
	flags, ok := parseFlagValues(args, map[string]bool{"--query": true, "--sources": true, "--limit": true, "--out": true})
	query, out := strings.TrimSpace(flags["--query"]), flags["--out"]
	if !ok || query == "" || strings.TrimSpace(out) == "" {
		return usage()
	}
	limit := 25
	if raw, set := flags["--limit"]; set {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 100 {
			return usage()
		}
		limit = n
	}
	sources := []string{"github", "gitlab"}
	if raw, set := flags["--sources"]; set {
		sources = splitCSV(raw)
		if len(sources) == 0 {
			return usage()
		}
	}
	forges := map[string]oss.Forge{}
	for _, name := range sources {
		forge := oss.NewForge(name)
		if forge == nil || forges[name] != nil {
			return usage()
		}
		forges[name] = forge
	}
	var records, markdown, failureLines bytes.Buffer
	failures := []searchBatchFailure{}
	messages := []string{}
	count := 0
	for _, name := range sources {
		rows, err := oss.SearchForge(context.Background(), forges[name], name, query, limit)
		if err != nil {
			failure := searchBatchFailure{Source: name, Query: query, Error: err.Error()}
			failures = append(failures, failure)
			messages = append(messages, name+": "+err.Error())
			if err := writeJSONLine(&failureLines, failure); err != nil {
				return writeError(stdout, stderr, opts, 1, "oss_search_failed", err.Error())
			}
			continue
		}
		for _, row := range rows {
			if err := writeJSONLine(&records, row); err != nil {
				return writeError(stdout, stderr, opts, 1, "oss_search_failed", err.Error())
			}
		}
		count += len(rows)
		markdown.WriteString(oss.RepositoryTable(name, rows))
	}
	if len(failures) == len(sources) {
		return writeError(stdout, stderr, opts, 1, "oss_search_failed", strings.Join(messages, "; "))
	}
	metadata := map[string]any{"question": query, "sources": sources, "limit": limit, "errors": messages}
	run, err := saveOSSSearch(out, records.Bytes(), markdown.Bytes(), failureLines.Bytes(), metadata)
	if err != nil {
		return writeError(stdout, stderr, opts, 1, "oss_search_write_failed", err.Error())
	}
	if opts.JSON {
		return writeJSON(stdout, 0, map[string]any{"run_id": run.RunID, "provenance_level": run.Level, "out": out, "count": count, "failures": failures})
	}
	fmt.Fprintf(stdout, "Saved %d repositories to %s\n", count, out)
	for _, message := range messages {
		fmt.Fprintln(stdout, message)
	}
	return 0
}

func saveOSSSearch(out string, records, markdown, failures []byte, metadata map[string]any) (provenance.Validation, error) {
	var run provenance.Validation
	if err := os.MkdirAll(out, 0755); err != nil {
		return run, err
	}
	outputs := []filetxn.Output{
		{Path: filepath.Join(out, "repositories.jsonl"), Data: records, Mode: 0600},
		{Path: filepath.Join(out, "repositories.md"), Data: markdown, Mode: 0600},
	}
	paths := []string{outputs[0].Path, outputs[1].Path}
	failurePath := filepath.Join(out, "failures.jsonl")
	// Include a stale failure log in the rollback snapshot before removing it.
	_, statErr := os.Lstat(failurePath)
	remove := len(failures) == 0 && !os.IsNotExist(statErr)
	if len(failures) > 0 || remove {
		outputs = append(outputs, filetxn.Output{Path: failurePath, Data: failures, Mode: 0600})
	}
	if len(failures) > 0 {
		paths = append(paths, failurePath)
	}
	err := filetxn.ReplaceAllThen(outputs, func() error {
		if remove {
			if err := os.Remove(failurePath); err != nil {
				return err
			}
		}
		var err error
		run, err = recordEngineRun(out, "oss.search", metadata, paths, "")
		return err
	})
	return run, err
}
