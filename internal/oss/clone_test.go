package oss

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

type fakeCloneRunner struct {
	calls []CloneRequest
}

func (f *fakeCloneRunner) Clone(ctx context.Context, request CloneRequest) error {
	f.calls = append(f.calls, request)
	return nil
}

func (f *fakeCloneRunner) Head(ctx context.Context, path string) (string, error) {
	return "0123456789abcdef0123456789abcdef01234567", nil
}

func TestCloneRepositoryUsesShallowCloneRunnerAndSafePath(t *testing.T) {
	projectPath := t.TempDir()
	runner := &fakeCloneRunner{}
	result, err := CloneRepository(context.Background(), projectPath, "owner/repo", "https://example.org/owner/repo.git", runner)
	if err != nil {
		t.Fatalf("CloneRepository returned error: %v", err)
	}
	if len(runner.calls) != 1 {
		t.Fatalf("calls = %#v", runner.calls)
	}
	call := runner.calls[0]
	if !call.Shallow || call.Depth != 1 || call.URL != "https://example.org/owner/repo.git" || call.Destination != result.Path {
		t.Fatalf("call = %#v result = %#v", call, result)
	}
	if !reflect.DeepEqual(call.Args(), []string{"clone", "--depth", "1", "https://example.org/owner/repo.git", result.Path}) {
		t.Fatalf("args = %#v", call.Args())
	}
}

func TestGitCloneRunnerClonesLocalFakeRepositoryShallow(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	remote := filepath.Join(t.TempDir(), "remote")
	if err := os.MkdirAll(remote, 0o755); err != nil {
		t.Fatalf("mkdir remote: %v", err)
	}
	runGit(t, remote, "init")
	runGit(t, remote, "config", "user.email", "test@example.org")
	runGit(t, remote, "config", "user.name", "ResearchForge Test")
	if err := os.WriteFile(filepath.Join(remote, "README.md"), []byte("# fake repo\n"), 0o644); err != nil {
		t.Fatalf("write readme: %v", err)
	}
	runGit(t, remote, "add", "README.md")
	runGit(t, remote, "commit", "-m", "initial")

	projectPath := t.TempDir()
	result, err := CloneRepository(context.Background(), projectPath, "owner/repo", remote, GitCloneRunner{})
	if err != nil {
		t.Fatalf("CloneRepository returned error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(result.Path, "README.md")); err != nil {
		t.Fatalf("missing cloned README: %v", err)
	}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = IsolatedGitEnv()
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, output)
	}
}

func TestCloneRepositoryUsesReferenceURL(t *testing.T) {
	const name = "gitlab.com/group/sub/project"
	dir := t.TempDir()
	runner := &fakeCloneRunner{}
	result, err := CloneRepository(context.Background(), dir, name, "", runner)
	if err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 1 {
		t.Fatalf("calls: %v", runner.calls)
	}
	call := runner.calls[0]
	if (call.URL != "https://"+name && call.URL != "https://"+name+".git") || call.Destination != filepath.Join(dir, "opensource", "clones", name) || result.Name != name {
		t.Fatalf("clone: %+v result: %+v", call, result)
	}
}

func TestCloneRepositoryRejectsSymlinkInSubgroup(t *testing.T) {
	project, outside := t.TempDir(), t.TempDir()
	// A previously cloned repository can contain a symlink where a
	// longer reference would place its next subgroup.
	parent := filepath.Join(project, "opensource", "clones", "forge.test", "group", "project")
	if err := os.MkdirAll(parent, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(parent, "sub")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	runner := &fakeCloneRunner{}
	_, err := CloneRepository(context.Background(), project, "forge.test/group/project/sub/repo", "", runner)
	if err == nil || len(runner.calls) != 0 {
		t.Fatalf("clone through subgroup symlink: err=%v calls=%v", err, runner.calls)
	}
	if _, err := os.Stat(filepath.Join(outside, "repo")); !os.IsNotExist(err) {
		t.Fatalf("unexpected destination outside clones: %v", err)
	}
}

func TestCloneRepositoryKeepsCredentialsOutOfResult(t *testing.T) {
	const remote = "https://user:secret@example.org/owner/repo.git?token=secret"
	runner := &fakeCloneRunner{}
	result, err := CloneRepository(context.Background(), t.TempDir(), "owner/repo", remote, runner)
	if err != nil {
		t.Fatal(err)
	}
	if runner.calls[0].URL != remote || result.URL != "https://example.org/owner/repo.git" {
		t.Fatalf("unexpected clone URL in request or result: %+v", result)
	}
}

func TestCloneLicenseIgnoresNonRegularFiles(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("MIT License"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "LICENSE")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.Mkdir(filepath.Join(dir, "LICENSE.md"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "COPYING"), []byte("Apache License"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := DetectLicenseFile(dir); err != nil || got.Kind != "Apache" {
		t.Fatalf("license = %+v, err = %v", got, err)
	}
}
