package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/TrebuchetDynamics/research-forge/internal/jobs"
	"github.com/TrebuchetDynamics/research-forge/internal/provenance"
	"github.com/TrebuchetDynamics/research-forge/internal/watch"
)

func TestWatchRefreshHistory(t *testing.T) {
	const pair = `{"results":[{"id":"https://openalex.org/W1","doi":"https://doi.org/10.0000/A","title":"First study","publication_year":2024},{"id":"W2","title":"Second study"}]}`
	for _, name := range []string{"primary", "boundary", "recovery"} {
		t.Run(name, func(t *testing.T) {
			project := t.TempDir()
			var response atomic.Value
			response.Store(pair)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/works" || r.URL.Query().Get("search") != "solar cells" {
					t.Errorf("unexpected request %s", r.URL)
				}
				fmt.Fprint(w, response.Load())
			}))
			defer server.Close()
			t.Setenv("RFORGE_OPENALEX_URL", server.URL)
			cmd := func(want int, args ...string) string {
				t.Helper()
				var out, stderr bytes.Buffer
				code := Execute(append([]string{"--project", project, "--json"}, args...), &out, &stderr)
				if code != want {
					t.Fatalf("%v exit %d: %s %s", args, code, &out, &stderr)
				}
				return out.String()
			}
			add := func(n string) { cmd(0, "watch", "add", n, "--source", "openalex", "--query", "solar cells") }
			run := func(n string, added, first int) string {
				t.Helper()
				out := cmd(0, "watch", "run", n)
				var reply struct {
					Data struct {
						Run struct {
							NewCount, FirstSeenCount int
							RunID, WatchKey          string
							Records                  []json.RawMessage
						}
					}
				}
				if err := json.Unmarshal([]byte(out), &reply); err != nil {
					t.Fatal(err)
				}
				r := reply.Data.Run
				if r.NewCount != added || len(r.Records) != added || r.FirstSeenCount != first || r.RunID == "" || r.WatchKey == "" {
					t.Fatalf("want %d additions, %d first observations: %s", added, first, out)
				}
				return r.WatchKey
			}
			inbox := filepath.Join(project, "data", "inbox.json")
			read := func(path string) string {
				t.Helper()
				b, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
			write := func(path, s string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(s), 0600); err != nil {
					t.Fatal(err)
				}
			}
			add("solar")
			write(inbox, `[{"ID":"old-paper-1","Title":"old","PDFApproved":true}]`)
			key := run("solar", 2, 2)
			history := filepath.Join(project, "data", "watch-"+key+".json")
			switch name {
			case "primary":
				run("solar", 0, 0)
				out := cmd(0, "inbox")
				for _, s := range []string{"First study", "Second study", "W1", "W2", "old-paper-1", `"PDFApproved":true`, "legacy_unverified"} {
					if !strings.Contains(out, s) {
						t.Fatalf("missing %q: %s", s, out)
					}
				}
				events, err := provenance.Read(project)
				if err != nil || len(events) != 2 || events[0].RunID == events[1].RunID {
					t.Fatalf("events %v %v", events, err)
				}
				h := read(history)
				for _, e := range events {
					if e.RunID == "" || !strings.Contains(h, e.RunID) {
						t.Fatalf("missing run %v", e)
					}
				}
				if strings.Count(h, `"unchanged"`) != 2 {
					t.Fatal(h)
				}
			case "boundary":
				write(inbox, strings.Replace(read(inbox), `"PDFApproved": false`, `"PDFApproved": true`, 1))
				response.Store(strings.Replace(pair, "First study", "Revised study", 1))
				run("solar", 0, 0)
				if !strings.Contains(read(history), `"changed"`) {
					t.Fatal(read(history))
				}
				add("overlap")
				if run("overlap", 0, 2) == key {
					t.Fatal("shared history")
				}
				response.Store(`{"results":[{"id":"W1","doi":"10.0000/different","title":"New identity"},{"title":"Review me"}]}`)
				run("solar", 2, 2)
				run("solar", 0, 0)
				out := cmd(0, "inbox")
				if strings.Count(out, `"PDFApproved":true`) != 2 || strings.Count(out, "Revised study") != 1 || strings.Count(out, "Review me") != 1 || !strings.Contains(out, "needs_review") || strings.Count(out, `"PDFApproved"`) != 5 {
					t.Fatal(out)
				}
			case "recovery":
				before, h := read(inbox), read(history)
				fail := func(reason string) {
					t.Helper()
					out := cmd(1, "watch", "run", "solar")
					if !strings.Contains(out, reason) || read(inbox) != before || read(history) != h {
						t.Fatalf("expected %s with prior state: %s", reason, out)
					}
				}
				response.Store(`{`)
				fail("watch_search_failed")
				events, err := provenance.Read(project)
				if err != nil || len(events) != 2 || events[1].Action != "watch.refresh.failed" {
					t.Fatalf("missing separate attempt: %v %v", events, err)
				}
				write(history, `[{}]`)
				cmd(1, "watch", "run", "solar")
				if read(history) != `[{}]` || read(inbox) != before {
					t.Fatal("malformed history overwritten")
				}
				write(history, h)
				response.Store(pair)
				lease, err := jobs.NewStore(project).Acquire()
				if err != nil {
					t.Fatal(err)
				}
				fail("watch_busy")
				lease.Close()
				write(inbox, "null")
				cmd(1, "watch", "run", "solar")
				if read(inbox) != "null" {
					t.Fatal("malformed inbox overwritten")
				}
				write(inbox, before)
				ledger := filepath.Join(project, provenance.EventsRelativePath)
				prior := read(ledger)
				write(ledger, "{")
				fail("watch_provenance_failed")
				write(ledger, prior)
				run("solar", 0, 0)
			}
		})
	}
}

