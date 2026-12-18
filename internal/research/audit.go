package research

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"
)

type auditBinding struct {
	ResultID  string  `json:"result_id"`
	Field     string  `json:"field"`
	Expected  string  `json:"expected"`
	Path      string  `json:"path"`
	Pointer   *string `json:"pointer,omitempty"`
	StartLine int     `json:"start_line,omitempty"`
	EndLine   int     `json:"end_line,omitempty"`
	Unit      *string `json:"unit"`
}

type observation struct {
	auditBinding
	Status         string        `json:"status"`
	Reason         string        `json:"reason,omitempty"`
	Reported       any           `json:"reported_value,omitempty"`
	PaperUnit      string        `json:"paper_unit"`
	Locator        *PaperLocator `json:"paper_locator,omitempty"`
	EvidenceHash   string        `json:"evidence_hash,omitempty"`
	Blob           string        `json:"blob,omitempty"`
	Line           int           `json:"line,omitempty"`
	Implementation any           `json:"implementation_value"`
}

type PaperAudit struct {
	PaperID      string        `json:"paper_id"`
	Commit       string        `json:"commit"`
	MappedBy     string        `json:"mapped_by"`
	Observations []observation `json:"observations"`
}

func (b auditBinding) key() [3]string { return [3]string{b.ResultID, b.Field, b.Expected} }

func AuditPaper(input, repo, rev, mapping string) (PaperAudit, error) {
	var report PaperAudit
	record, _, err := ReadReplication(input)
	if err != nil {
		return report, err
	}
	f, err := os.Open(mapping)
	if err != nil {
		return report, err
	}
	defer f.Close()
	var m struct {
		PaperID  string         `json:"paper_id"`
		MappedBy string         `json:"mapped_by"`
		Bindings []auditBinding `json:"bindings"`
	}
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return report, fmt.Errorf("decode bindings: %w", err)
	}
	if dec.Decode(new(any)) != io.EOF || m.PaperID != record.PaperID || !publicLabel(m.MappedBy) || len(m.Bindings) == 0 {
		return report, fmt.Errorf("expected one map with matching paper_id, mapped_by and nonempty bindings")
	}
	r := auditRepo(repo)
	if err := r.verify(rev); err != nil {
		return report, err
	}
	report = PaperAudit{PaperID: m.PaperID, Commit: rev, MappedBy: m.MappedBy}
	counts := map[[3]string]int{}
	for _, b := range m.Bindings {
		counts[b.key()]++
	}
	for _, b := range m.Bindings {
		if !publicLabel(b.ResultID) || !publicLabel(b.Field) || !publicLabel(b.Expected) || (b.Unit != nil && *b.Unit != "" && !publicLabel(*b.Unit)) {
			return PaperAudit{}, fmt.Errorf("invalid binding result_id, field, expected text or unit")
		}
		blob, data, err := r.blob(rev, b.Path)
		if err != nil {
			return PaperAudit{}, err
		}
		o := observation{auditBinding: b, Blob: blob}
		if blob != "" {
			o.Implementation, o.Line, o.Status = b.literal(data)
		}
		o.compare(record, counts[b.key()] > 1)
		report.Observations = append(report.Observations, o)
	}
	return report, nil
}

// Do not accept e.g. 0.001 inside 0.0015 or 32 inside -32.
func containsLiteral(text []byte, start, end int, want string) bool {
	word := func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_+.-−", r)
	}
	// Commas and nonbreaking spaces can separate digits in printed numbers.
	joinsDigits := func(a, sep, b rune) bool {
		return (sep == ',' || sep == '\u00a0' || sep == '\u202f') && unicode.IsDigit(a) && unicode.IsDigit(b)
	}
	first, _ := utf8.DecodeRuneInString(want)
	last, _ := utf8.DecodeLastRuneInString(want)
	// Search within the citation, but check token boundaries against the document.
	for start < end && want != "" {
		i := bytes.Index(text[start:end], []byte(want))
		if i < 0 {
			return false
		}
		left, width := utf8.DecodeLastRune(text[:start+i])
		prev, _ := utf8.DecodeLastRune(text[:start+i-width])
		start += i + len(want)
		right, n := utf8.DecodeRune(text[start:])
		next, size := utf8.DecodeRune(text[start+n:])
		if joinsDigits(prev, left, first) || joinsDigits(last, right, next) {
			continue
		}
		if !word(left) && (!word(right) || right == '.' && (size == 0 || unicode.IsSpace(next))) {
			return true
		}
	}
	return false
}

