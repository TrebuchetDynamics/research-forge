package cli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/TrebuchetDynamics/research-forge/internal/filetxn"
	"github.com/TrebuchetDynamics/research-forge/internal/jobs"
	"github.com/TrebuchetDynamics/research-forge/internal/provenance"
	"github.com/TrebuchetDynamics/research-forge/internal/security"
	"github.com/TrebuchetDynamics/research-forge/internal/sources"
	"github.com/TrebuchetDynamics/research-forge/internal/watch"
)

func readWatchArray[T any](path string) ([]T, error) {
	data, err := filetxn.ReadRegular(path)
	if os.IsNotExist(err) {
		return []T{}, nil
	}
	if err != nil {
		return nil, err
	}
	var items []T
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if items == nil {
		return nil, fmt.Errorf("%s: expected an array", path)
	}
	return items, nil
}

func readInbox(project string) (*watch.Inbox, error) {
	items, err := readWatchArray[watch.InboxItem](filepath.Join(project, "data", "inbox.json"))
	if err != nil {
		return nil, err
	}
	return watch.LoadInbox(items)
}

func lockWatch(project string) (io.Closer, error) {
	for _, name := range []string{"jobs/run.lock", "data"} {
		if err := security.ValidatePathWithinRoot(project, name); err != nil {
			return nil, err
		}
	}
	lease, err := jobs.NewStore(project).Acquire()
	if err != nil {
		return nil, err
	}
	if err := recoverWatch(project); err != nil {
		lease.Close()
		return nil, fmt.Errorf("recover watch: %w", err)
	}
	return lease, nil
}

func watchHistoryPath(project string, saved watch.WatchedSearch) string {
	return filepath.Join(project, "data", "watch-"+saved.Key()+".json")
}

func runWatch(saved watch.WatchedSearch, connector sourceConnector, inputs [][]string, stdout, stderr io.Writer, opts globalOptions) int {
	inbox, err := readInbox(opts.Project)
	if err != nil {
		return writeError(stdout, stderr, opts, 1, "inbox_read_failed", err.Error())
	}
	historyPath := watchHistoryPath(opts.Project, saved)
	history, err := readWatchArray[watch.RefreshRun](historyPath)
	if err != nil {
		return writeError(stdout, stderr, opts, 1, "watch_history_failed", err.Error())
	}
	last, err := watch.History(history).LastSeen(saved)
	if err != nil {
		return writeError(stdout, stderr, opts, 1, "watch_history_failed", err.Error())
	}
	// PaperRecords discards records without library identifiers; they still need review.
	response, err := connector.Search(context.Background(), sources.SourceQuery{Terms: saved.Query, Limit: 25, Filters: map[string]string{}})
	if err != nil {
		event := watch.NewRun(saved).ProvenanceEvent()
		event.Action = "watch.refresh.failed"
		if appendErr := provenance.Append(opts.Project, event); appendErr != nil {
			err = fmt.Errorf("%w; record failure: %v", err, appendErr)
		}
		return writeError(stdout, stderr, opts, 1, "watch_search_failed", err.Error())
	}
	papers := make([]watch.Paper, 0, len(response.Records))
	for _, record := range response.Records {
		if record.Source == "" {
			record.Source = connector.Name()
		}
		papers = append(papers, watch.Snapshot(record, response.RawRef))
	}
	run := watch.Compare(saved, papers, inbox, last)
	run.Wigolo = response.Wigolo
	if err := refreshNotices(opts.Project, &run, inputs); err != nil {
		return writeError(stdout, stderr, opts, 1, "watch_notices_failed", err.Error())
	}
	report, err := watchReport(opts.Project, []watch.History{append(history, run)})
	if err != nil {
		return writeError(stdout, stderr, opts, 1, "watch_impact_failed", err.Error())
	}
	code, err := commitWatch(opts.Project, saved, run, history, inbox.List())
	if err != nil {
		return writeError(stdout, stderr, opts, 1, code, err.Error())
	}
	if opts.JSON {
		// The history retains all observations; report only new project inbox items.
		run.Records = slices.DeleteFunc(run.Records, func(obs watch.Observation) bool { return !obs.InboxAdded })
		return writeJSON(stdout, 0, map[string]any{"run": run, "changes": report.Changes, "impacts": report.Impacts})
	}
	fmt.Fprintf(stdout, "%s: %d new inbox items, %d first observations\n", saved.Name, run.NewCount, run.FirstSeenCount)
	printWatchReport(stdout, report, []watchDiagnostic{{saved.Name, run.Wigolo, run.NoticeCoverage, run.NoticeReview}})
	return 0
}