func TestWatchRejectsUnsafeOrAmbiguousStores(t *testing.T) {
	project := t.TempDir()
	data := filepath.Join(project, "data")
	if err := os.Mkdir(data, 0700); err != nil {
		t.Fatal(err)
	}
	check := func(code string, args ...string) {
		t.Helper()
		var out bytes.Buffer
		if Execute(append([]string{"--json", "--project", project, "watch"}, args...), &out, &out) == 0 || !strings.Contains(out.String(), code) {
			t.Fatalf("%v: expected %s: %s", args, code, &out)
		}
	}
	check("watch_invalid", "add", "../escape", "--source", "openalex", "--query", "cells")
	check("watch_source_unavailable", "add", "web", "--source", "wigolo", "--query", "cells")
	saved := filepath.Join(data, "watched-searches.json")
	const row = `{"Name":"one","Query":"cells","Source":"openalex"}`
	if err := os.WriteFile(saved, []byte("["+row+","+row+"]"), 0600); err != nil {
		t.Fatal(err)
	}
	check("watch_ambiguous", "run", "one")
	check("watch_ambiguous", "add", "one", "--source", "openalex", "--query", "cells")
	if err := os.WriteFile(saved, []byte("["+row+"]"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(saved, filepath.Join(data, "inbox.json")); err != nil {
		t.Fatal(err)
	}
	check("inbox_read_failed", "run", "one")
}

func TestWatchInterruptedCommit(t *testing.T) {
	project := t.TempDir()
	saved := watch.WatchedSearch{Name: "solar", Query: "cells", Source: "openalex"}
	history := filepath.Join(project, "data", "watch-"+saved.Key()+".json")
	inbox := filepath.Join(project, "data", "inbox.json")
	pending := filepath.Join(project, pendingWatch)
	const old = `[{"ID":"approved","Title":"Old","PDFApproved":true}]`
	if err := os.Mkdir(filepath.Dir(inbox), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0640); err != nil {
			t.Fatal(err)
		}
	}
	write(inbox, old)
	write(pending, `{"RunID":"incomplete","Search":{"Name":"solar"}}`)
	var out bytes.Buffer
	args := []string{"--json", "--project", project, "inbox"}
	if Execute(args, &out, &out) == 0 {
		t.Fatalf("accepted incomplete journal: %s", &out)
	}
	if b, err := os.ReadFile(inbox); err != nil || string(b) != old {
		t.Fatalf("damaged prior inbox: %q %v", b, err)
	}
	run := watch.Refresh(saved, nil, watch.NewInbox())
	journal := watchJournal{RunID: run.RunID, Search: saved, Inbox: []byte(old), InboxMode: 0640}
	journal.Checksum = journal.checksum()
	for _, committed := range []bool{false, true} {
		if err := writeJSONFile(pending, journal); err != nil {
			t.Fatal(err)
		}
		write(inbox, `[{"ID":"replacement","Title":"Replacement"}]`)
		write(history, "[]")
		if committed {
			if err := provenance.Append(project, run.ProvenanceEvent()); err != nil {
				t.Fatal(err)
			}
		}
		out.Reset()
		if Execute(args, &out, &out) != 0 || strings.Contains(out.String(), `"PDFApproved":true`) == committed {
			t.Fatalf("committed=%v: %s", committed, &out)
		}
		if _, err := os.Stat(history); os.IsNotExist(err) == committed {
			t.Fatalf("committed=%v, history: %v", committed, err)
		}
		if _, err := os.Stat(pending); !os.IsNotExist(err) {
			t.Fatalf("pending journal: %v", err)
		}
	}
}
