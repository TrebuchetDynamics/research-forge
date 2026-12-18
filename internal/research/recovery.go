package research

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/TrebuchetDynamics/research-forge/internal/jobs"
	"github.com/TrebuchetDynamics/research-forge/internal/search"
	"github.com/TrebuchetDynamics/research-forge/internal/security"
	"github.com/TrebuchetDynamics/research-forge/internal/sources"
)

// RunSummary describes selected pairs, not relevance or exhaustive literature coverage.
// A nil count is unavailable, unlike a successful search with zero hits.
type RunSummary struct {
	Version         int                `json:"version"`
	Coverage        string             `json:"coverage"`
	StopReason      sources.StopReason `json:"stop_reason"`
	RequestsUsed    *int               `json:"requests_used"`
	Attempted       *int               `json:"attempted_pairs"`
	Completed       *int               `json:"completed_pairs"`
	Failed          *int               `json:"failed_pairs"`
	Pending         *int               `json:"pending_pairs"`
	Records         *int               `json:"records"`
	Deduped         *int               `json:"deduped"`
	Artifacts       []string           `json:"artifacts"`
	RetryCandidates []string           `json:"retry_candidates,omitempty"`
	NextAction      string             `json:"next_action"`
}

func count(n *int) string {
	if n == nil {
		return "unknown"
	}
	return fmt.Sprint(*n)
}
func (r RunSummary) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Coverage: %s; stop: %s\nPairs: %s attempted, %s completed, %s failed, %s pending; connector attempts: %s\nEvidence: %s records, %s deduped\n", r.Coverage, r.StopReason, count(r.Attempted), count(r.Completed), count(r.Failed), count(r.Pending), count(r.RequestsUsed), count(r.Records), count(r.Deduped))
	if len(r.Artifacts) > 0 {
		fmt.Fprintf(&b, "Artifacts: %s\n", strings.Join(r.Artifacts, ", "))
	}
	if len(r.RetryCandidates) > 0 {
		fmt.Fprintf(&b, "Retry candidates: %s\n", strings.Join(r.RetryCandidates, ", "))
	}
	return b.String() + "Next: " + r.NextAction
}

type JobStatusResult struct {
	Job     jobs.Job   `json:"job"`
	Summary RunSummary `json:"summary"`
}

// ResumeInput applies the same durable job preconditions to execution and advice.
func ResumeInput(job jobs.Job) (search.BatchJobInput, error) {
	var input search.BatchJobInput
	if job.Kind != search.BatchJobKind {
		return input, invalid("unknown_job_kind", job.Kind)
	}
	if job.Status == jobs.Completed {
		return input, invalid("job_not_resumable", jobs.ErrNotResumable.Error())
	}
	if err := json.Unmarshal(job.Input, &input); err != nil {
		return input, failure("job_input_failed", err)
	}
	return input, nil
}

func (s Service) JobStatus(dir string, job jobs.Job) JobStatusResult {
	summary, err := s.runSummary(dir, &job, nil)
	if err != nil {
		summary = unknownSummary()
		summary.NextAction = err.Error()
	}
	// Stored execution errors may include a provider request, including credentials.
	if sensitive(job.Error) {
		job.Error = "Job failed; inspect the stop reason and recovery action."
	}
	job.Input = safeStatusJSON(job.Input)
	job.Result = safeStatusJSON(job.Result)
	return JobStatusResult{job, summary}
}

// Saved inputs and result coverage both echo user queries. Scrub the
// display copy only, preserving the envelope and exact numeric values.
func safeStatusJSON(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return raw
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var value any
	if d.Decode(&value) != nil {
		return nil
	}
	data, _ := json.Marshal(safeValue(value))
	return data
}

func safeValue(v any) any {
	switch x := v.(type) {
	case string:
		return safeText(x)
	case []any:
		for i, item := range x {
			x[i] = safeValue(item)
		}
	case map[string]any:
		for key, item := range x {
			x[key] = safeValue(item)
		}
	}
	return v
}

