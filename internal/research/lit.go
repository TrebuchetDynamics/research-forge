package research

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/TrebuchetDynamics/research-forge/internal/filetxn"
	"github.com/TrebuchetDynamics/research-forge/internal/provenance"
	"github.com/TrebuchetDynamics/research-forge/internal/sources/fields"
)

// litSession stores one topic dir's data for synthesis.
type litSession struct {
	Topic    string
	Manifest *litManifest
	Papers   []litPaper
	Decided  *litDecisions
}

type litManifest struct {
	Queries   []string `json:"queries"`
	Sources   []string `json:"sources"`
	Results   int      `json:"results"`
	Deduped   int      `json:"deduped"`
	Failures  int      `json:"failures"`
	CreatedAt string   `json:"createdAt"`
}

type litPaper struct {
	Title       string `json:"title"`
	Year        int    `json:"year"`
	Venue       string `json:"venue"`
	Abstract    string `json:"abstract"`
	Identifiers struct {
		DOI     string `json:"DOI"`
		ArXivID string `json:"ArXivID"`
	} `json:"identifiers"`
	OpenAccess bool   `json:"openAccess"`
	Source     string `json:"source"`
}

type litDecisions struct {
	Included  int
	Excluded  int
	Uncertain int
}

// Legacy arXiv categories such as solv-int can themselves contain a v.
var litArXivVersion = regexp.MustCompile(`v[0-9]+$`)

func (p litPaper) studyID() string {
	if doi := fields.NormalizeDOI(p.Identifiers.DOI); doi != "" {
		return "doi:" + doi
	}
	return litArXivID(p.Identifiers.ArXivID)
}

func litArXivID(raw string) string {
	arxiv := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(raw)), "arxiv:")
	arxiv = strings.TrimPrefix(strings.TrimSpace(arxiv), "https://arxiv.org/abs/")
	arxiv = strings.TrimPrefix(arxiv, "http://arxiv.org/abs/")
	if id := litArXivVersion.ReplaceAllString(arxiv, ""); id != "" {
		return "arxiv:" + id
	}
	return ""
}

func (p litPaper) preferredTo(other litPaper) bool {
	a, b := strings.TrimSpace(p.Abstract), strings.TrimSpace(other.Abstract)
	if n, m := utf8.RuneCountInString(a), utf8.RuneCountInString(b); n != m {
		return n > m
	}
	if a != b {
		return a < b
	}
	return p.Title < other.Title
}

type keywordCount struct {
	Term        string
	Occurrences int
	Records     int
}

const litStopwords = "the a an is in of to and that for on with as by at from are this these those their its our was be not we or also we have has been"

type LitOptions struct{ ResearchDir, Out, Project, Questions string }

// LitResult is the synthesis summary and its engine provenance identity.
type LitResult struct {
	SchemaVersion   string           `json:"schema_version"`
	Command         string           `json:"command"`
	ResearchDir     string           `json:"research_dir"`
	Topics          int              `json:"topics"`
	TotalPapers     int              `json:"total_papers"`
	UniqueDOIs      int              `json:"unique_dois"`
	KeywordThemes   int              `json:"keyword_themes"`
	CrossTopic      int              `json:"cross_topic"`
	Failures        int              `json:"failures"`
	NoAbstract      int              `json:"no_abstract"`
	HasScreening    bool             `json:"has_screening"`
	Timestamp       string           `json:"timestamp"`
	RunID           string           `json:"run_id"`
	ProvenanceLevel provenance.Level `json:"provenance_level"`
	Question        string           `json:"question"`
	Depth           string           `json:"depth"`
	Sources         []string         `json:"sources"`
	Errors          []string         `json:"errors"`
	Build           BuildInfo        `json:"rforge_version"`
	Markdown        string           `json:"-"`
}

