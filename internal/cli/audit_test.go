package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TrebuchetDynamics/research-forge/internal/oss"
)

func TestPaperImplementationAudit(t *testing.T) {
	dir, repo, other := t.TempDir(), t.TempDir(), t.TempDir()
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git := func(dir string, args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = dir
		cmd.Env = append(oss.IsolatedGitEnv(), "GIT_AUTHOR_DATE=2001-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2001-01-01T00:00:00Z")
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, b)
		}
		return strings.TrimSpace(string(b))
	}
	git(other, "init")
	git(repo, "init")
	config := filepath.Join(repo, "config.json")
	write(filepath.Join(repo, "large"), strings.Repeat("0", (1<<20)+1))
	write(config, "{\n\"lr\":0.0001,\n\"batch\":32\n}")
	write(filepath.Join(repo, "default"), "# size\n32\n")
	if err := os.Symlink("config.json", filepath.Join(repo, "link")); err != nil {
		t.Fatal(err)
	}
	commit := func() {
		git(repo, "add", ".")
		git(repo, "-c", "user.name=Fixture", "-c", "user.email=test@example.org", "-c", "commit.gpgsign=false", "commit", "-m", "fixture")
	}
	commit()
	rev := git(repo, "rev-parse", "HEAD")
	blob := git(repo, "rev-parse", "HEAD:config.json")
	write(config, "{}")
	commit()
	write(config, "dirty")
	input, record, mapping, paper := filepath.Join(dir, "input.json"), filepath.Join(dir, "record.json"), filepath.Join(dir, "map.json"), filepath.Join(dir, "paper.txt")
	text := "rate 0.001 batch 32 larger rate 0.0015"
	write(paper, text)
	req := func(value string, start int) string {
		return fmt.Sprintf(`{"field":"parameters","reported_value":%s,"source":"paper","status":"reported","paper_locator":{"path":"paper.txt","start":%d,"end":%d,"excerpt_hash":"%x"},"evidence_hash":"%x"}`, value, start, start+len(value), sha256.Sum256([]byte(value)), sha256.Sum256([]byte(text)))
	}
	write(input, `{"version":1,"paper_id":"p","results":[{"id":"r","requirements":[`+req("0.001", strings.Index(text, "0.001"))+","+req("32", strings.Index(text, "32"))+`]}]}`)
	run := func(t *testing.T, ok bool, args ...string) string {
		t.Helper()
		var out, errs bytes.Buffer
		code := Execute(args, &out, &errs)
		if (code == 0) != ok {
			t.Fatalf("%v: exit %d %s %s", args, code, &out, &errs)
		}
		return out.String() + errs.String()
	}
	run(t, true, "replicate", "--input", input, "--record-out", record)
	const rate = `{"result_id":"r","field":"parameters","expected":"0.001","path":"config.json","pointer":"/lr","unit":""}`
	const batch = `{"result_id":"r","field":"parameters","expected":"32","path":"default","start_line":2,"end_line":2,"unit":""}`
	audit := func(t *testing.T, ok bool, pin, bindings string, flags ...string) string {
		t.Helper()
		write(mapping, `{"paper_id":"p","mapped_by":"Ada","bindings":[`+bindings+`]}`)
		return run(t, ok, append([]string{"audit", "paper", "--input", record, "--map", mapping, "--repo", repo, "--rev", pin}, flags...)...)
	}
	t.Run("primary", func(t *testing.T) {
		md := audit(t, true, rev, rate+","+batch)
		for _, want := range []string{"**mismatch**", "**match**", "0.001", "0.0001", "32", "Ada", rev, blob, "config.json:2", "paper.txt[5:10]", "default:2"} {
			if !strings.Contains(md, want) {
				t.Errorf("missing %s: %s", want, md)
			}
		}
		raw := audit(t, true, rev, rate+","+batch, "--json")
		var env struct {
			Data struct{ Observations []struct{ Status string } }
		}
		if json.Unmarshal([]byte(raw), &env) != nil || len(env.Data.Observations) != 2 || env.Data.Observations[0].Status != "mismatch" || env.Data.Observations[1].Status != "match" {
			t.Fatal(raw)
		}
		write(config, "edited")
		if audit(t, true, rev, rate+","+batch, "--json") != raw {
			t.Fatal("read dirty worktree")
		}
	})
	t.Run("boundary", func(t *testing.T) {
		for _, tc := range []struct{ binding, want string }{
			{strings.Replace(rate, "parameters", "split", 1), "missing"},
			{strings.Replace(strings.Replace(rate, "parameters", "result_artifacts", 1), "config.json", "absent", 1), "missing file"},
			{rate + "," + strings.Replace(rate, "/lr", "/batch", 1), "ambiguous"},
			{strings.Replace(rate, `"unit":""`, `"unit":"ms"`, 1), "different or unspecified unit"},
			{strings.Replace(rate, "/lr", "/split", 1), "missing"},
			{strings.Replace(rate, "0.001", "0.01", 1), "unresolved"},
			{strings.Replace(rate, "config.json", "*.json", 1), "missing file"},
		} {
			for _, flag := range [][]string{nil, {"--json"}} {
				got := audit(t, true, rev, tc.binding, flag...)
				if strings.Contains(got, "mismatch") || !strings.Contains(got, tc.want) {
					t.Error(got)
				}
			}
		}
		// Both hashes are correct, but this span clips the last digit of 0.0015.
		clipped := req("0.001", strings.Index(text, "0.0015"))
		clippedInput := filepath.Join(dir, "clipped.json")
		write(clippedInput, `{"version":1,"paper_id":"p","results":[{"id":"r","requirements":[`+clipped+`]}]}`)
		run(t, true, "replicate", "--input", clippedInput, "--record-out", record)
		if got := audit(t, true, rev, rate, "--json"); strings.Contains(got, "reported_value") || !strings.Contains(got, "unresolved") {
			t.Fatal(got)
		}
		run(t, true, "replicate", "--input", input, "--record-out", record)
		write(paper, text+"!")
		defer write(paper, text)
		got := audit(t, true, rev, rate, "--json")
		if strings.Contains(got, "reported_value") || !strings.Contains(got, "missing") {
			t.Fatal(got)
		}
	})
	t.Run("compatibility", func(t *testing.T) {
		snapshot := func() string {
			return git(repo, "diff", "HEAD") + git(repo, "status", "--porcelain") + git(repo, "rev-parse", "HEAD") + git(other, "status", "--porcelain")
		}
		before := snapshot()
		t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
		t.Setenv("GIT_WORK_TREE", other)
		t.Setenv("GIT_INDEX_FILE", filepath.Join(other, ".git", "index"))
		audit(t, true, rev, rate)
		for _, path := range []string{"../config.json", "link", "link/file", "large"} {
			audit(t, false, rev, strings.Replace(rate, "config.json", path, 1))
		}
		audit(t, false, "HEAD", rate)
		audit(t, false, strings.Repeat("0", 40), rate)
		if snapshot() != before {
			t.Fatal("repository changed")
		}
	})
}
