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
	"testing"
	"time"
)

// forgeFixture serves canned bodies by request URI for every forge and fails
// the test on any other request, so a test proves which requests were made.
func forgeFixture(t *testing.T, routes map[string]string) (string, *[]string, func(int, ...string) string) {
	t.Helper()
	requests := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.RequestURI)
		body, ok := routes[r.RequestURI]
		if !ok || body == "" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, body)
	}))
	t.Cleanup(server.Close)
	for _, source := range []string{"GITHUB", "GITLAB", "CODEBERG"} {
		t.Setenv("RFORGE_"+source+"_URL", server.URL)
		t.Setenv("RFORGE_"+source+"_TOKEN", "")
	}
	dir := t.TempDir()
	return dir, &requests, func(want int, args ...string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		if code := Execute(append([]string{"--project", dir, "oss"}, args...), &out, &stderr); code != want {
			t.Fatalf("%v: exit %d, want %d: %s%s", args, code, want, stderr.String(), out.String())
		}
		return out.String() + stderr.String()
	}
}

const codebergRepo = `{"full_name":"team/project","html_url":"https://codeberg.org/team/project","description":"a forge","stars_count":7,"forks_count":2,"archived":false,"updated_at":"%s","language":"Go","topics":["forge"],"default_branch":"trunk","licenses":["MIT"]}`

func TestExecuteOSSRefreshFetchStoresCodebergMetadata(t *testing.T) {
	updated := time.Now().UTC().AddDate(0, -1, 0).Format(time.RFC3339)
	_, _, run := forgeFixture(t, map[string]string{"/api/v1/repos/team/project": fmt.Sprintf(codebergRepo, updated)})
	const name = "codeberg.org/team/project"
	run(0, "add", name)
	run(0, "refresh", name, "--fetch")
	data := run(0, "list", "--json")
	for _, want := range []string{`"LicenseSPDX":"MIT"`, `"Stars":7`, `"Forks":2`, `"Archived":false`, `"Stale":false`, `"Language":"Go"`, `"DefaultBranch":"trunk"`, `"LastActivityAt":"` + updated + `"`, `"Topics":["forge"]`} {
		if !strings.Contains(data, want) {
			t.Errorf("missing %s: %s", want, data)
		}
	}
}

func TestExecuteOSSSearchCodebergSource(t *testing.T) {
	updated := time.Now().UTC().Format(time.RFC3339)
	_, requests, _ := forgeFixture(t, map[string]string{"/api/v1/repos/search?limit=3&q=forge": `{"ok":true,"data":[` + fmt.Sprintf(codebergRepo, updated) + `]}`})
	out := t.TempDir()
	var stdout, stderr bytes.Buffer
	if code := Execute([]string{"oss", "search", "--query", "forge", "--sources", "codeberg", "--limit", "3", "--out", out}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s%s (requests %v)", code, stdout.String(), stderr.String(), *requests)
	}
	body, err := os.ReadFile(filepath.Join(out, "repositories.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"source":"codeberg"`, `"host":"codeberg.org"`, `"full_name":"team/project"`, `"license":"MIT"`, `"stars":7`, `"rank":1`} {
		if !strings.Contains(string(body), want) {
			t.Errorf("missing %s: %s", want, body)
		}
	}
}

// GitLab reports a lowercase licence key. The study field is an SPDX
// identifier, so the same licence must read the same for every forge.
func TestExecuteOSSRefreshStoresGitLabLicenseAsSPDX(t *testing.T) {
	activity := time.Now().UTC().Format(time.RFC3339)
	_, _, run := forgeFixture(t, map[string]string{
		"/api/v4/projects/group%2Fa?license=true": `{"path_with_namespace":"group/a","license":{"key":"apache-2.0"},"last_activity_at":"` + activity + `"}`,
		"/api/v4/projects/group%2Fb?license=true": `{"path_with_namespace":"group/b","license":{"key":"some-custom-key"},"last_activity_at":"` + activity + `"}`,
	})
	for _, name := range []string{"gitlab.com/group/a", "gitlab.com/group/b"} {
		run(0, "add", name)
		run(0, "refresh", name, "--fetch")
	}
	data := run(0, "list", "--json")
	for _, want := range []string{`"LicenseSPDX":"Apache-2.0"`, `"LicenseSPDX":"some-custom-key"`} {
		if !strings.Contains(data, want) {
			t.Errorf("missing %s: %s", want, data)
		}
	}
}

// One command refreshes every study, so a host scheduler needs no loop. A
// failed or unsupported study must not stop or undo the others.
func TestExecuteOSSRefreshAllFetchesEachSupportedStudy(t *testing.T) {
	activity := time.Now().UTC().Format(time.RFC3339)
	_, requests, run := forgeFixture(t, map[string]string{
		"/repos/owner/a": `{"full_name":"owner/a","license":{"spdx_id":"MIT"},"stargazers_count":5,"pushed_at":"` + activity + `","archived":false}`,
		"/api/v4/projects/group%2Fp?license=true": `{"path_with_namespace":"group/p","license":{"key":"mit"},"star_count":3,"last_activity_at":"` + activity + `"}`,
	})
	for _, name := range []string{"owner/a", "owner/missing", "gitlab.com/group/p", "git.example.org/x/y"} {
		run(0, "add", name)
	}
	text := run(1, "refresh", "--all", "--fetch")
	for _, want := range []string{"refreshed owner/a", "refreshed gitlab.com/group/p", "failed owner/missing", "404", "skipped git.example.org/x/y", "unsupported forge host"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in output:\n%s", want, text)
		}
	}
	if len(*requests) != 3 {
		t.Errorf("requests = %v, want one for each supported study", *requests)
	}
	var result struct {
		Data struct{ Repositories []map[string]any }
	}
	if err := json.Unmarshal([]byte(run(0, "list", "--json")), &result); err != nil {
		t.Fatal(err)
	}
	refreshed := map[string]bool{}
	for _, record := range result.Data.Repositories {
		refreshed[fmt.Sprint(record["Name"])] = record["MetadataRefreshedAt"] != nil
	}
	want := map[string]bool{"owner/a": true, "gitlab.com/group/p": true, "owner/missing": false, "git.example.org/x/y": false}
	for name, state := range want {
		if refreshed[name] != state {
			t.Errorf("%s refreshed = %v, want %v", name, refreshed[name], state)
		}
	}
	// The JSON form carries the same outcome for each study.
	var payload struct {
		Data struct {
			Results []struct{ Name, Status, Detail string }
		}
	}
	if err := json.Unmarshal([]byte(run(1, "refresh", "--all", "--fetch", "--json")), &payload); err != nil || len(payload.Data.Results) != 4 {
		t.Fatalf("json results = %+v, %v", payload, err)
	}
	status := map[string]string{}
	for _, r := range payload.Data.Results {
		status[r.Name] = r.Status
	}
	if status["owner/a"] != "refreshed" || status["owner/missing"] != "failed" || status["git.example.org/x/y"] != "skipped" {
		t.Errorf("statuses = %v", status)
	}
}

