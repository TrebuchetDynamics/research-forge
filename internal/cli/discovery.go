package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/TrebuchetDynamics/research-forge/internal/jobs"
	"github.com/TrebuchetDynamics/research-forge/internal/library"
	"github.com/TrebuchetDynamics/research-forge/internal/protocol"
	"github.com/TrebuchetDynamics/research-forge/internal/search"
	"github.com/TrebuchetDynamics/research-forge/internal/sources"
	"github.com/TrebuchetDynamics/research-forge/internal/sources/transport"
)

type discoveryApproval struct {
	Plan       protocol.DiscoveryPlan                  `json:"plan"`
	PlanDigest string                                  `json:"planDigest"`
	TextDigest string                                  `json:"textDigest,omitempty"`
	Seeds      []string                                `json:"seeds"`
	Directions []sources.SemanticScholarGraphDirection `json:"directions,omitempty"`
	Budget     search.SearchBudget                     `json:"budget"`
	Limit      int                                     `json:"limit"`
	Sources    []string                                `json:"sources"`
}

type discoveryEdge struct {
	ParentID  string                                `json:"parentID"`
	Direction sources.SemanticScholarGraphDirection `json:"direction"`
	SourceID  string                                `json:"sourceID"`
	TargetID  string                                `json:"targetID"`
}

type discoveryRound struct {
	Kind  string `json:"kind"`
	Pairs []int  `json:"pairs"`
	Novel int    `json:"novelRecords"`
}

type discoveryManifest struct {
	search.BatchState
	PlanDigest    string                  `json:"planDigest"`
	RunDigest     string                  `json:"runDigest"`
	RankingDigest string                  `json:"rankingDigest,omitempty"`
	Rows          []protocol.DiscoveryRow `json:"rows"`
	Seeds         []string                `json:"seeds"`
	HTTPRetries   int                     `json:"http_retries"`
	Edges         []discoveryEdge         `json:"edges"`
	Rounds        []discoveryRound        `json:"rounds"`
	Empty         []string                `json:"emptyConcepts"`
	DuplicateRate float64                 `json:"duplicateRate"`
	DraftTerms    []string                `json:"draftTerms"`
	Review        string                  `json:"review"`
}

func discoveryDigest(v any) string {
	// The v1 plan and approval contain only JSON primitives and slices.
	b, _ := json.Marshal(v)
	return fmt.Sprintf("sha256:%x", sha256.Sum256(b))
}

// Keep first-seen query order and row order within a query, without a Cartesian product.
func (a *discoveryApproval) worklist(seeds string) ([]string, map[string][]string, error) {
	queries := []string{}
	planned := map[string][]string{}
	for _, row := range a.Plan.Rows {
		if _, ok := paperSearchConnector(row.Source); !ok || strings.TrimSpace(row.Query) == "" || strings.ContainsRune(row.Query, 0) || len(row.ConceptIDs) == 0 || slices.Contains(planned[row.Query], row.Source) {
			return nil, nil, fmt.Errorf("invalid or duplicate plan pair: %s / %s", row.Source, row.Query)
		}
		if !slices.Contains(queries, row.Query) {
			queries = append(queries, row.Query)
		}
		if !slices.Contains(a.Sources, row.Source) {
			a.Sources = append(a.Sources, row.Source)
		}
		if slices.Index(a.Sources, row.Source) < a.Budget.MaxSources {
			planned[row.Query] = append(planned[row.Query], row.Source)
		}
	}
	if seeds != "" {
		a.Directions = []sources.SemanticScholarGraphDirection{sources.SemanticScholarDirectionReferences, sources.SemanticScholarDirectionCitations}
		if !slices.Contains(a.Sources, "semantic-scholar") {
			a.Sources = append(a.Sources, "semantic-scholar")
		}
		for _, id := range strings.Split(seeds, ",") {
			if id == "" || strings.TrimSpace(id) != id || strings.ContainsAny(id, "\x00\r\n") || slices.Contains(a.Seeds, id) {
				return nil, nil, fmt.Errorf("name distinct nonempty Semantic Scholar seed IDs")
			}
			for _, direction := range a.Directions {
				if slices.Contains(planned[string(direction)+":"+id], "semantic-scholar") {
					return nil, nil, fmt.Errorf("citation reference conflicts with plan pair")
				}
			}
			a.Seeds = append(a.Seeds, id)
		}
	}
	return queries, planned, nil
}

