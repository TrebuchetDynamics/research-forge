package research

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Replication is a checklist, not a claim that a result was reproduced.
type Replication struct {
	Version int                 `json:"version"`
	PaperID string              `json:"paper_id"`
	OA      *bool               `json:"oa,omitempty"`
	Results []ReplicationResult `json:"results"`
}

type ReplicationResult struct {
	ID           string        `json:"id"`
	Requirements []Requirement `json:"requirements"`
}

type Requirement struct {
	Field        string        `json:"field"`
	Value        any           `json:"reported_value"`
	Unit         string        `json:"unit"`
	Locator      *PaperLocator `json:"paper_locator"`
	EvidenceHash string        `json:"evidence_hash"`
	Status       string        `json:"status"`
	Source       string        `json:"source"`

	verifiedLiteral bool // Audit checks the exact bytes hashed below, without retaining the excerpt.
}

type PaperLocator struct {
	Path        string `json:"path"`
	Start       *int   `json:"start"`
	End         int    `json:"end"`
	ExcerptHash string `json:"excerpt_hash"`
}

var replicationFields = []string{"repository", "revision", "dependencies", "dataset", "split", "method", "parameters", "seeds", "compute", "metrics", "baselines", "result_artifacts"}

func (r *ReplicationResult) fillGaps() {
	for _, field := range replicationFields {
		if !slices.ContainsFunc(r.Requirements, func(q Requirement) bool { return q.Field == field }) {
			r.Requirements = append(r.Requirements, Requirement{Field: field, Status: "missing", Source: "inferred: replication v1 checklist"})
		}
	}
}

// Metadata supplies leads, never inspected requirements or identified results.
func MetadataReplication(id string, oa bool, repos []string) Replication {
	result := ReplicationResult{ID: "unspecified"}
	for _, repo := range repos {
		result.Requirements = append(result.Requirements, Requirement{Field: "repository", Value: repo, Status: "located", Source: "resolver metadata"})
	}
	result.fillGaps()
	return Replication{Version: 1, PaperID: id, OA: &oa, Results: []ReplicationResult{result}}
}

var privatePath = regexp.MustCompile(`(?i):/[^/]|(^|[[:space:](=,"'\x60])(/|~[/\\]|\.\.?[/\\]|[a-z]:[/\\]|file:)|\\`)

func publicLabel(s string) bool {
	return strings.TrimSpace(s) != "" && !strings.ContainsAny(s, "\n\r\x00") && !privatePath.MatchString(s)
}

// ReadReplication returns all protected inputs, including currently absent evidence.
func ReadReplication(path string) (Replication, []string, error) {
	var record Replication
	raw, err := os.ReadFile(path)
	if err != nil {
		return record, nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	dec.UseNumber()
	if err := dec.Decode(&record); err != nil {
		return record, nil, fmt.Errorf("decode replication v1: %w", err)
	}
	if dec.Decode(new(any)) != io.EOF || record.Version != 1 || !publicLabel(record.PaperID) || len(record.Results) == 0 {
		return record, nil, fmt.Errorf("expected one version 1 record with paper_id and results")
	}
	// Resolve the directory as opened, before cleaning any symlink/.. pair.
	dir, _ := filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return record, nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return record, nil, err
	}
	defer root.Close()
	inputs := []string{path}
	seen := map[string]bool{}
	for i := range record.Results {
		result := &record.Results[i]
		if !publicLabel(result.ID) || seen[result.ID] {
			return record, nil, fmt.Errorf("each result needs a unique public id")
		}
		seen[result.ID] = true
		for j := range result.Requirements {
			q := &result.Requirements[j]
			if err := q.check(root); err != nil {
				return record, nil, fmt.Errorf("result %d requirement %d: %w", i+1, j+1, err)
			}
			if q.Locator != nil {
				inputs = append(inputs, filepath.Join(dir, q.Locator.Path))
			}
		}
		result.fillGaps()
	}
	return record, inputs, nil
}

var replicationDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (q *Requirement) check(root *os.Root) error {
	if !slices.Contains(replicationFields, q.Field) || !slices.Contains([]string{"located", "reported", "inspected", "missing", "conflicting"}, q.Status) || !publicLabel(q.Source) || (q.Unit != "" && !publicLabel(q.Unit)) {
		return fmt.Errorf("invalid field, status, source or unit")
	}
	switch v := q.Value.(type) {
	case bool, json.Number:
	case string:
		if !publicLabel(v) {
			return fmt.Errorf("expected a public reported_value")
		}
	case nil:
		if q.Status != "missing" {
			return fmt.Errorf("reported_value required")
		}
	default:
		return fmt.Errorf("reported_value must be a scalar")
	}
	loc := q.Locator
	if loc == nil && q.EvidenceHash == "" && q.Status != "inspected" {
		return nil
	}
	if loc == nil || loc.Start == nil || *loc.Start < 0 || loc.End <= *loc.Start || !replicationDigest.MatchString(loc.ExcerptHash) || !replicationDigest.MatchString(q.EvidenceHash) {
		return fmt.Errorf("expected a nonempty byte range and both SHA-256 hashes")
	}
	if !fs.ValidPath(loc.Path) || loc.Path == "." || !publicLabel(loc.Path) || strings.Contains(loc.Path, ":") {
		return fmt.Errorf("paper_locator needs a relative local text path")
	}
	// Check each component, including dangling symlinks. Root also confines the read.
	for name := loc.Path; name != "."; name = filepath.Dir(name) {
		info, err := root.Lstat(name)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 || name == loc.Path && !info.Mode().IsRegular() {
			return fmt.Errorf("paper_locator must name a regular file without symlinks")
		}
	}
	text, err := root.ReadFile(loc.Path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err != nil || loc.End > len(text) || fmt.Sprintf("%x", sha256.Sum256(text)) != q.EvidenceHash || fmt.Sprintf("%x", sha256.Sum256(text[*loc.Start:loc.End])) != loc.ExcerptHash {
		q.Status = "missing"
	} else {
		q.verifiedLiteral = containsLiteral(string(text[*loc.Start:loc.End]), fmt.Sprint(q.Value))
	}
	return nil
}

func (r Replication) Checklist() string {
	var b strings.Builder
	b.WriteString("## Replication Checklist\n\nInspection verifies paper bytes only, not material availability or replication. Missing checks are unresolved.\n")
	for _, result := range r.Results {
		fmt.Fprintf(&b, "\n### Result: %s\n\n| Field | Status | Reported value | Source | Evidence |\n|---|---|---|---|---|\n", result.ID)
		for _, q := range result.Requirements {
			status := q.Status
			if status == "located" {
				status += " (uninspected)"
			} else if status == "missing" && q.Field == "dataset" {
				status += " (availability unknown)"
			}
			value, evidence := "", ""
			if q.Value != nil {
				value = strings.TrimSpace(fmt.Sprint(q.Value) + " " + q.Unit)
			}
			if loc := q.Locator; loc != nil {
				evidence = fmt.Sprintf("%s[%d:%d] excerpt=%s paper=%s", loc.Path, *loc.Start, loc.End, loc.ExcerptHash, q.EvidenceHash)
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", q.Field, status, strings.ReplaceAll(value, "|", `\|`), strings.ReplaceAll(q.Source, "|", `\|`), strings.ReplaceAll(evidence, "|", `\|`))
		}
	}
	return b.String() + "\n"
}
