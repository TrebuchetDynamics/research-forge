package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/TrebuchetDynamics/research-forge/internal/reviewpkg"
)

func TestExecutePackageArchiveRestoreCompatibility(t *testing.T) {
	project := filepath.Join(t.TempDir(), "demo")
	if code := Execute([]string{"project", "create", project, "--title", "Archive Package"}, ioDiscard{}, ioDiscard{}); code != 0 {
		t.Fatalf("project create code=%d", code)
	}
	writeJSONForCLITest(t, filepath.Join(project, "rforge.lock.json"), map[string]string{"version": "1"})
	writeAuditablePackageInputs(t, project)
	pkgDir := filepath.Join(t.TempDir(), "review.rforgepkg")
	if code := Execute([]string{"--project", project, "package", "create", "--out", pkgDir}, ioDiscard{}, ioDiscard{}); code != 0 {
		t.Fatalf("package create code=%d", code)
	}
	archivePath := filepath.Join(t.TempDir(), "review.rforgepkg.tar")
	var stdout, stderr bytes.Buffer
	if code := Execute([]string{"--json", "package", "archive", pkgDir, archivePath}, &stdout, &stderr); code != 0 {
		t.Fatalf("archive code=%d stderr=%s", code, stderr.String())
	}
	restored := filepath.Join(t.TempDir(), "restored")
	stdout.Reset()
	stderr.Reset()
	if code := Execute([]string{"--json", "package", "restore", archivePath, restored}, &stdout, &stderr); code != 0 {
		t.Fatalf("restore code=%d stderr=%s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := Execute([]string{"--json", "package", "audit", restored}, &stdout, &stderr); code != 0 {
		t.Fatalf("audit restored code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"ok":true`) {
		t.Fatalf("audit stdout=%s", stdout.String())
	}
}

func TestPortablePackageVerification(t *testing.T) {
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	run := func(t *testing.T, want int, args ...string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		if code := Execute(args, &out, &stderr); code != want {
			t.Fatalf("%v: exit %d want %d: %s %s", args, code, want, out.String(), stderr.String())
		}
		return out.String()
	}
	sender, recipient := t.TempDir(), t.TempDir()
	project, pkg := filepath.Join(sender, "project"), filepath.Join(sender, "review")
	archive := filepath.Join(recipient, "review.tar")
	must(t, reviewpkg.WriteArtificialPhotosynthesisFixtureProject(project))
	run(t, 0, "--project", project, "package", "create", "--out", pkg)
	run(t, 0, "package", "archive", pkg, archive)
	must(t, os.RemoveAll(sender))
	t.Chdir(recipient)
	restored := "review"
	run(t, 0, "package", "restore", archive, restored)

	t.Run("primary", func(t *testing.T) {
		out := run(t, 0, "--json", "package", "verify", restored)
		var result struct {
			OK   bool
			Data struct {
				OK     bool
				Verify reviewpkg.AuditReport
			}
		}
		must(t, json.Unmarshal([]byte(out), &result))
		v := result.Data.Verify
		if !result.OK || !result.Data.OK || !v.OK || v.ValidationScope != "audit_only" || v.StatisticalExecution != "not_run" ||
			v.ProvenanceLevel != "unverified" || v.Redactions["excluded"] != 2 || len(v.BlockingReasons) != 0 || v.BlockingReasons == nil || strings.Contains(out, sender) {
			t.Fatalf("unexpected verification: %s", out)
		}
		for _, ref := range []string{"project/rforge.lock.json", "project/data/evidence.items.json", "project/analysis/run1-artifact-manifest.json"} {
			if !slices.Contains(v.ReplayInputs, ref) {
				t.Errorf("missing %s in %v", ref, v.ReplayInputs)
			}
		}
		for _, code := range []string{"checksums", "reference_paths", "content_privacy", "replay_script", "analysis_evidence", "report_claims"} {
			if !slices.ContainsFunc(v.Checks, func(c reviewpkg.AuditCheck) bool { return c.Code == code && c.OK }) {
				t.Errorf("missing passed %s", code)
			}
		}
	})
	t.Run("boundary", func(t *testing.T) {
		// Reject non-regular manifests before opening them (a FIFO could block).
		must(t, os.MkdirAll("invalid/manifest.json", 0700))
		if out := run(t, 1, "--json", "package", "verify", "invalid"); !strings.Contains(out, "manifest: read target is not a regular file") {
			t.Errorf("non-regular manifest: %s", out)
		}
		must(t, os.WriteFile("outside", []byte("outside-marker"), 0600))
		sums, err := os.ReadFile(filepath.Join(restored, "checksums.sha256"))
		must(t, err)
		for _, tc := range []struct{ name, file, value, check string }{
			{"changed", "project/reports/report.md", "changed", "checksums"},
			{"checksum", "checksums.sha256", strings.Replace(string(sums), "\n", " ../outside\n", 1), "checksums"},
			{"missing", "project/rforge.lock.json", "", "referenced_file"},
			{"escape", "manifest.json", `{"redactionReportRef":"../outside"}`, "reference_paths"},
		} {
			run(t, 0, "package", "restore", archive, tc.name)
			path := filepath.Join(tc.name, tc.file)
			if tc.value == "" {
				must(t, os.Remove(path))
			} else {
				must(t, os.WriteFile(path, []byte(tc.value), 0600))
			}
			out := run(t, 1, "--json", "package", "verify", tc.name)
			var result struct {
				OK   bool
				Data struct{ Verify reviewpkg.AuditReport }
			}
			must(t, json.Unmarshal([]byte(out), &result))
			v := result.Data.Verify
			if result.OK || v.OK || strings.Contains(out, "outside-marker") ||
				!slices.ContainsFunc(v.Checks, func(c reviewpkg.AuditCheck) bool { return c.Code == tc.check && !c.OK }) ||
				!slices.ContainsFunc(v.BlockingReasons, func(reason string) bool { return strings.HasPrefix(reason, tc.check+":") }) {
				t.Errorf("%s: %s", tc.name, out)
			}
			if text := run(t, 1, "package", "verify", tc.name); !strings.Contains(text, tc.check) {
				t.Errorf("%s: %s", tc.name, text)
			}
		}
	})
	t.Run("compatibility", func(t *testing.T) {
		// Even the unmodified canonical script must only be inspected.
		must(t, os.WriteFile("rforge", []byte("#!/bin/sh\n: > ran\n"), 0755))
		t.Setenv("PATH", recipient)
		for _, cmd := range []string{"audit", "replay", "verify"} {
			out := run(t, 0, "--json", "package", cmd, restored)
			for _, key := range []string{`"` + cmd + `":{`, `"schemaVersion":"1"`, `"validation_scope":"audit_only"`, `"statistical_execution":"not_run"`} {
				if !strings.Contains(out, key) {
					t.Errorf("%s missing %s", cmd, key)
				}
			}
			if text := run(t, 0, "package", cmd, restored); !strings.Contains(text, "audit only; statistics not run") {
				t.Errorf("%s", text)
			}
		}
		must(t, os.WriteFile(filepath.Join(restored, "replay.sh"), []byte("#!/bin/sh\n: > ran\n"), 0755))
		for _, cmd := range []string{"audit", "replay", "verify"} {
			if text := run(t, 1, "package", cmd, restored); !strings.Contains(text, "replay_script") {
				t.Errorf("%s", text)
			}
		}
		for _, path := range []string{"ran", filepath.Join(restored, "ran")} {
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("package script ran: %v", err)
			}
		}
	})
}