func executeDiscovery(ctx context.Context, args []string, stdout, stderr io.Writer, opts globalOptions) int {
	return discoverWith(ctx, args, stdout, stderr, opts, nil)
}

func discoverWith(ctx context.Context, args []string, stdout, stderr io.Writer, opts globalOptions, replay *discoveryReplay) int {
	fs := flag.NewFlagSet("discover", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	path := fs.String("plan", "", "")
	out := fs.String("out", "", "")
	seeds := fs.String("seeds", "", "")
	texts := fs.String("texts", "", "")
	depth := fs.String("depth", "standard", "")
	limit := fs.Int("limit", 25, "")
	cap := fs.String("max-requests", "", "")
	preview := fs.Bool("preview", false, "")
	resume := fs.Bool("resume", false, "")
	approved := fs.String("approve-plan", "", "")
	confirmed := fs.String("approve-run", "", "")
	invalid := func(msg string) int { return writeError(stdout, stderr, opts, 2, "invalid_discovery_plan", msg) }
	if fs.Parse(args) != nil || fs.NArg() != 0 || *path == "" || *out == "" || *limit <= 0 || *preview && *resume {
		return invalid("usage: " + usageDiscover)
	}
	var a discoveryApproval
	budget, err := search.DepthBudget(*depth)
	if err != nil {
		return invalid(err.Error())
	}
	if *cap != "" {
		n, err := strconv.Atoi(*cap)
		if err != nil || n <= 0 || n > budget.MaxAPICalls {
			return invalid("--max-requests must be positive and within the depth cap")
		}
		budget.MaxAPICalls = n
	}
	a.Budget = budget
	a.Limit = *limit
	if err := readJSONFile(*path, &a.Plan); err != nil {
		return invalid(err.Error())
	}
	if a.Plan.SchemaVersion != "1" || !a.Plan.ReviewerApprovalRequired || len(a.Plan.Rows) == 0 {
		return invalid("expected a v1 discoveryPlan with rows requiring review")
	}
	a.PlanDigest = a.Plan.Digest
	a.Plan.Digest = ""
	if a.PlanDigest != discoveryDigest(a.Plan) {
		return invalid("plan digest mismatch; regenerate the discoveryPlan and review again")
	}
	a.Plan.Digest = a.PlanDigest
	var links []protocol.SourceTextLink
	if *texts != "" {
		if err := readJSONFile(*texts, &links); err != nil {
			return invalid(err.Error())
		}
		a.TextDigest = discoveryDigest(links)
	}
	queries, planned, err := a.worklist(*seeds)
	if err != nil {
		return invalid(err.Error())
	}
	runDigest := discoveryDigest(a)
	if *preview {
		data := struct {
			discoveryApproval
			RunDigest string `json:"runDigest"`
		}{a, runDigest}
		if opts.JSON {
			return writeJSON(stdout, 0, data)
		}
		b, _ := json.MarshalIndent(data, "", "  ")
		fmt.Fprintln(stdout, string(b))
		return 0
	}
	if *approved != a.PlanDigest || *confirmed != runDigest {
		return invalid("approval missing or changed; review --preview and confirm --approve-plan and --approve-run including named seeds")
	}
	for _, source := range a.Sources[:min(len(a.Sources), budget.MaxSources)] {
		if replay != nil {
			if _, ok := replay.connector(source); !ok {
				return invalid("unsupported replay source")
			}
			continue
		}
		if msg := searchBatchSourceConfigurationError(source); msg != "" {
			return invalid(msg)
		}
	}
	m := discoveryManifest{
		PlanDigest: a.PlanDigest, RunDigest: runDigest, Rows: a.Plan.Rows, Seeds: a.Seeds,
		BatchState: search.BatchState{SchemaVersion: "1", CreatedAt: time.Now().UTC().Format(time.RFC3339), Queries: queries, Sources: a.Sources, Limit: a.Limit, BatchProgress: search.BatchProgress{Budget: a.Budget}},
	}
	// Refuse unrelated directories before even creating the writer lease.
	if *resume {
		if _, err := os.Stat(filepath.Join(*out, "manifest.json")); err != nil {
			return invalid(err.Error())
		}
	} else if entries, err := os.ReadDir(*out); err != nil && !os.IsNotExist(err) {
		return invalid(err.Error())
	} else if len(entries) > 0 {
		return invalid("use an empty output directory or --resume")
	}
	lease, err := jobs.NewStore(*out).Acquire()
	if err != nil {
		return invalid(err.Error())
	}
	defer lease.Close()
	if *resume {
		var prior discoveryManifest
		// Zero is valid for cancellation before dispatch; missing or null is not.
		prior.RequestsUsed = -1
		if err := readJSONFile(filepath.Join(*out, "manifest.json"), &prior); err != nil {
			return invalid(err.Error())
		}
		if !prior.matches(m, planned, a.Directions) {
			return invalid("checkpoint does not match approved discovery run; restore the original plan and settings")
		}
		m = prior
	} else if entries, err := os.ReadDir(*out); err != nil {
		return invalid(err.Error())
	} else if len(entries) != 1 || entries[0].Name() != "jobs" {
		return invalid("use an empty output directory or --resume")
	}
	if err := m.run(ctx, *out, planned, a.Directions, links, replay); err != nil {
		return writeError(stdout, stderr, opts, 1, "discovery_failed", err.Error())
	}
	code := 0
	if m.StopReason == sources.StopErrorThreshold {
		code = 1
	} else if m.Interrupted {
		code = 130
	}
	if opts.JSON {
		return writeJSON(stdout, code, m)
	}
	fmt.Fprintf(stdout, "%s: %d requests, %d HTTP retries, %.1f%% duplicate records. Empty concepts: %v. %s\n", m.StopReason, m.RequestsUsed, m.HTTPRetries, 100*m.DuplicateRate, m.Empty, m.Review)
	fmt.Fprintf(stdout, "Draft terms: %v\n", m.DraftTerms)
	for _, r := range m.Rounds {
		fmt.Fprintf(stdout, "%s: %d novel records\n", r.Kind, r.Novel)
	}
	for _, f := range m.Failures {
		fmt.Fprintf(stderr, "%s / %s: %s\n", f.Source, f.Query, f.Error)
	}
	return code
}

// A stopped run can only have completed a prefix of the approved dispatches.
func (m *discoveryManifest) matches(want discoveryManifest, planned map[string][]string, directions []sources.SemanticScholarGraphDirection) bool {
	if m.SchemaVersion != "1" || m.RunDigest != want.RunDigest || m.PlanDigest != want.PlanDigest ||
		!reflect.DeepEqual(m.Rows, want.Rows) || !slices.Equal(m.Seeds, want.Seeds) || !slices.Equal(m.Sources, want.Sources) ||
		!slices.Equal(m.Queries, want.Queries) || m.Limit != want.Limit || m.Budget != want.Budget || m.ResultCount == nil ||
		m.RequestsUsed < len(m.Completed)+len(m.Failures) || m.RequestsUsed > m.Budget.MaxAPICalls {
		return false
	}
	var keys []string
	for _, q := range want.Queries[:min(len(want.Queries), want.Budget.MaxQueryVariants)] {
		for _, src := range planned[q] {
			keys = append(keys, search.PairKey(src, q))
		}
	}
	for _, id := range want.Seeds {
		for _, d := range directions {
			keys = append(keys, search.PairKey("semantic-scholar", string(d)+":"+id))
		}
	}
	count := 0
	for i, p := range m.Completed {
		if i >= len(keys) || search.PairKey(p.Source, p.Query) != keys[i] || p.Records < 0 {
			return false
		}
		count += p.Records
	}
	return count == *m.ResultCount
}

func (m *discoveryManifest) run(ctx context.Context, dir string, planned map[string][]string, directions []sources.SemanticScholarGraphDirection, links []protocol.SourceTextLink, replay *discoveryReplay) error {
	if err := os.MkdirAll(filepath.Join(dir, "raw"), 0755); err != nil {
		return err
	}
	path := filepath.Join(dir, "results.jsonl")
	papers, err := search.LoadCheckpointResults(path, m.ResultCount)
	if err != nil {
		return err
	}
	if err := search.ValidateDiscoveryPrefix(dir, m.Completed, papers); err != nil {
		return fmt.Errorf("restore discovery checkpoint files before resuming: %w", err)
	}
	var prefix bytes.Buffer
	for _, p := range papers {
		if err := writeJSONLine(&prefix, p); err != nil {
			return err
		}
	}
	file, err := openSearchBatchIncremental(path, prefix.Bytes(), false)
	if err != nil {
		return err
	}
	defer file.Close()
	checkpoint := func() error {
		m.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		return writeJSONFile(filepath.Join(dir, "manifest.json"), m)
	}
	complete := func(source, query string, index int, records []library.PaperRecord) (string, error) {
		raw := filepath.Join("raw", fmt.Sprintf("pair-%04d.txt", len(m.Completed)+1))
		if err := writeSearchBatchRaw(filepath.Join(dir, raw), records); err != nil {
			return "", err
		}
		for _, p := range records {
			if err := writeJSONLine(file, p); err != nil {
				return "", err
			}
		}
		papers = append(papers, records...)
		return raw, file.Sync()
	}
	ctx = transport.WithRetryObserver(ctx, func() { m.HTTPRetries++ })
	m.DraftTerms = nil
	m.RankingDigest = ""
	m.Rounds = nil
	m.Empty = nil
	m.DuplicateRate = 0
	m.Review = ""
	hooks := search.BatchHooks{PlannedSources: planned, Search: batchPaperSearch(m.Limit), Completed: complete, Checkpoint: checkpoint, Failed: func(string, string, error) error { return nil }}
	if replay != nil {
		replay.requests = &m.RequestsUsed
		hooks.Search = batchSearchWith(m.Limit, replay.connector)
	}
	_, err = search.RunBatch(ctx, &m.BatchState, papers, nil, false, hooks)
	if err != nil && m.StopReason != sources.StopErrorThreshold {
		return err
	}
	if m.StopReason == sources.StopCompleted {
		if err := m.expand(ctx, directions, hooks, replay); err != nil {
			return err
		}
	}
	// RunBatch computes coverage over the entire saved prefix on resume.
	// Include newly appended citation hits on the first run as well.
	if len(m.Edges) > 0 {
		m.Coverage.UniqueRecords = len(search.DedupePapers(papers))
	}
	ranked, err := search.RankDiscoveryPrefix(dir, m.BatchState)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(dir, search.RankedResultsFile))
	if err != nil {
		return err
	}
	m.RankingDigest = fmt.Sprintf("sha256:%x", sha256.Sum256(data))
	m.report(ranked)
	suggestions := protocol.RepeatedSeedTerms(links)
	for _, s := range suggestions {
		m.DraftTerms = append(m.DraftTerms, s.SuggestedTerm)
	}
	draft := map[string]any{"reviewerApprovalRequired": true, "emptyConcepts": m.Empty, "suggestions": suggestions}
	if err := writeJSONFile(filepath.Join(dir, "next-draft.json"), draft); err != nil {
		return err
	}
	return checkpoint()
}