// Lit synthesizes topic sessions and transactionally persists LIT and its receipt.
func (s Service) Lit(opts LitOptions) (LitResult, error) {
	researchDir, outDir := opts.ResearchDir, opts.Out
	if researchDir == "" {
		return LitResult{}, invalid("usage", "research directory is required")
	}
	if outDir == "" {
		outDir = researchDir
	}
	// Collect topic sessions
	entries, err := os.ReadDir(researchDir)
	if err != nil {
		return LitResult{}, failure("lit_read_failed", err)
	}

	var sessions []litSession
	var records []litPaper
	recordIndex := map[string]int{}
	topicsByID := map[string][]string{}
	totalPapers := 0

	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		topic := e.Name()
		s, err := loadLitSession(filepath.Join(researchDir, topic), topic)
		if err != nil {
			return LitResult{}, failure("lit_read_failed", err)
		}
		if len(s.Papers) == 0 {
			continue
		}
		sessions = append(sessions, s)
		for _, p := range s.Papers {
			totalPapers++
			id := p.studyID()
			if id != "" {
				// ReadDir visits each topic once in lexical order.
				topics := topicsByID[id]
				if len(topics) == 0 || topics[len(topics)-1] != topic {
					topicsByID[id] = append(topics, topic)
				}
				if i, ok := recordIndex[id]; ok {
					if p.preferredTo(records[i]) {
						records[i] = p
					}
					continue
				}
				recordIndex[id] = len(records)
			}
			records = append(records, p)
		}
	}

	if len(sessions) == 0 {
		return LitResult{}, failure("lit_no_sessions", fmt.Errorf("no valid topic directories found"))
	}

	// Count occurrences in one representative per ID and each unresolved record.
	stopSet := map[string]bool{}
	for _, w := range strings.Fields(litStopwords) {
		stopSet[w] = true
	}
	keywordCounts := map[string]*keywordCount{}
	for _, p := range records {
		seen := map[string]bool{}
		text := strings.ToLower(p.Title + " " + p.Abstract)
		for _, token := range strings.Fields(text) {
			token = strings.Trim(token, ".,;:!?\"'()-[]{}")
			if len(token) < 4 || stopSet[token] {
				continue
			}
			if !isAlphaWord(token) {
				continue
			}
			// Light singularization: plural -> singular for common -s/-es forms,
			// but never mangle words ending in -is/-us (analysis, focus, status).
			if strings.HasSuffix(token, "ies") && len(token) > 4 {
				token = token[:len(token)-3] + "y"
			} else if strings.HasSuffix(token, "es") && len(token) > 4 && !strings.HasSuffix(token, "ies") {
				token = token[:len(token)-2]
			} else if strings.HasSuffix(token, "s") && len(token) > 4 && !strings.HasSuffix(token, "is") && !strings.HasSuffix(token, "us") && !strings.HasSuffix(token, "ss") {
				token = token[:len(token)-1]
			}
			if len(token) < 4 || stopSet[token] {
				continue
			}
			kc := keywordCounts[token]
			if kc == nil {
				kc = &keywordCount{Term: token}
				keywordCounts[token] = kc
			}
			kc.Occurrences++
			if !seen[token] {
				kc.Records++
				seen[token] = true
			}
		}
	}

	var ranked []keywordCount
	for _, kc := range keywordCounts {
		if kc.Records >= 2 {
			ranked = append(ranked, *kc)
		}
	}
	sort.Slice(ranked, func(i, j int) bool {
		a, b := ranked[i], ranked[j]
		if a.Records != b.Records {
			return a.Records > b.Records
		}
		if a.Occurrences != b.Occurrences {
			return a.Occurrences > b.Occurrences
		}
		return a.Term < b.Term
	})

	var crossTopic []string
	for id, topics := range topicsByID {
		if len(topics) > 1 {
			crossTopic = append(crossTopic, id)
		}
	}
	sort.Slice(crossTopic, func(i, j int) bool {
		a, b := crossTopic[i], crossTopic[j]
		if len(topicsByID[a]) != len(topicsByID[b]) {
			return len(topicsByID[a]) > len(topicsByID[b])
		}
		return a < b
	})

	// Summary stats
	totalDeduped := 0
	totalResults := 0
	totalFailures := 0
	hasScreening := false
	var sessionSummaries []string
	for _, s := range sessions {
		if s.Manifest != nil {
			totalResults += s.Manifest.Results
			totalDeduped += s.Manifest.Deduped
			totalFailures += s.Manifest.Failures
		}
		sc := ""
		if s.Decided != nil {
			hasScreening = true
			sc = fmt.Sprintf(", %d incl/%d excl/%d uncertain", s.Decided.Included, s.Decided.Excluded, s.Decided.Uncertain)
		}
		sessionSummaries = append(sessionSummaries, fmt.Sprintf("- **%s:** %d records%s", s.Topic, len(s.Papers), sc))
	}

	// --- Build markdown ---
	var sb strings.Builder
	sb.WriteString("# Literature Synthesis\n\n")
	sb.WriteString(fmt.Sprintf("Generated from **%d topics** with **%d unique papers** across **%d input records**.\n\n", len(sessions), len(recordIndex), totalPapers))

	// Summary table
	sb.WriteString("## Summary\n\n")
	sb.WriteString(fmt.Sprintf("| Metric | Value |\n|---|---|\n"))
	sb.WriteString(fmt.Sprintf("| Topics | %d |\n", len(sessions)))
	sb.WriteString(fmt.Sprintf("| Total records (pre-dedupe) | %d |\n", totalResults))
	sb.WriteString(fmt.Sprintf("| Deduplicated records | %d |\n", totalDeduped))
	sb.WriteString(fmt.Sprintf("| Unique papers | %d |\n", len(recordIndex)))
	sb.WriteString(fmt.Sprintf("| Failed query/source pairs | %d |\n", totalFailures))
	if hasScreening {
		sb.WriteString("| Screening decisions present | yes |\n")
	}
	sb.WriteString("\n")

	// Per-topic breakdown
	sb.WriteString("## Topics\n\n")
	for _, s := range sessionSummaries {
		sb.WriteString(s + "\n")
	}
	sb.WriteString("\n")

	sb.WriteString("## Recurring Terms\n\n")
	unit := "Papers"
	if unresolved := len(records) - len(recordIndex); unresolved > 0 {
		unit = "Records"
		fmt.Fprintf(&sb, "%d records lack a DOI or arXiv ID. Counts include these records and may not represent distinct papers.\n\n", unresolved)
	}
	if len(ranked) == 0 {
		sb.WriteString("_No recurring terms found in titles and abstracts._\n\n")
	} else {
		fmt.Fprintf(&sb, "| Term | %s | Occurrences |\n|------|--------|-------------|\n", unit)
		for _, kc := range ranked[:min(20, len(ranked))] {
			fmt.Fprintf(&sb, "| %s | %d | %d |\n", kc.Term, kc.Records, kc.Occurrences)
		}
		sb.WriteString("\n")
	}

	// Cross-topic papers
	sb.WriteString("## Cross-Topic Papers\n\n")
	if len(crossTopic) == 0 {
		sb.WriteString("_No identified papers appear in more than one topic._\n\n")
	} else {
		sb.WriteString("| Paper | Topics |\n")
		sb.WriteString("|-------|--------|\n")
		for _, id := range crossTopic {
			fmt.Fprintf(&sb, "| %s | %s |\n", records[recordIndex[id]].Title, strings.Join(topicsByID[id], ", "))
		}
		sb.WriteString("\n")
	}

	sb.WriteString("## Coverage gaps\n\n")
	noAbstract := 0
	for _, s := range sessions {
		for _, p := range s.Papers {
			if strings.TrimSpace(p.Abstract) == "" {
				noAbstract++
			}
		}
	}
	if totalFailures > 0 {
		sb.WriteString(fmt.Sprintf("- **%d failed query/source pair(s)** — retry with `rforge search resume`\n", totalFailures))
	}
	if noAbstract > 0 {
		sb.WriteString(fmt.Sprintf("- **%d records lack abstracts** — consider `rforge oa fetch` + `rforge parse` to extract full text\n", noAbstract))
	}
	if !hasScreening {
		sb.WriteString("- **No screening decisions recorded** — run `rforge screen queue --dir <dir> --out queue.csv`, fill decisions, then `rforge screen import`\n")
	}
	var noOATopics []string
	for _, s := range sessions {
		oaCount := 0
		for _, p := range s.Papers {
			if p.OpenAccess {
				oaCount++
			}
		}
		if oaCount == 0 && len(s.Papers) > 0 {
			noOATopics = append(noOATopics, s.Topic)
		}
	}
	if len(noOATopics) > 0 {
		sb.WriteString(fmt.Sprintf("- **Topics with zero OA papers:** %s\n", strings.Join(noOATopics, ", ")))
	}
	sb.WriteString("\n")

	// Sources table
	sb.WriteString("## Source Coverage\n\n")
	sourceTotals := map[string]int{}
	for _, s := range sessions {
		if s.Manifest != nil {
			for _, src := range s.Manifest.Sources {
				sourceTotals[src]++
			}
		}
	}
	if len(sourceTotals) > 0 {
		sb.WriteString("| Source | Topics Covered |\n")
		sb.WriteString("|--------|----------------|\n")
		for _, src := range sortedKeys(sourceTotals) {
			sb.WriteString(fmt.Sprintf("| %s | %d |\n", src, sourceTotals[src]))
		}
		sb.WriteString("\n")
	}

	coverage, err := renderLitFindings(&sb, opts, sessions)
	if err != nil {
		return LitResult{}, failure("lit_read_failed", err)
	}

	// Provenance
	sb.WriteString("---\n\n*Generated by `rforge lit`. Date: ")
	sb.WriteString(s.now().UTC().Format(time.RFC3339))
	sb.WriteString("*\n")

	lit := sb.String()
	outPath := filepath.Join(outDir, "LIT.md")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return LitResult{}, failure("lit_write_failed", err)
	}
	// Write synthesis and provenance as one all-or-rollback operation.
	prov := map[string]any{
		"schema_version": "1",
		"command":        "rforge lit",
		"research_dir":   filepath.Base(filepath.Clean(researchDir)),
		"topics":         len(sessions),
		"total_papers":   totalPapers,
		"unique_dois":    len(recordIndex),
		"keyword_themes": len(ranked),
		"cross_topic":    len(crossTopic),
		"failures":       totalFailures,
		"no_abstract":    noAbstract,
		"has_screening":  hasScreening,
		"timestamp":      s.now().UTC().Format(time.RFC3339),
	}
	if len(coverage) > 0 {
		prov["claim_coverage"] = coverage
	}
	provPath := filepath.Join(outDir, "LIT.provenance.json")
	var run provenance.Validation
	err = filetxn.ReplaceAllThen([]filetxn.Output{{Path: outPath, Data: []byte(lit), Mode: 0644}}, func() error {
		var err error
		run, err = s.recordRun(outDir, "lit", prov, []string{outPath}, provPath)
		return err
	})
	if err != nil {
		return LitResult{}, failure("lit_write_failed", err)
	}
	return LitResult{
		SchemaVersion: "2", Command: "rforge lit",
		ResearchDir: filepath.Base(filepath.Clean(researchDir)),
		Topics:      len(sessions), TotalPapers: totalPapers, UniqueDOIs: len(recordIndex),
		KeywordThemes: len(ranked), CrossTopic: len(crossTopic),
		Failures: totalFailures, NoAbstract: noAbstract, HasScreening: hasScreening,
		Timestamp: prov["timestamp"].(string), RunID: run.RunID, ProvenanceLevel: run.Level,
		Question: "lit", Depth: "standard", Sources: []string{}, Errors: []string{},
		Build: s.buildInfo(), Markdown: lit,
	}, nil
}
func isAlphaWord(s string) bool {
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
		_ = r
	}
	return len(s) > 0
}