func (o *observation) compare(record Replication, ambiguous bool) {
	var paper *Requirement
	reason := "missing paper evidence"
	for _, result := range record.Results {
		if result.ID != o.ResultID {
			continue
		}
		for i := range result.Requirements {
			q := &result.Requirements[i]
			if q.Field != o.Field {
				continue
			}
			if q.Status == "conflicting" {
				ambiguous = true
			}
			if (q.Status != "reported" && q.Status != "inspected") || q.Locator == nil {
				continue
			}
			reason = "unverified expected literal"
			if fmt.Sprint(q.Value) != o.Expected || !q.verifiedLiteral {
				continue
			}
			if paper != nil {
				ambiguous = true
				paper = nil
				break
			}
			paper = q
		}
	}
	if paper != nil {
		o.Reported, o.PaperUnit, o.Locator, o.EvidenceHash = paper.Value, paper.Unit, paper.Locator, paper.EvidenceHash
	}
	switch {
	case o.Blob == "":
		o.Status, o.Reason = "missing", "missing file"
	case ambiguous || o.Status == "ambiguous":
		o.Status, o.Reason = "ambiguous", "multiple candidates"
	case o.Status == "missing":
		o.Reason = "missing pointer"
	case paper == nil:
		o.Status, o.Reason = "missing", reason
		if reason == "unverified expected literal" {
			o.Status = "unresolved"
		}
	case o.Status == "unresolved":
		o.Reason = "expected one JSON literal"
	case o.Unit == nil || *o.Unit != o.PaperUnit:
		o.Status, o.Reason = "unresolved", "different or unspecified unit"
	default:
		o.Status = literalComparison(o.Reported, o.Implementation)
	}
}

func literalComparison(reported, implementation any) string {
	if reported == implementation {
		return "match"
	}
	a, aNum := reported.(json.Number)
	b, bNum := implementation.(json.Number)
	if !aNum || !bNum {
		return "mismatch"
	}
	// Compare decimals as rationals, never rounded float64 values.
	x, xok := new(big.Rat).SetString(a.String())
	y, yok := new(big.Rat).SetString(b.String())
	if !xok || !yok {
		return "unresolved"
	}
	if x.Cmp(y) == 0 {
		return "match"
	}
	return "mismatch"
}

func (r PaperAudit) Markdown() string {
	var s strings.Builder
	fmt.Fprintf(&s, "# Paper audit: %s\n\nCommit: %s · Mapped by: %s\n\nLiteral comparisons only; not evidence of runtime behavior or scientific approval.\n", r.PaperID, r.Commit, r.MappedBy)
	for _, o := range r.Observations {
		fmt.Fprintf(&s, "\n- **%s** %s / %s", o.Status, o.ResultID, o.Field)
		if o.Reason != "" {
			fmt.Fprintf(&s, ": %s", o.Reason)
		}
		s.WriteByte('\n')
		if p := o.Locator; p != nil {
			v, _ := json.Marshal(o.Reported)
			fmt.Fprintf(&s, "  - Paper: %s at %s[%d:%d] excerpt=%s paper=%s\n", strings.TrimSpace(string(v)+" "+o.PaperUnit), p.Path, *p.Start, p.End, p.ExcerptHash, o.EvidenceHash)
		}
		fmt.Fprintf(&s, "  - Implementation: %s", o.Path)
		if o.Line > 0 {
			v, _ := json.Marshal(o.Implementation)
			fmt.Fprintf(&s, ":%d = %s", o.Line, v)
			if o.Unit != nil && *o.Unit != "" {
				fmt.Fprintf(&s, " %s", *o.Unit)
			}
		}
		if o.Pointer != nil {
			fmt.Fprintf(&s, " pointer=%q", *o.Pointer)
		} else {
			fmt.Fprintf(&s, " lines=%d–%d", o.StartLine, o.EndLine)
		}
		if o.Blob != "" {
			fmt.Fprintf(&s, " blob=%s", o.Blob)
		}
		s.WriteByte('\n')
	}
	return s.String()
}
