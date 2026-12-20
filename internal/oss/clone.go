package oss

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
)

// repositoryLocatingGitEnv are the variables Git exports to hooks and that
// redirect a git subprocess to another repository, work tree or index.
var repositoryLocatingGitEnv = []string{
	"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR",
	"GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
	"GIT_NAMESPACE", "GIT_PREFIX",
}

// IsolatedGitEnv returns the current environment without the variables that
// would make a git subprocess act on the caller's repository (for example when
// rforge runs inside a Git hook of a linked worktree).
func IsolatedGitEnv() []string {
	env := os.Environ()
	kept := env[:0:0]
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		drop := false
		for _, blocked := range repositoryLocatingGitEnv {
			if name == blocked {
				drop = true
				break
			}
		}
		if !drop {
			kept = append(kept, entry)
		}
	}
	return kept
}

// CloneRequest describes a deterministic shallow repository clone operation.
type CloneRequest struct {
	URL         string
	Destination string
	Shallow     bool
	Depth       int
}

// Args renders git clone arguments without invoking a shell.
func (r CloneRequest) Args() []string {
	args := []string{"clone"}
	if r.Shallow {
		args = append(args, "--depth", fmt.Sprintf("%d", r.Depth))
	}
	args = append(args, r.URL, r.Destination)
	return args
}

// CloneRunner runs a repository clone through an injectable boundary.
type CloneRunner interface {
	Clone(context.Context, CloneRequest) error
	Head(context.Context, string) (string, error)
}

// GitCloneRunner runs git clone directly without shell interpolation.
type GitCloneRunner struct{}

// Clone executes git clone for the request.
func (GitCloneRunner) Clone(ctx context.Context, request CloneRequest) error {
	cmd := exec.CommandContext(ctx, "git", request.Args()...)
	cmd.Env = IsolatedGitEnv()
	cmd.Stdout = nil
	cmd.Stderr = nil
	return cmd.Run()
}

// Head returns the revision checked out in the clone.
func (GitCloneRunner) Head(ctx context.Context, path string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "HEAD")
	cmd.Dir = path
	cmd.Env = IsolatedGitEnv()
	output, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("read clone HEAD: %w", err)
	}
	return strings.TrimSpace(string(output)), nil
}

// CloneResult describes a completed local clone registration.
type CloneResult struct {
	Name    string
	Path    string
	URL     string
	Commit  string
	License string
}

// CloneRepository resolves a safe clone path and invokes the provided shallow clone runner.
func CloneRepository(ctx context.Context, projectPath, name, remoteURL string, runner CloneRunner) (CloneResult, error) {
	if runner == nil {
		return CloneResult{}, fmt.Errorf("clone runner is required")
	}
	study, err := NewRepositoryStudy(RepositoryStudyInput{Name: name})
	if err != nil {
		return CloneResult{}, err
	}
	if remoteURL == "" {
		remoteURL = study.URL + ".git"
	}
	path, err := study.resolveClonePath(projectPath)
	if err != nil {
		return CloneResult{}, err
	}
	if err := os.MkdirAll(path, 0o755); err != nil {
		return CloneResult{}, err
	}
	request := CloneRequest{URL: remoteURL, Destination: path, Shallow: true, Depth: 1}
	if err := runner.Clone(ctx, request); err != nil {
		return CloneResult{}, err
	}
	commit, err := runner.Head(ctx, path)
	if err != nil {
		return CloneResult{}, err
	}
	license, err := DetectLicenseFile(path)
	if err != nil {
		return CloneResult{}, err
	}
	return CloneResult{Name: study.Name, Path: path, URL: studyCloneURL(remoteURL), Commit: commit, License: license.Kind}, nil
}

// Keep HTTP credentials and signed query parameters out of CLI output and the registry.
func studyCloneURL(remote string) string {
	scheme, _, ok := strings.Cut(remote, "://")
	if !ok || (!strings.EqualFold(scheme, "https") && !strings.EqualFold(scheme, "http")) {
		return remote
	}
	u, err := url.Parse(remote)
	if err != nil {
		return ""
	}
	u.User = nil
	u.RawQuery, u.Fragment, u.ForceQuery = "", "", false
	return u.String()
}