func safeText(text string) string {
	if sensitive(text) {
		return "[redacted]"
	}
	return text
}

func sensitive(text string) bool {
	kind, _ := security.DetectShareabilityLeak(text)
	return strings.Contains(text, "://") || kind == security.ShareabilityLeakCredential
}

func unknownSummary() RunSummary {
	return RunSummary{Version: 1, Coverage: "unknown", StopReason: "unknown", Artifacts: []string{}, NextAction: "Check the original worklist and checkpoint before continuing."}
}

// Read only the committed prefix. Never join a historical job to the current
// directory by matching query text, progress totals or timestamps alone.
func (s Service) runSummary(dir string, requested *jobs.Job, manifest *searchManifest) (RunSummary, error) {
	r := unknownSummary()
	store := jobs.NewStore(dir)
	all, busy, err := store.Inspect()
	// Run publishes terminal status just before closing the writer lease.
	// Give that close a bounded chance to finish before returning guidance
	// to a CLI or MCP poller. Never assume a held lease is safe to ignore.
	if err == nil && busy && requested != nil && (requested.Status == jobs.Completed || requested.Status == jobs.Failed || requested.Status == jobs.Interrupted) {
		time.Sleep(5 * time.Millisecond)
		all, busy, err = store.Inspect()
	}
	if err != nil {
		return r, errors.New("Cannot inspect jobs; check the job records before continuing.")
	}
	state, exists, err := search.ReadBatchState(dir)
	if err != nil {
		return r, errors.New("Cannot read batch-state.json; restore the checkpoint before continuing.")
	}
	job := requested
	if job == nil {
		for i := range all {
			if all[i].ID == state.JobID {
				job = &all[i]
			}
		}
	}
	if job != nil && search.Superseded(*job, all) {
		r.StopReason = "superseded"
		r.NextAction = "Inspect the newer job with rforge jobs list --dir <dir>."
		return r, nil
	}
	missingJob := job == nil && state.JobID != ""
	if job != nil && job.ID == state.JobID && !matchesJob(*job, state) {
		if requested != nil {
			r.NextAction = "Inspect this job's saved result; the directory checkpoint has changed."
			return r, nil
		}
		// The directory brief describes the retry, not the original execution.
		job = nil
	}
	if requested != nil && (requested.Kind != search.BatchJobKind || !exists || state.JobID != requested.ID) {
		// A failure before the first checkpoint needs no writer-owned data.
		// Report it even if Run has not yet released the lease.
		if requested.Status == jobs.Failed && (!exists || !busy) {
			r.StopReason = sources.StopErrorThreshold
			r.NextAction = "Repair the failed source and verify the original job inputs and budget."
		} else if busy || requested.Status == jobs.Queued {
			r.NextAction = "Wait for the writer, then check jobs status."
		}
		return r, nil
	}
	if busy {
		r.NextAction = "Wait for the writer, then check jobs status."
	}
	if !exists {
		if manifest != nil && manifest.published {
			r.StopReason = knownStop(manifest.StopReason)
			r.RequestsUsed = manifest.RequestsUsed
			r.Records = manifest.Results
			r.Deduped = manifest.Deduped
			r.Artifacts = []string{"manifest.json", "results-deduped.jsonl"}
		}
		return r, nil
	}
	if state.SchemaVersion != "1" || len(state.Queries) == 0 || len(state.Sources) == 0 || state.RequestsUsed < 0 {
		return r, errors.New("Invalid batch-state.json; restore a valid checkpoint.")
	}
	if err := r.loadEvidence(dir, state, manifest); err != nil {
		return r, err
	}
	r.StopReason = knownStop(state.StopReason)
	if state.Interrupted || job != nil && (job.Status == jobs.Interrupted || job.Status == jobs.Running && !busy) {
		r.StopReason = sources.StopInterrupted
	}
	if busy && (requested == nil || requested.Status == jobs.Running) {
		r.StopReason = "running"
	}
	if state.RequestsUsed > 0 || state.ResultCount != nil && len(state.Completed) == 0 && len(state.Failures) == 0 {
		r.RequestsUsed = &state.RequestsUsed
	}
	failed, skipped := r.countPairs(state)
	if busy {
		return r, nil
	}
	failures, err := search.ReadBatchFailures(filepath.Join(dir, "failures.jsonl"))
	if err != nil {
		return r, errors.New("Cannot read failures.jsonl; restore the failure list before continuing.")
	}
	if len(failures) > 0 {
		r.Artifacts = append(r.Artifacts, "failures.jsonl")
	}
	// search resume acts on the entire file. A stale or expanded list is unsafe.
	exact := len(failures) == len(failed)
	for _, f := range failures {
		key := search.PairKey(f.Source, f.Query)
		if f.Skipped || !failed[key] {
			exact = false
		}
		delete(failed, key)
	}
	if missingJob && r.Coverage != "complete" {
		r.NextAction = "Restore the matching job record before resuming this checkpoint."
	} else {
		s.suggestAction(&r, dir, job, state, skipped, exact)
	}
	return r, nil
}

