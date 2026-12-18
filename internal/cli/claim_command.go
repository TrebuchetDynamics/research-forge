package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/TrebuchetDynamics/research-forge/internal/claims"
	"github.com/TrebuchetDynamics/research-forge/internal/filetxn"
	"github.com/TrebuchetDynamics/research-forge/internal/research"
	"github.com/TrebuchetDynamics/research-forge/internal/watch"
)

const claimUsage = "usage: rforge claim add --file <claim.json> | approve --id <id> --reviewer <name> | list | show --id <id> | explain --id <id> [--research-dir <dir>] | check --id <id> | evidence --question <text> [--id <claim>] --project <path> [--json]"

func executeClaim(args []string, stdout, stderr io.Writer, opts globalOptions) int {
	if len(args) == 0 {
		return writeError(stdout, stderr, opts, 2, "usage", claimUsage)
	}
	subcommand := args[0]
	var researchDir string
	file, id, question, reviewer := "", "", "", ""
	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "--json":
			opts.JSON = true
		case "--research-dir", "--project", "--reviewer", "--file", "--id", "--question":
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" {
				return writeError(stdout, stderr, opts, 2, "usage", claimUsage)
			}
			switch args[i] {
			case "--research-dir":
				if subcommand != "explain" {
					return writeError(stdout, stderr, opts, 2, "usage", claimUsage)
				}
				researchDir = args[i+1]
			case "--project":
				opts.Project = args[i+1]
			case "--reviewer":
				if subcommand != "approve" {
					return writeError(stdout, stderr, opts, 2, "usage", claimUsage)
				}
				reviewer = args[i+1]
			case "--file":
				file = args[i+1]
			case "--question":
				if subcommand != "evidence" {
					return writeError(stdout, stderr, opts, 2, "usage", claimUsage)
				}
				question = args[i+1]
			case "--id":
				id = args[i+1]
			}
			i++
		default:
			return writeError(stdout, stderr, opts, 2, "usage", claimUsage)
		}
	}
	if strings.TrimSpace(opts.Project) == "" {
		return writeError(stdout, stderr, opts, 2, "missing_project", "--project is required for claim commands")
	}
	switch subcommand {
	case "evidence":
		if question == "" || file != "" {
			return writeError(stdout, stderr, opts, 2, "usage", claimUsage)
		}
		answer, err := claims.AnswerEvidence(opts.Project, question, id)
		if errors.Is(err, claims.ErrNotFound) {
			return writeError(stdout, stderr, opts, 1, "claim_not_found", err.Error())
		}
		if err != nil {
			return writeError(stdout, stderr, opts, 1, "claim_evidence_failed", err.Error())
		}
		if opts.JSON {
			return writeJSON(stdout, 0, answer)
		}
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(answer); err != nil {
			return writeError(stdout, stderr, opts, 1, "claim_evidence_failed", err.Error())
		}
		return 0
	case "add":
		if file == "" || id != "" {
			return writeError(stdout, stderr, opts, 2, "usage", claimUsage)
		}
		input, err := filetxn.OpenRegular(file)
		if err != nil {
			return writeError(stdout, stderr, opts, 1, "claim_input_failed", err.Error())
		}
		decoder := json.NewDecoder(input)
		decoder.DisallowUnknownFields()
		var record claims.Claim
		decodeErr := decoder.Decode(&record)
		if decodeErr == nil {
			var extra any
			if err := decoder.Decode(&extra); err != io.EOF {
				decodeErr = fmt.Errorf("claim input must contain exactly one JSON record")
			}
		}
		closeErr := input.Close()
		if decodeErr != nil {
			return writeError(stdout, stderr, opts, 2, "claim_input_invalid", decodeErr.Error())
		}
		if closeErr != nil {
			return writeError(stdout, stderr, opts, 1, "claim_input_failed", closeErr.Error())
		}
		if err := claims.Append(opts.Project, record); err != nil {
			return writeError(stdout, stderr, opts, 1, "claim_add_failed", err.Error())
		}
		if opts.JSON {
			return writeJSON(stdout, 0, map[string]any{"claim": claims.ViewClaim(record)})
		}
		fmt.Fprintf(stdout, "appended claim %s\n", record.ID)
		return 0
	case "list":
		if file != "" || id != "" {
			return writeError(stdout, stderr, opts, 2, "usage", claimUsage)
		}
		records, err := claims.List(opts.Project)
		if err != nil {
			return writeError(stdout, stderr, opts, 1, "claim_read_failed", err.Error())
		}
		views := make([]claims.View, 0, len(records))
		for _, record := range records {
			views = append(views, claims.ViewClaim(record))
		}
		if opts.JSON {
			return writeJSON(stdout, 0, map[string]any{"claims": views, "count": len(views)})
		}
		for _, record := range records {
			fmt.Fprintf(stdout, "%s\t%s\n", record.ID, record.Text)
		}
		return 0
	case "show", "check", "approve", "explain":
		if id == "" || file != "" || (subcommand == "approve" && reviewer == "") {
			return writeError(stdout, stderr, opts, 2, "usage", claimUsage)
		}
		record, err := claims.Show(opts.Project, id)
		if errors.Is(err, claims.ErrNotFound) {
			return writeError(stdout, stderr, opts, 1, "claim_not_found", err.Error())
		}
		if err != nil {
			return writeError(stdout, stderr, opts, 1, "claim_read_failed", err.Error())
		}
		if subcommand == "explain" {
			trail, err := explainClaim(opts.Project, researchDir, record)
			if err != nil {
				return writeError(stdout, stderr, opts, 1, "claim_explain_failed", err.Error())
			}
			if opts.JSON {
				return writeJSON(stdout, 0, trail)
			}
			encoder := json.NewEncoder(stdout)
			encoder.SetIndent("", "  ")
			if err := encoder.Encode(trail); err != nil {
				return writeError(stdout, stderr, opts, 1, "claim_explain_failed", err.Error())
			}
			return 0
		}
		if subcommand == "approve" {
			_, events, err := reviewInputs(opts.Project)
			if err == nil {
				err = record.Approve(reviewer, time.Now().UTC(), events[id])
			}
			if err == nil {
				err = claims.Append(opts.Project, record)
			}
			if err != nil {
				return writeError(stdout, stderr, opts, 1, "claim_approval_failed", err.Error())
			}
		}
		if subcommand == "check" {
			output, err := claims.CheckProject(claims.ProjectCheckOptions{Project: opts.Project, ID: id, Timestamp: time.Now().UTC()})
			if err != nil {
				code := "claim_check_failed"
				if errors.Is(err, claims.ErrLibraryRead) {
					code = "claim_library_read_failed"
				} else if errors.Is(err, claims.ErrParsedRead) {
					code = "claim_parsed_read_failed"
				}
				return writeError(stdout, stderr, opts, 1, code, err.Error())
			}
			if opts.JSON {
				return writeJSON(stdout, 0, output)
			}
			data, err := json.MarshalIndent(output, "", "  ")
			if err != nil {
				return writeError(stdout, stderr, opts, 1, "claim_check_failed", err.Error())
			}
			fmt.Fprintln(stdout, string(data))
			return 0
		}
		if opts.JSON {
			return writeJSON(stdout, 0, map[string]any{"claim": claims.ViewClaim(record)})
		}
		data, err := json.MarshalIndent(claims.ViewClaim(record), "", "  ")
		if err != nil {
			return writeError(stdout, stderr, opts, 1, "claim_read_failed", err.Error())
		}
		fmt.Fprintln(stdout, string(data))
		return 0
	default:
		return writeError(stdout, stderr, opts, 2, "usage", claimUsage)
	}
}