func (m *discoveryManifest) expand(ctx context.Context, directions []sources.SemanticScholarGraphDirection, h search.BatchHooks, replay *discoveryReplay) error {
	const source = "semantic-scholar"
	var connector sources.SemanticScholarConnector
	if replay != nil {
		connector = sources.NewSemanticScholarConnector(replay.client(source))
	} else {
		connector = sources.NewSemanticScholarConnector(defaultSemanticScholarHTTPClient())
	}
	for _, seed := range m.Seeds {
		for _, direction := range directions {
			query := string(direction) + ":" + seed
			if m.HasCompleted(source, query) {
				continue
			}
			if ctx.Err() != nil {
				m.Interrupted = true
				m.StopReason = sources.StopInterrupted
				return h.Checkpoint()
			}
			if m.RequestsUsed >= m.Budget.MaxAPICalls {
				m.StopReason = sources.StopBudgetExhausted
				return h.Checkpoint()
			}
			m.RequestsUsed++
			m.StopReason = sources.StopInterrupted
			if err := h.Checkpoint(); err != nil {
				return err
			}
			graph, err := connector.ExpandCitationGraph(ctx, sources.SemanticScholarGraphQuery{PaperID: seed, Direction: direction, Limit: m.Limit})
			if ctx.Err() != nil {
				m.Interrupted = true
				return h.Checkpoint()
			}
			var records []library.PaperRecord
			var edges []discoveryEdge
			if err == nil {
				response := sources.SourceResponse{RawRef: graph.RawRef}
				seen := map[string]bool{}
				for _, e := range graph.Edges {
					id := e.TargetID
					if direction == sources.SemanticScholarDirectionCitations {
						id = e.SourceID
					}
					if seen[id] || id == seed {
						continue
					}
					seen[id] = true
					edges = append(edges, discoveryEdge{seed, direction, e.SourceID, e.TargetID})
					response.Records = append(response.Records, graph.Records[id])
				}
				records, err = sources.PaperRecords(response)
			}
			if err != nil {
				m.RecordFailure(search.BatchFailure{Source: source, Query: query, Error: err.Error()})
				m.StopReason = sources.StopErrorThreshold
				return h.Checkpoint()
			}
			raw, err := h.Completed(source, query, len(m.Completed), records)
			if err != nil {
				return err
			}
			m.ClearFailure(source, query)
			m.Edges = append(m.Edges, edges...)
			m.RecordCompleted(search.BatchPair{Source: source, Query: query, RawFile: raw, Records: len(records)})
			*m.ResultCount += len(records)
			if err := h.Checkpoint(); err != nil {
				return err
			}
		}
	}
	m.StopReason = sources.StopCompleted
	return nil
}