func TestExecuteOSSRefreshAllDueSkipsFreshStudies(t *testing.T) {
	now := time.Now().UTC()
	dir, requests, run := forgeFixture(t, map[string]string{
		"/repos/owner/never": `{"full_name":"owner/never","pushed_at":"` + now.Format(time.RFC3339) + `"}`,
		"/repos/owner/old":   `{"full_name":"owner/old","pushed_at":"` + now.Format(time.RFC3339) + `"}`,
	})
	registry := fmt.Sprintf(`[
 {"SchemaVersion":"1","Name":"owner/fresh","Host":"github.com","RefreshInterval":"weekly","MetadataRefreshedAt":%q},
 {"SchemaVersion":"1","Name":"owner/old","Host":"github.com","RefreshInterval":"2d","MetadataRefreshedAt":%q},
 {"SchemaVersion":"1","Name":"owner/never","Host":"github.com","RefreshInterval":"daily"},
 {"SchemaVersion":"1","Name":"owner/manual","Host":"github.com"}]`, now.Add(-time.Hour).Format(time.RFC3339), now.AddDate(0, 0, -3).Format(time.RFC3339))
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "data", "oss.json"), []byte(registry), 0o644); err != nil {
		t.Fatal(err)
	}
	text := run(0, "refresh", "--all", "--fetch", "--due")
	for _, want := range []string{"refreshed owner/never", "refreshed owner/old", "skipped owner/fresh", "not due", "skipped owner/manual", "no refresh interval"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in output:\n%s", want, text)
		}
	}
	if len(*requests) != 2 {
		t.Errorf("requests = %v, want only the two due studies", *requests)
	}
}

func TestExecuteOSSRefreshAllRejectsAmbiguousFlags(t *testing.T) {
	_, requests, run := forgeFixture(t, nil)
	run(0, "add", "owner/a")
	for _, args := range [][]string{
		{"refresh", "--all"},
		{"refresh", "--due", "--fetch"},
		{"refresh", "owner/a", "--all", "--fetch"},
		{"refresh", "--all", "--fetch", "--interval", "daily"},
	} {
		if text := run(2, args...); !strings.Contains(text, "usage") {
			t.Errorf("%v: %s", args, text)
		}
	}
	if len(*requests) != 0 {
		t.Errorf("a rejected command made requests: %v", *requests)
	}
}

// A study added while a long refresh is waiting on the network must survive.
func TestExecuteOSSRefreshAllKeepsStudiesAddedDuringTheRun(t *testing.T) {
	activity := time.Now().UTC().Format(time.RFC3339)
	var dir string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if code := Execute([]string{"--project", dir, "oss", "add", "owner/late"}, new(bytes.Buffer), new(bytes.Buffer)); code != 0 {
			t.Errorf("concurrent oss add exit = %d", code)
		}
		fmt.Fprint(w, `{"full_name":"owner/a","stargazers_count":5,"pushed_at":"`+activity+`"}`)
	}))
	t.Cleanup(server.Close)
	t.Setenv("RFORGE_GITHUB_URL", server.URL)
	t.Setenv("RFORGE_GITHUB_TOKEN", "")
	dir = t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		if code := Execute(append([]string{"--project", dir, "oss"}, args...), &out, &stderr); code != 0 {
			t.Fatalf("%v: exit %d: %s%s", args, code, stderr.String(), out.String())
		}
		return out.String()
	}
	run("add", "owner/a")
	run("refresh", "--all", "--fetch")
	data := run("list", "--json")
	if !strings.Contains(data, `"Name":"owner/late"`) || !strings.Contains(data, `"Stars":5`) {
		t.Errorf("registry lost the study added during the refresh or the refreshed values: %s", data)
	}
}

// An interval that --due cannot read would make a study skip every scheduled run.
func TestExecuteOSSRefreshRejectsUnknownInterval(t *testing.T) {
	_, _, run := forgeFixture(t, nil)
	run(0, "add", "owner/a")
	for _, interval := range []string{"quarterly", "12h", "0d", "99999mo"} {
		if text := run(2, "refresh", "owner/a", "--interval", interval); !strings.Contains(text, "daily, weekly, monthly") {
			t.Errorf("--interval %s: %s", interval, text)
		}
	}
	for _, interval := range []string{"daily", "2w", "6mo"} {
		run(0, "refresh", "owner/a", "--interval", interval)
	}
}