func matchesJob(job jobs.Job, state search.BatchState) bool {
	if state.RetriedOutsideJob {
		return false
	}
	// Older retries have no marker. Reject contradictory progress or usage.
	if job.Status != jobs.Running && job.Progress.Total > 0 && job.Progress != search.BatchJobProgress(&state) {
		return false
	}
	if len(job.Result) == 0 {
		return true
	}
	var saved struct {
		Data struct {
			JobID string `json:"job_id"`
			Used  *int   `json:"requests_used"`
		}
	}
	return json.Unmarshal(job.Result, &saved) == nil && (saved.Data.JobID == "" || saved.Data.JobID == job.ID) && (saved.Data.Used == nil || *saved.Data.Used == state.RequestsUsed)
}

// Only count distinct pairs in the active worklist. A later success wins over
// retained failures; source-level skips are not connector attempts.
func (r *RunSummary) countPairs(state search.BatchState) (map[string]bool, bool) {
	seen := map[string]bool{}
	failed := map[string]bool{}
	skipped := false
	for _, f := range state.Failures {
		if !slices.Contains(state.Sources, f.Source) {
			continue
		}
		if f.Skipped {
			skipped = true
			continue
		}
		if slices.Contains(state.Queries, f.Query) && !state.HasCompleted(f.Source, f.Query) {
			failed[search.PairKey(f.Source, f.Query)] = true
		}
	}
	completed := 0
	for i, q := range state.Queries {
		for _, src := range state.Sources {
			key := search.PairKey(src, q)
			if seen[key] {
				continue
			}
			seen[key] = true
			if state.HasCompleted(src, q) {
				completed++
			} else if failed[key] && len(r.RetryCandidates) < 5 {
				r.RetryCandidates = append(r.RetryCandidates, fmt.Sprintf("query %d / %s", i+1, safeText(src)))
			}
		}
	}
	r.Completed = &completed
	r.Failed = new(len(failed))
	r.Attempted = new(completed + len(failed))
	r.Pending = new(len(seen) - *r.Attempted)
	switch {
	case completed == 0 && (len(failed) > 0 || skipped):
		r.Coverage = "blocked"
	case completed == len(seen) && r.Records == nil:
		r.Coverage = "unknown"
	case completed == len(seen) && !skipped && r.StopReason == sources.StopCompleted:
		r.Coverage = "complete"
	default:
		r.Coverage = "partial"
	}
	return failed, skipped
}

func knownStop(reason sources.StopReason) sources.StopReason {
	switch reason {
	case sources.StopCompleted, sources.StopBudgetExhausted, sources.StopCoverageSaturated, sources.StopInterrupted, sources.StopErrorThreshold:
		return reason
	}
	return "unknown"
}