func (m *discoveryManifest) report(ranked search.RankedDiscovery) {
	m.Review = "Review next-draft.json before planning another round."
	m.Rounds = []discoveryRound{{Kind: "search"}}
	if len(m.Seeds) > 0 {
		m.Rounds = append(m.Rounds, discoveryRound{Kind: "citations"})
	}
	var concepts []string
	empty := map[string]bool{}
	rows := map[string][]string{}
	for _, row := range m.Rows {
		rows[search.PairKey(row.Source, row.Query)] = row.ConceptIDs
		for _, id := range row.ConceptIDs {
			if !slices.Contains(concepts, id) {
				concepts = append(concepts, id)
				empty[id] = true
			}
			if !m.HasCompleted(row.Source, row.Query) {
				empty[id] = false
			}
		}
	}
	searchRecords := 0
	for i, p := range m.Completed {
		ids, ok := rows[search.PairKey(p.Source, p.Query)]
		round := 0
		if !ok {
			round = 1
		} else if p.Records > 0 {
			searchRecords += p.Records
			for _, id := range ids {
				empty[id] = false
			}
		}
		m.Rounds[round].Pairs = append(m.Rounds[round].Pairs, i)
	}
	for _, id := range concepts {
		if empty[id] {
			m.Empty = append(m.Empty, id)
		}
	}
	for _, group := range ranked.Groups {
		round := 0
		if group.RecordIndexes[0] >= searchRecords {
			round = 1
		}
		m.Rounds[round].Novel++
	}
	if *m.ResultCount > 0 {
		m.DuplicateRate = float64(*m.ResultCount-len(ranked.Groups)) / float64(*m.ResultCount)
	}
}