// Use exactly the same full-ledger projection for acknowledgement and export.
func reviewInputs(project string) ([]claims.CoverageRow, map[string][]claims.ReviewEvent, error) {
	rows, err := claims.ProjectCoverage(project)
	if err != nil {
		return nil, nil, err
	}
	current, _, err := inboxCoverage(project, rows)
	if err != nil {
		return nil, nil, err
	}
	return rows, reviewEvents(current.Impacts), nil
}

func reviewEvents(impacts []watch.Impact) map[string][]claims.ReviewEvent {
	events := map[string][]claims.ReviewEvent{}
	for _, impact := range impacts {
		events[impact.ClaimID] = append(events[impact.ClaimID], claims.ReviewEvent{EventID: impact.EventID, EvidenceDigest: impact.Current})
	}
	return events
}

func explainClaim(project, dir string, record claims.Claim) (map[string]any, error) {
	rows, err := claims.ProjectCoverage(project)
	if err != nil {
		return nil, err
	}
	current, _, err := inboxCoverage(project, rows)
	if err != nil {
		return nil, err
	}
	var selected []claims.CoverageRow
	digest := record.Digest()
	for _, row := range rows {
		if row.ClaimID == record.ID && row.ClaimDigest == digest {
			selected = append(selected, row)
		}
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("claim changed during explanation; retry")
	}
	refs, gaps, err := research.ClaimTrail(selected, dir)
	if err != nil {
		return nil, err
	}
	impacts := []watch.Impact{}
	for _, impact := range current.Impacts {
		if impact.ClaimID == record.ID && impact.ClaimDigest == digest {
			impacts = append(impacts, impact)
		}
	}
	return map[string]any{
		"claimId": record.ID, "claimDigest": digest, "text": record.Text,
		"storedFacets": record.Facets, "review": record.Review,
		"reviewCurrent": record.ReviewCurrent(reviewEvents(impacts)[record.ID]),
		"references":    refs, "discoveryGaps": gaps, "impacts": impacts,
	}, nil
}