// The ledger entry is the commit marker. Keep before-images until it is
// appended, so a killed process cannot leave a half-published comparison.
type watchJournal struct {
	RunID                  string
	Search                 watch.WatchedSearch
	Inbox, History         []byte
	InboxMode, HistoryMode os.FileMode
	Checksum               string
}

// A missing before-image means the file did not previously exist. Verify the
// entire journal before interpreting a missing field as an instruction to delete.
func (j watchJournal) checksum() string {
	j.Checksum = ""
	data, _ := json.Marshal(j)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

const pendingWatch = "data/.watch-pending.json"

func commitWatch(project string, saved watch.WatchedSearch, run watch.RefreshRun, history watch.History, items []watch.InboxItem) (string, error) {
	const failed = "watch_store_failed"
	inboxPath := filepath.Join(project, "data", "inbox.json")
	prior, err := captureFileSnapshot(inboxPath)
	if err != nil {
		return failed, err
	}
	historyPath := watchHistoryPath(project, saved)
	previous, err := captureFileSnapshot(historyPath)
	if err != nil {
		return failed, err
	}
	journal := watchJournal{
		RunID: run.RunID, Search: saved, Inbox: prior.data, History: previous.data,
		InboxMode: prior.mode.Perm(), HistoryMode: previous.mode.Perm(),
	}
	journal.Checksum = journal.checksum()
	pending := filepath.Join(project, pendingWatch)
	outputs := []filetxn.Output{}
	for _, entry := range []struct {
		path  string
		value any
	}{{pending, journal}, {inboxPath, items}, {historyPath, append(history, run)}} {
		output, err := jsonFileOutput(entry.path, entry.value)
		if err != nil {
			return failed, err
		}
		output.Mode = 0600
		outputs = append(outputs, output)
	}
	code := failed
	if err := filetxn.ReplaceAllThen(outputs, func() error {
		code = "watch_provenance_failed"
		return provenance.Append(project, run.ProvenanceEvent())
	}); err != nil {
		return code, err
	}
	return failed, os.Remove(pending)
}

func recoverWatch(project string) error {
	path := filepath.Join(project, pendingWatch)
	data, err := filetxn.ReadRegular(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var journal watchJournal
	if err := json.Unmarshal(data, &journal); err != nil {
		return err
	}
	if journal.RunID == "" || journal.Search.Name == "" || journal.Checksum != journal.checksum() {
		return fmt.Errorf("invalid watch journal")
	}
	events, err := provenance.Read(project)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, e := range events {
		if e.Action == "watch.refresh" && e.RunID == journal.RunID {
			return os.Remove(path)
		}
	}
	inbox := fileSnapshot{path: filepath.Join(project, "data", "inbox.json"), data: journal.Inbox, mode: journal.InboxMode.Perm(), existed: journal.Inbox != nil}
	history := fileSnapshot{path: watchHistoryPath(project, journal.Search), data: journal.History, mode: journal.HistoryMode.Perm(), existed: journal.History != nil}
	for _, snapshot := range []fileSnapshot{inbox, history} {
		if _, err := captureFileSnapshot(snapshot.path); err != nil {
			return err
		}
	}
	if err := restoreFileSnapshots(inbox, history); err != nil {
		return err
	}
	return os.Remove(path)
}