func loadLitSession(dir, topic string) (litSession, error) {
	s := litSession{Topic: topic}
	path := filepath.Join(dir, "results-deduped.jsonl")
	data, err := filetxn.ReadRegular(path)
	if os.IsNotExist(err) {
		path = filepath.Join(dir, "results.jsonl")
		data, err = filetxn.ReadRegular(path)
	}
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	for i, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var p litPaper
		if err := json.Unmarshal([]byte(line), &p); err != nil {
			return s, fmt.Errorf("%s:%d: %w", path, i+1, err)
		}
		if strings.TrimSpace(p.Title) == "" {
			return s, fmt.Errorf("%s:%d: missing paper title", path, i+1)
		}
		s.Papers = append(s.Papers, p)
	}
	if len(s.Papers) == 0 {
		return s, nil
	}
	if md, err := os.ReadFile(filepath.Join(dir, "manifest.json")); err == nil {
		var m litManifest
		if json.Unmarshal(md, &m) == nil {
			s.Manifest = &m
		}
	}
	path = filepath.Join(dir, "screening.jsonl")
	data, err = filetxn.ReadRegular(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	s.Decided = &litDecisions{}
	for i, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var entry struct {
			Decision string `json:"decision"`
		}
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			return s, fmt.Errorf("%s:%d: %w", path, i+1, err)
		}
		switch strings.ToLower(strings.TrimSpace(entry.Decision)) {
		case "include":
			s.Decided.Included++
		case "exclude":
			s.Decided.Excluded++
		case "uncertain":
			s.Decided.Uncertain++
		default:
			return s, fmt.Errorf("%s:%d: expected screening decision include, exclude or uncertain", path, i+1)
		}
	}
	return s, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
