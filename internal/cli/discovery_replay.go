package cli

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/TrebuchetDynamics/research-forge/internal/benchmarks"
	"github.com/TrebuchetDynamics/research-forge/internal/protocol"
	"github.com/TrebuchetDynamics/research-forge/internal/search"
	"github.com/TrebuchetDynamics/research-forge/internal/sources"
)

var errDiscoveryMismatch = errors.New("replay snapshot mismatch; restore the matching HTTP recording")

type discoveryReplay struct {
	recording benchmarks.DiscoveryRecording
	cancel    context.CancelFunc
	requests  *int
	calls     []benchmarks.DiscoveryCall
	responses []benchmarks.DiscoveryResponse
	mismatch  bool
}

func (r *discoveryReplay) client(source string) sources.HTTPClient {
	return sources.NewHTTPClient(sources.HTTPClientOptions{BaseURL: "https://" + source + ".invalid", Transport: r, MaxRetries: 1, Sleep: func(time.Duration) {}})
}
func (r *discoveryReplay) connector(source string) (sourceConnector, bool) {
	switch source {
	case "crossref":
		return sources.NewCrossrefConnector(r.client(source)), true
	case "semantic-scholar":
		return sources.NewSemanticScholarConnector(r.client(source)), true
	case "wigolo":
		return sources.NewReplayWigoloPaperConnector(r), true
	}
	return nil, false
}

// The manifest reserves one request before dispatch. Repeated HTTP attempts
// within that reservation are retries, not new calls, even on cancellation.
func (r *discoveryReplay) RoundTrip(req *http.Request) (*http.Response, error) {
	key := strings.TrimSuffix(req.URL.Host, ".invalid") + " " + req.Method + " " + req.URL.RequestURI()
	if req.Body != nil && req.Body != http.NoBody {
		defer req.Body.Close()
		body, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		key += " " + string(body)
	}
	record, ok := r.recording.Requests[key]
	if !ok {
		return r.reject()
	}
	if *r.requests == len(r.calls)+1 {
		round := 1
		if strings.HasPrefix(req.URL.Path, "/graph/v1/paper/") && req.URL.Path != "/graph/v1/paper/search" {
			round = 2
		}
		r.calls = append(r.calls, benchmarks.DiscoveryCall{Capture: record.Capture, Round: round, Status: "ok", Retries: new(int)})
		r.responses = append(r.responses, record)
	} else if len(r.calls) > 0 && *r.requests == len(r.calls) && r.calls[len(r.calls)-1].Capture == record.Capture {
		*r.calls[len(r.calls)-1].Retries++
	} else {
		return r.reject()
	}
	attempt := *r.calls[len(r.calls)-1].Retries
	if attempt >= len(record.Statuses) {
		return r.reject()
	}
	code := record.Statuses[attempt]
	if code == 0 {
		r.cancel()
		return nil, context.Canceled
	}
	return &http.Response{StatusCode: code, Body: io.NopCloser(bytes.NewReader(record.Body)), Request: req}, nil
}

func (r *discoveryReplay) reject() (*http.Response, error) {
	r.mismatch = true
	return nil, errDiscoveryMismatch
}

func replayPlan(name, term, variant string) (protocol.DiscoveryPlan, error) {
	concept := protocol.SearchConcept{ID: "topic", Term: term}
	if name != "direct" && name != "fused" {
		concept.Expansions = []protocol.QueryExpansionSuggestion{{ID: "variant", SuggestedTerm: variant, ReviewerApproved: true, SourceTextLinks: []protocol.SourceTextLink{{ID: "synthetic", Text: variant}}}}
	}
	plan, err := protocol.CompileDiscoveryPlan(term, []protocol.SearchConcept{concept})
	if err != nil {
		return plan, err
	}
	plan.Rows = slices.DeleteFunc(plan.Rows, func(row protocol.DiscoveryRow) bool {
		return row.Source != "crossref" && row.Source != "semantic-scholar" && !(row.Source == "wigolo" && (name == "wigolo" || name == "citations"))
	})
	plan.Digest = ""
	plan.Digest = discoveryDigest(plan)
	return plan, nil
}

