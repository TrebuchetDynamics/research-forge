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

func refreshFixture(t *testing.T, uri, body string) (string, func(int, ...string) string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.RequestURI != uri {
			t.Errorf("unexpected request %s %s", r.Method, r.RequestURI)
		}
		if body == "" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, body)
	}))
	t.Cleanup(server.Close)
	for _, source := range []string{"GITHUB", "GITLAB"} {
		t.Setenv("RFORGE_"+source+"_URL", server.URL)
		t.Setenv("RFORGE_"+source+"_TOKEN", "")
	}
	dir := t.TempDir()
	return dir, func(want int, args ...string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		if code := Execute(append([]string{"--project", dir, "oss"}, args...), &out, &stderr); code != want {
			t.Fatalf("%v: exit %d, want %d: %s%s", args, code, want, stderr.String(), out.String())
		}
		return out.String() + stderr.String()
	}
}

func TestExecuteOSSRefreshFetchStoresGitHubMetadata(t *testing.T) {
	pushed := time.Now().UTC().AddDate(0, -6, 0).Format(time.RFC3339)
	_, run := refreshFixture(t, "/repos/owner/repo", `{"full_name":"owner/repo","description":"tools","license":{"spdx_id":"MIT"},"stargazers_count":120,"forks_count":0,"pushed_at":"`+pushed+`","archived":true,"default_branch":"main","language":"Go","topics":["review"]}`)
	run(0, "add", "owner/repo")
	run(0, "refresh", "owner/repo", "--interval", "daily", "--stale")
	run(0, "refresh", "owner/repo", "--fetch")
	data := run(0, "list", "--json")
	var result struct {
		Data struct{ Repositories []map[string]any }
	}
	if err := json.Unmarshal([]byte(data), &result); err != nil || len(result.Data.Repositories) != 1 {
		t.Fatal(data)
	}
	record := result.Data.Repositories[0]
	for key, want := range map[string]any{
		"Description": "tools", "LicenseSPDX": "MIT", "Stars": 120.0, "Forks": 0.0,
		"LastActivityAt": pushed, "Archived": true, "Stale": false,
		"DefaultBranch": "main", "Language": "Go", "RefreshInterval": "daily",
	} {
		if record[key] != want {
			t.Errorf("%s: got %v, want %v", key, record[key], want)
		}
	}
	if stamp, err := time.Parse(time.RFC3339, fmt.Sprint(record["MetadataRefreshedAt"])); err != nil || stamp.IsZero() || !strings.Contains(data, `"Topics":["review"]`) {
		t.Fatal(data)
	}
	run(0, "refresh", "owner/repo", "--fetch", "--stale-after", "3mo")
	if data := run(0, "list", "--json"); !strings.Contains(data, `"Stale":true`) {
		t.Fatal(data)
	}
}

func TestExecuteOSSRefreshFetchStoresGitLabMetadataAndStale(t *testing.T) {
	activity := time.Now().UTC().AddDate(-3, 0, 0).Format(time.RFC3339)
	_, run := refreshFixture(t, "/api/v4/projects/group%2Fsub%2Fproject?license=true", `{"path_with_namespace":"group/sub/project","license":{"key":"mit"},"last_activity_at":"`+activity+`"}`)
	const name = "gitlab.com/group/sub/project"
	run(0, "add", name)
	run(0, "refresh", name, "--archived")
	run(0, "refresh", name, "--fetch", "--stale-after", "18mo")
	data := run(0, "list", "--json")
	for _, want := range []string{`"LicenseSPDX":"MIT"`, `"Stale":true`, `"Archived":true`, `"LastActivityAt":"` + activity + `"`} {
		if !strings.Contains(data, want) {
			t.Errorf("missing %s: %s", want, data)
		}
	}
}

func TestExecuteOSSRefreshFetchFailureKeepsRegistry(t *testing.T) {
	dir, run := refreshFixture(t, "/repos/owner/missing", "")
	read := func() []byte {
		data, err := os.ReadFile(filepath.Join(dir, "data", "oss.json"))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	for _, tc := range []struct{ name, message string }{{"git.example.org/team/project", "git.example.org"}, {"owner/missing", "404"}} {
		run(0, "add", tc.name)
		before := read()
		if msg := run(1, "refresh", tc.name, "--fetch"); !strings.Contains(msg, tc.message) || !bytes.Equal(before, read()) {
			t.Fatalf("%s: %s, registry %s", tc.name, msg, read())
		}
	}
}
