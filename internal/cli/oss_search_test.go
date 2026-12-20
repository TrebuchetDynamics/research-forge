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

	"github.com/TrebuchetDynamics/research-forge/internal/provenance"
)

const githubSearchFixture = `{"items":[{"full_name":"a/review","html_url":"https://github.com/a/review","stargazers_count":7,"forks_count":3,"license":{"spdx_id":"MIT"},"pushed_at":"2025-01-02T00:00:00Z","archived":false,"language":"Go","topics":["review"]}]}`
const gitlabSearchFixture = `[{"path_with_namespace":"b/review","web_url":"https://gitlab.com/b/review","star_count":2,"forks_count":0,"last_activity_at":"2025-01-01T00:00:00Z"}]`

func fakeForges(t *testing.T, github, gitlab string) {
	t.Helper()
	for name, body := range map[string]string{"GITHUB": github, "GITLAB": gitlab} {
		t.Setenv("RFORGE_"+name+"_TOKEN", "")
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path, key := "/search/repositories", "q"
			q := r.URL.Query()
			if name == "GITLAB" {
				path, key = "/api/v4/projects", "search"
				if q.Get("order_by") != "similarity" {
					t.Errorf("order: %s", r.URL)
				}
			}
			if r.Method != "GET" || r.URL.Path != path || q.Get(key) != "systematic review" || q.Get("per_page") != "25" {
				t.Errorf("request: %s %s", r.Method, r.URL)
			}
			if body == "" {
				http.Error(w, "forbidden", 403)
				return
			}
			fmt.Fprint(w, body)
		}))
		t.Cleanup(s.Close)
		t.Setenv("RFORGE_"+name+"_URL", s.URL)
	}
}

func runOSSSearch(t *testing.T, want int, out string, flags ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Execute(append([]string{"oss", "search", "--query", "systematic review", "--out", out}, flags...), &stdout, &stderr)
	if code != want {
		t.Fatalf("exit %d want %d: %s%s", code, want, &stdout, &stderr)
	}
	return stdout.String() + stderr.String()
}

func searchFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestExecuteOSSSearchSavesRecordsAndReceipt(t *testing.T) {
	fakeForges(t, githubSearchFixture, gitlabSearchFixture)
	out := filepath.Join(t.TempDir(), "d")
	runOSSSearch(t, 0, out, "--sources", "github,gitlab")
	lines := strings.Split(strings.TrimSpace(searchFile(t, filepath.Join(out, "repositories.jsonl"))), "\n")
	if len(lines) != 2 {
		t.Fatal(lines)
	}
	for i, want := range []map[string]any{
		{"source": "github", "rank": 1., "host": "github.com", "full_name": "a/review", "url": "https://github.com/a/review", "stars": 7., "license": "MIT", "archived": false, "forks": 3., "language": "Go"},
		{"source": "gitlab", "rank": 1., "host": "gitlab.com", "url": "https://gitlab.com/b/review", "stars": 2., "archived": nil, "forks": 0., "last_activity": "2025-01-01T00:00:00Z"}} {
		var got map[string]any
		if err := json.Unmarshal([]byte(lines[i]), &got); err != nil {
			t.Fatal(err)
		}
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s want %v: %v", k, v, got)
			}
		}
	}
	md := searchFile(t, filepath.Join(out, "repositories.md"))
	if !strings.Contains(md, "a/review") || !strings.Contains(md, "b/review") || strings.Count(md, "| Rank |") != 2 {
		t.Fatal(md)
	}
	_, files, err := provenance.LatestRunOutputs(out, "oss.search")
	if err != nil || len(files) != 2 || files[0].Path != "repositories.jsonl" || files[1].Path != "repositories.md" {
		t.Fatalf("%v %v", files, err)
	}
}

func TestExecuteOSSSearchReportsSourceFailures(t *testing.T) {
	fakeForges(t, "", gitlabSearchFixture)
	out := t.TempDir()
	text := runOSSSearch(t, 0, out)
	data := runOSSSearch(t, 0, out, "--json")
	if !json.Valid([]byte(data)) {
		t.Fatal(data)
	}
	for _, s := range []string{text, data, searchFile(t, filepath.Join(out, "failures.jsonl"))} {
		if !strings.Contains(s, "github") || !strings.Contains(s, "403") {
			t.Fatal(s)
		}
	}
	if !strings.Contains(searchFile(t, filepath.Join(out, "repositories.jsonl")), "b/review") {
		t.Fatal("missing GitLab result")
	}
	fakeForges(t, "", "")
	empty := t.TempDir()
	runOSSSearch(t, 1, empty)
	if files, err := os.ReadDir(empty); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
	fakeForges(t, githubSearchFixture, gitlabSearchFixture)
	runOSSSearch(t, 0, out)
	if _, err := os.Stat(filepath.Join(out, "failures.jsonl")); !os.IsNotExist(err) {
		t.Fatal("stale failure file")
	}
}

func TestOSSSearchSendsTokenOnlyToItsForge(t *testing.T) {
	const secret = "private-fixture-token"
	for _, name := range []string{"GITHUB", "GITLAB"} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			auth := r.Header.Get("Authorization")
			if name == "GITHUB" {
				if auth != "Bearer "+secret {
					t.Error("missing authorization")
				}
				// A misconfigured endpoint may reflect credentials in a successful response.
				fmt.Fprint(w, strings.Replace(githubSearchFixture, `"language"`, `"description":"`+auth+`","language"`, 1))
				return
			}
			if auth != "" || r.Header.Get("PRIVATE-TOKEN") != "lab-fixture" {
				t.Error("incorrect GitLab credentials")
			}
			fmt.Fprint(w, strings.Replace(gitlabSearchFixture, `"star_count"`, `"topics":["lab\u002dfixture"],"star_count"`, 1))
		}))
		t.Cleanup(s.Close)
		t.Setenv("RFORGE_"+name+"_URL", s.URL)
	}
	t.Setenv("RFORGE_GITHUB_TOKEN", secret)
	t.Setenv("RFORGE_GITLAB_TOKEN", "lab-fixture")
	out := t.TempDir()
	check := func(s string) {
		if strings.Contains(s, secret) || strings.Contains(s, "lab-fixture") {
			t.Fatal("token leaked")
		}
	}
	check(runOSSSearch(t, 0, out, "--json"))
	records := searchFile(t, filepath.Join(out, "repositories.jsonl"))
	if !strings.Contains(records, "a/review") || !strings.Contains(records, "b/review") {
		t.Fatal("missing authenticated search result")
	}
	if err := filepath.Walk(out, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			check(searchFile(t, path))
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestOSSSearchReceiptRollback(t *testing.T) {
	fakeForges(t, "", gitlabSearchFixture)
	out := t.TempDir()
	if err := os.WriteFile(filepath.Join(out, "provenance"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	runOSSSearch(t, 1, out)
	if files, err := os.ReadDir(out); err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
}

func TestOSSSearchHelp(t *testing.T) {
	var b bytes.Buffer
	Execute([]string{"help"}, &b, &b)
	if !strings.Contains(b.String(), "rforge oss search --query") {
		t.Fatal("missing oss search help")
	}
}