func replayDiscoveryArm(name string, recording benchmarks.DiscoveryRecording) (benchmarks.DiscoveryArm, error) {
	var arm benchmarks.DiscoveryArm
	plan, err := replayPlan(name, recording.Term, recording.Variant)
	if err != nil {
		return arm, err
	}
	dir, err := os.MkdirTemp("", "rforge-discovery-")
	if err != nil {
		return arm, err
	}
	defer os.RemoveAll(dir)
	path, out := filepath.Join(dir, "plan.json"), filepath.Join(dir, "run")
	if err = writeJSONFile(path, plan); err != nil {
		return arm, err
	}
	args := []string{"--plan", path, "--out", out, "--max-requests", strconv.Itoa(recording.Limit)}
	if name == "citations" {
		args = append(args, "--seeds", recording.Seed)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &discoveryReplay{recording: recording, cancel: cancel}
	var preview struct {
		Data struct {
			RunDigest string `json:"runDigest"`
		} `json:"data"`
	}
	var buf bytes.Buffer
	opts := globalOptions{JSON: true}
	if discoverWith(ctx, append(args, "--preview"), &buf, io.Discard, opts, r) != 0 || json.Unmarshal(buf.Bytes(), &preview) != nil {
		return arm, fmt.Errorf("invalid replay plan or request limit")
	}
	args = append(args, "--approve-plan", plan.Digest, "--approve-run", preview.Data.RunDigest)
	code := discoverWith(ctx, args, io.Discard, io.Discard, opts, r)
	if r.mismatch {
		return arm, errDiscoveryMismatch
	}
	var m discoveryManifest
	var ranked search.RankedDiscovery
	if readJSONFile(filepath.Join(out, "manifest.json"), &m) != nil ||
		readJSONFile(filepath.Join(out, search.RankedResultsFile), &ranked) != nil ||
		m.SchemaVersion != "1" || ranked.SchemaVersion != "1" || m.RequestsUsed != len(r.calls) ||
		code != 0 && m.StopReason != sources.StopErrorThreshold && m.StopReason != sources.StopInterrupted {
		return arm, fmt.Errorf("%s: incomplete discovery manifest", name)
	}
	return r.results(name, m, ranked)
}

func (r *discoveryReplay) results(name string, m discoveryManifest, ranked search.RankedDiscovery) (benchmarks.DiscoveryArm, error) {
	arm := benchmarks.DiscoveryArm{Plan: m.PlanDigest, Run: m.RunDigest, Ranking: m.RankingDigest, Stop: string(m.StopReason), Edges: len(m.Edges), Calls: r.calls}
	calls := map[string]int{}
	retries := 0
	for i, c := range arm.Calls {
		retries += *c.Retries
		if *c.Retries+1 != len(r.responses[i].Statuses) {
			return arm, errDiscoveryMismatch
		}
		if i < len(m.Completed) {
			p := m.Completed[i]
			if p.Records != len(r.responses[i].IDs) {
				return arm, errDiscoveryMismatch
			}
			calls[search.PairKey(p.Source, p.Query)] = i + 1
		} else if m.Interrupted {
			arm.Calls[i].Status = "interrupted"
		} else {
			arm.Calls[i].Status = "failed"
		}
	}
	if retries != m.HTTPRetries {
		return arm, errDiscoveryMismatch
	}
	// Use exactly the fused memberships in both order arms. Only their order changes.
	if name == "direct" {
		slices.SortFunc(ranked.Groups, func(a, b search.RankedGroup) int { return cmp.Compare(a.RecordIndexes[0], b.RecordIndexes[0]) })
	}
	for _, group := range ranked.Groups {
		var members []benchmarks.DiscoveryMember
		for _, p := range group.Positions {
			id := p.Identifiers.SemanticScholarID
			if p.Source != "semantic-scholar" {
				id = strings.TrimPrefix(p.Identifiers.DOI, "10.9999/")
			}
			call := calls[search.PairKey(p.Source, p.Query)]
			if call == 0 || p.Rank < 1 || p.Rank > len(r.responses[call-1].IDs) || r.responses[call-1].IDs[p.Rank-1] != id {
				return arm, errDiscoveryMismatch
			}
			members = append(members, benchmarks.DiscoveryMember{Call: call, ID: id})
		}
		arm.Groups = append(arm.Groups, members)
	}
	return arm, nil
}
