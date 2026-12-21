package oss

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func writeScanFixture(t *testing.T, root, name, body string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A scan reads the local clone and records where the topic occurs. It keeps
// paths, line numbers and counts only, never the text of the studied project.
func TestWriteTopicScanCountsMatchingLinesInClone(t *testing.T) {
	project := t.TempDir()
	clone := filepath.Join(project, "opensource", "clones", "owner", "repo")
	writeScanFixture(t, clone, "README.md", "Citation screening tool\nUses CITATION managers\nscreening of citation records\n")
	writeScanFixture(t, clone, "src/dedupe.go", "// screening only\n")
	writeScanFixture(t, clone, "docs/guide.md", "citation screening\n")
	writeScanFixture(t, clone, ".git/config", "citation screening\n")
	writeScanFixture(t, clone, "data.bin", "citation screening\x00\x01\n")
	if err := os.Symlink(filepath.Join(clone, "README.md"), filepath.Join(clone, "link.md")); err != nil {
		t.Fatal(err)
	}
	// A file over the size limit and a directory outside the clone are not read.
	writeScanFixture(t, clone, "big.txt", "citation screening\n"+strings.Repeat("x", scanMaxFileBytes))
	outside := t.TempDir()
	writeScanFixture(t, outside, "secret.md", "citation screening\n")
	if err := os.Symlink(outside, filepath.Join(clone, "vendor")); err != nil {
		t.Fatal(err)
	}

	scan, err := WriteTopicScan(project, "owner/repo", "Citation  screening")
	if err != nil {
		t.Fatalf("WriteTopicScan: %v", err)
	}
	if !reflect.DeepEqual(scan.Terms, []string{"citation", "screening"}) {
		t.Errorf("Terms = %v", scan.Terms)
	}
	if scan.FilesScanned != 3 || scan.FilesMatched != 2 {
		t.Errorf("FilesScanned = %d, FilesMatched = %d, want 3 and 2", scan.FilesScanned, scan.FilesMatched)
	}
	want := []TopicMatch{
		{Path: "README.md", Count: 2, Lines: []int{1, 3}},
		{Path: "docs/guide.md", Count: 1, Lines: []int{1}},
	}
	if !reflect.DeepEqual(scan.Matches, want) {
		t.Errorf("Matches = %+v, want %+v", scan.Matches, want)
	}
	saved, err := os.ReadFile(scan.Path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(saved), "managers") || strings.Contains(string(saved), "records") {
		t.Errorf("scan file holds text of the studied project:\n%s", saved)
	}
	// The saved file is meant to be committed: it must not name a local directory.
	if strings.Contains(string(saved), project) || !strings.Contains(string(saved), `"Path": "opensource/scans/owner/repo/citation-screening.json"`) {
		t.Errorf("scan file does not use a project-relative path:\n%s", saved)
	}
	if !strings.Contains(string(saved), `"README.md"`) {
		t.Errorf("scan file does not name the matching path:\n%s", saved)
	}
}

func TestWriteTopicScanRecordsCloneCommit(t *testing.T) {
	project := t.TempDir()
	registry, err := OpenRegistry(filepath.Join(project, "data", "oss.json"))
	if err != nil {
		t.Fatal(err)
	}
	study, _ := NewRepositoryStudy(RepositoryStudyInput{Name: "owner/repo"})
	study.CloneCommit = "0123456789abcdef0123456789abcdef01234567"
	if err := registry.Add(study); err != nil {
		t.Fatal(err)
	}
	writeScanFixture(t, filepath.Join(project, "opensource", "clones", "owner", "repo"), "a.txt", "topic\n")
	scan, err := WriteTopicScan(project, "owner/repo", "topic")
	if err != nil {
		t.Fatal(err)
	}
	if scan.CloneCommit != study.CloneCommit {
		t.Errorf("CloneCommit = %q", scan.CloneCommit)
	}
}

// Without a clone there is nothing to scan. A stub file would read as "no matches".
func TestWriteTopicScanRequiresClone(t *testing.T) {
	project := t.TempDir()
	_, err := WriteTopicScan(project, "owner/repo", "deduplication")
	if !errors.Is(err, ErrNotCloned) {
		t.Fatalf("err = %v, want ErrNotCloned", err)
	}
	if _, statErr := os.Stat(filepath.Join(project, "opensource", "scans")); !os.IsNotExist(statErr) {
		t.Errorf("a scan file was written without a clone: %v", statErr)
	}
}

// Topics that share no ASCII letters must not overwrite one scan file.
func TestWriteTopicScanNamesNonASCIITopicsApart(t *testing.T) {
	project := t.TempDir()
	writeScanFixture(t, filepath.Join(project, "opensource", "clones", "owner", "repo"), "a.txt", "引用\n評価\n")
	first, err := WriteTopicScan(project, "owner/repo", "引用")
	if err != nil {
		t.Fatal(err)
	}
	second, err := WriteTopicScan(project, "owner/repo", "評価")
	if err != nil {
		t.Fatal(err)
	}
	if first.Path == second.Path || first.FilesMatched != 1 || second.FilesMatched != 1 {
		t.Errorf("paths %q and %q, matches %d and %d", first.Path, second.Path, first.FilesMatched, second.FilesMatched)
	}
}

func TestWriteTopicScanNamesMixedScriptTopicsApart(t *testing.T) {
	project := t.TempDir()
	writeScanFixture(t, filepath.Join(project, "opensource", "clones", "owner", "repo"), "a.txt", "screening\ncafé\n")
	paths := map[string]string{}
	for _, topic := range []string{"screening", "引用 screening", "café", "caf"} {
		scan, err := WriteTopicScan(project, "owner/repo", topic)
		if err != nil {
			t.Fatal(err)
		}
		if other, ok := paths[scan.Path]; ok {
			t.Errorf("topics %q and %q share %s", other, topic, scan.Path)
		}
		paths[scan.Path] = topic
	}
	if scan, _ := WriteTopicScan(project, "owner/repo", "Screening"); filepath.Base(scan.Path) != "screening.json" {
		t.Errorf("ASCII topic path = %s, want screening.json", scan.Path)
	}
}

func TestWriteTopicScanSkipsUnreadableDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every directory")
	}
	project := t.TempDir()
	clone := filepath.Join(project, "opensource", "clones", "owner", "repo")
	writeScanFixture(t, clone, "a.txt", "topic\n")
	writeScanFixture(t, clone, "locked/b.txt", "topic\n")
	locked := filepath.Join(clone, "locked")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	scan, err := WriteTopicScan(project, "owner/repo", "topic")
	if err != nil || scan.FilesMatched != 1 {
		t.Errorf("FilesMatched = %d, err = %v; want 1 match and no error", scan.FilesMatched, err)
	}
}