func (r *RunSummary) loadEvidence(dir string, state search.BatchState, manifest *searchManifest) error {
	papers, err := search.LoadCheckpointResults(filepath.Join(dir, "results.jsonl"), state.ResultCount)
	if err != nil {
		return errors.New("Cannot read the committed results.jsonl prefix; restore it with its matching batch-state.json.")
	}
	// A checkpoint cannot commit fewer records than its completed pairs.
	remaining := len(papers)
	for _, pair := range state.Completed {
		if pair.Records < 0 || pair.Records > remaining {
			return errors.New("Inconsistent batch-state.json record counts; restore the matching results.jsonl and checkpoint.")
		}
		remaining -= pair.Records
	}
	r.Artifacts = []string{search.BatchStateFile}
	_, statErr := os.Stat(filepath.Join(dir, "results.jsonl"))
	if statErr == nil {
		r.Artifacts = append(r.Artifacts, "results.jsonl")
	}
	if statErr == nil || state.ResultCount != nil {
		r.Records = new(len(papers))
		deduped := search.DedupePapers(papers)
		r.Deduped = new(len(deduped))
		if manifest != nil {
			// A resumed batch may not have republished the aggregate files yet.
			manifest.Queries, manifest.Sources = state.Queries, state.Sources
			manifest.papers = nil
			for _, p := range deduped {
				if p.Title == "" {
					continue
				}
				item := Paper{Title: p.Title, Year: p.Year, Venue: p.Venue, Abstract: p.Abstract, OpenAccess: p.OpenAccess, URLs: p.URLs}
				item.Identifiers.DOI, item.Identifiers.ArXivID = p.Identifiers.DOI, p.Identifiers.ArXivID
				manifest.papers = append(manifest.papers, item)
			}
		}
	}
	if manifest != nil && manifest.published {
		r.Artifacts = append(r.Artifacts, "manifest.json", "results-deduped.jsonl")
	}
	return nil
}

func (s Service) suggestAction(r *RunSummary, dir string, job *jobs.Job, state search.BatchState, skipped, exact bool) {
	switch {
	case r.StopReason == sources.StopBudgetExhausted && (state.Budget.MaxSources > 0 && len(state.Sources) > state.Budget.MaxSources || state.Budget.MaxQueryVariants > 0 && len(state.Queries) > state.Budget.MaxQueryVariants):
		r.NextAction = "Review the source and query limits; seek approval for a larger depth or narrow the worklist before using batch --resume. Retain cumulative request usage."
	case r.StopReason == sources.StopBudgetExhausted || state.Budget.MaxAPICalls > 0 && state.RequestsUsed >= state.Budget.MaxAPICalls && r.Coverage != "complete":
		r.NextAction = "Seek approval for a higher total cap before repeating the original search batch with --resume; retain requests used."
	case r.StopReason == sources.StopCoverageSaturated:
		r.NextAction = "Review remaining gaps and yield before authorizing more searches."
	case skipped:
		r.NextAction = "Repair skipped source configuration before continuing the original batch with --resume."
	case job != nil && job.Status == jobs.Queued:
		r.NextAction = "Wait for the queued job, then check jobs status."
	case job != nil && (job.Status == jobs.Interrupted || job.Status == jobs.Failed || job.Status == jobs.Running):
		input, err := ResumeInput(*job)
		if err != nil || s.PrepareSearch == nil {
			break
		}
		prepared, err := s.PrepareSearch(dir, input)
		if err != nil || !slices.Equal(prepared.Sources, input.Sources) || !slices.Equal(prepared.Queries, input.Queries) {
			r.NextAction = "Repair the saved job inputs or source configuration before continuing."
			break
		}
		r.NextAction = "After checking source configuration, use rforge jobs resume " + job.ID + " --dir <dir>."
	case *r.Pending > 0 || r.StopReason == sources.StopInterrupted:
		r.NextAction = "Review the gaps and repeat the original search batch with --resume to retain usage."
	case *r.Failed > 0 && exact:
		r.NextAction = "After backoff or source repair, use rforge search resume --failures <dir>/failures.jsonl --out <dir>."
	case *r.Failed > 0:
		r.NextAction = "Reconcile failures.jsonl with batch-state.json before retrying failed pairs."
	case r.Coverage == "complete":
		r.NextAction = "Screen the evidence and review remaining research gaps."
	}
}
