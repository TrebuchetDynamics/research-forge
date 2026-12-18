package research

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/TrebuchetDynamics/research-forge/internal/oss"
)

type auditRepo string

// Pin the Git directory too: never discover a parent repository or let a
// partial clone contact a remote to resolve missing objects.
func (r auditRepo) git(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"--git-dir=.git", "--no-replace-objects", "-c", "core.hooksPath=" + os.DevNull}, args...)...)
	cmd.Dir = string(r)
	for _, v := range oss.IsolatedGitEnv() {
		if !strings.HasPrefix(v, "GIT_") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_LITERAL_PATHSPECS=1", "GIT_ALLOW_PROTOCOL=", "GIT_NO_LAZY_FETCH=1", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s failed in local repository: %w", args[0], err)
	}
	return data, nil
}

var fullOID = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

func (r auditRepo) verify(rev string) error {
	if !fullOID.MatchString(rev) {
		return fmt.Errorf("--rev requires a full lowercase commit hash")
	}
	id, err := r.git("rev-parse", "--verify", rev+"^{commit}")
	if err != nil || strings.TrimSpace(string(id)) != rev {
		return fmt.Errorf("--rev does not resolve to a full local commit")
	}
	return nil
}

const maxAuditBlob = 1 << 20

func (r auditRepo) blob(rev, path string) (string, []byte, error) {
	if !fs.ValidPath(path) || path == "." || strings.ContainsAny(path, "\\:\x00\r\n") {
		return "", nil, fmt.Errorf("expected a relative tracked path: %q", path)
	}
	tree := rev
	parts := strings.Split(path, "/")
	for i, name := range parts {
		entry, err := r.git("ls-tree", "-z", "-l", tree, "--", name)
		if err != nil || len(entry) == 0 {
			return "", nil, err
		}
		header, actual, _ := strings.Cut(string(entry), "\t")
		fields := strings.Fields(header)
		if actual != name+"\x00" || len(fields) != 4 || !fullOID.MatchString(fields[2]) {
			return "", nil, fmt.Errorf("unexpected Git entry for %q", path)
		}
		if i < len(parts)-1 && fields[0] == "040000" && fields[1] == "tree" {
			tree = fields[2]
			continue
		}
		if i != len(parts)-1 || (fields[0] != "100644" && fields[0] != "100755") || fields[1] != "blob" {
			return "", nil, fmt.Errorf("%q must name a regular tracked blob without symlinks or submodules", path)
		}
		size, err := strconv.Atoi(fields[3])
		if err != nil || size < 0 || size > maxAuditBlob {
			return "", nil, fmt.Errorf("%q unavailable or exceeds 1 MiB blob limit", path)
		}
		data, err := r.git("cat-file", "blob", fields[2])
		return fields[2], data, err
	}
	return "", nil, fmt.Errorf("invalid path %q", path)
}