// A scheduler does not start at the same second each day.
func TestNotDueAllowsSchedulerJitter(t *testing.T) {
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	study := OSSRepositoryStudy{RefreshInterval: "daily", MetadataRefreshedAt: now.Add(-24*time.Hour + 5*time.Second).Format(time.RFC3339)}
	if reason := notDue(study, now); reason != "" {
		t.Errorf("a daily study refreshed 23h59m55s ago is skipped: %s", reason)
	}
	study.MetadataRefreshedAt = now.Add(-12 * time.Hour).Format(time.RFC3339)
	if reason := notDue(study, now); !strings.Contains(reason, "not due until") {
		t.Errorf("a daily study refreshed 12h ago is due: %q", reason)
	}
}

// A fetch that reports no activity or archive state must not undo a manual flag.
func TestCopyForgeMetadataKeepsFlagsTheFetchDidNotSet(t *testing.T) {
	before := OSSRepositoryStudy{Name: "owner/repo"}
	after := before
	after.Description = "fetched"
	current := OSSRepositoryStudy{Name: "owner/repo", Stale: true, Archived: true}
	current.copyForgeMetadata(before, after)
	if !current.Stale || !current.Archived || current.Description != "fetched" {
		t.Errorf("after copy: %+v", current)
	}
	after.Archived, before.Archived = false, true
	current.copyForgeMetadata(before, after)
	if current.Archived {
		t.Error("a fetched archive state was not applied")
	}
}
