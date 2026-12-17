package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/TrebuchetDynamics/research-forge/internal/patents"
)

// The browser launcher is replaceable so normal tests never open a browser.
var openPatentBrowser = func(url string) error {
	args, err := patentBrowserArgs(runtime.GOOS, url)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, args[0], args[1:]...).Run()
}

func patentBrowserArgs(system, url string) ([]string, error) {
	switch system {
	case "linux":
		return []string{"xdg-open", url}, nil
	case "darwin":
		return []string{"open", url}, nil
	case "windows":
		return []string{"rundll32", "url.dll,FileProtocolHandler", url}, nil
	default:
		return nil, fmt.Errorf("browser launch is unsupported on %s", system)
	}
}

func executePatentSearch(args []string, stdout, stderr io.Writer, opts globalOptions) int {
	if len(args) > 0 && args[0] == "import" {
		return executePatentImport(args[1:], stdout, stderr, opts)
	}
	flags := flag.NewFlagSet("search patents", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	query := flags.String("query", "", "Google Patents query")
	open := flags.Bool("open", false, "launch the default browser")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || strings.TrimSpace(*query) == "" {
		return writeError(stdout, stderr, opts, 2, "usage", "usage: rforge search patents --query <query> [--open]")
	}
	url, err := patents.SearchURL(*query)
	if err != nil {
		return writeError(stdout, stderr, opts, 2, "usage", err.Error())
	}
	if *open {
		if err := openPatentBrowser(url); err != nil {
			return writeError(stdout, stderr, opts, 1, "patent_browser_failed", fmt.Sprintf("open browser: %v; open this URL manually: %s", err, url))
		}
	}
	instructions := "Download the Google Patents search results as CSV, then run rforge --project <path> search patents import --csv <file> --query <query>."
	if opts.JSON {
		return writeJSON(stdout, 0, map[string]any{"source": "google-patents", "mode": "browser-assisted", "url": url, "query": strings.TrimSpace(*query), "browser_launched": *open, "next_step": instructions})
	}
	fmt.Fprintln(stdout, url)
	fmt.Fprintln(stdout, instructions)
	return 0
}

func executePatentImport(args []string, stdout, stderr io.Writer, opts globalOptions) int {
	if opts.Project == "" {
		return writeError(stdout, stderr, opts, 2, "missing_project", "--project is required for patent import")
	}
	flags := flag.NewFlagSet("search patents import", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	csvPath := flags.String("csv", "", "Google Patents CSV export")
	query := flags.String("query", "", "query used for the browser search")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || strings.TrimSpace(*csvPath) == "" || strings.TrimSpace(*query) == "" {
		return writeError(stdout, stderr, opts, 2, "usage", "usage: rforge --project <path> search patents import --csv <file> --query <query>")
	}
	summary, err := patents.Import(opts.Project, *csvPath, *query, Version)
	if err != nil {
		return writeError(stdout, stderr, opts, 1, "patent_import_failed", err.Error())
	}
	if opts.JSON {
		return writeJSON(stdout, 0, summary)
	}
	fmt.Fprintf(stdout, "imported %d patent publications (%d duplicates, %d total); saved CSV: %s\n", summary.Imported, summary.Duplicates, summary.Total, summary.RawRef)
	return 0
}

func executePatentList(args []string, stdout, stderr io.Writer, opts globalOptions) int {
	if len(args) != 0 {
		return writeError(stdout, stderr, opts, 2, "usage", "usage: rforge --project <path> library patents")
	}
	records, err := patents.List(opts.Project)
	if err != nil {
		return writeError(stdout, stderr, opts, 1, "patent_list_failed", err.Error())
	}
	if opts.JSON {
		return writeJSON(stdout, 0, map[string]any{"patents": records})
	}
	for _, record := range records {
		fmt.Fprintf(stdout, "%s\t%s\t%s\n", record.PublicationNumber, record.Title, record.URL)
	}
	return 0
}
