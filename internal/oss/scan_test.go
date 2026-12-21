package oss

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteTopicScanMetadataAndAreaReport(t *testing.T) {
	projectPath := t.TempDir()
	registry, err := OpenRegistry(filepath.Join(projectPath, "data", "oss.json"))
	if err != nil {
		t.Fatalf("OpenRegistry returned error: %v", err)
	}
	study, _ := NewRepositoryStudy(RepositoryStudyInput{Name: "owner/repo", Area: "literature tooling"})
	if err := registry.Add(study); err != nil {
		t.Fatalf("Add returned error: %v", err)
	}
	writeScanFixture(t, filepath.Join(projectPath, "opensource", "clones", "owner", "repo"), "README.md", "Deduplication\n")
	scan, err := WriteTopicScan(projectPath, "owner/repo", "deduplication")
	if err != nil {
		t.Fatalf("WriteTopicScan returned error: %v", err)
	}
	if scan.Topic != "deduplication" || scan.Repository != "owner/repo" {
		t.Fatalf("scan = %#v", scan)
	}
	if _, err := os.Stat(scan.Path); err != nil {
		t.Fatalf("missing scan file: %v", err)
	}
	report, err := BuildAreaReport(projectPath, registry, "literature tooling")
	if err != nil {
		t.Fatalf("BuildAreaReport returned error: %v", err)
	}
	if !strings.Contains(report.Markdown, "# OSS report: literature tooling") || !strings.Contains(report.Markdown, "owner/repo") {
		t.Fatalf("report = %s", report.Markdown)
	}
}

func TestOSSAreaReportComparesStudies(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "oss.json")
	// Existing registries have no disposition and persist false even before refresh.
	if err := os.WriteFile(path, []byte(`[
 {"Name":"org/z","Area":"parsers","Archived":false,"Stale":false},
 {"Name":"org/b","Area":"parsers","LicenseSPDX":"MIT","Stars":20,"LastActivityAt":"2024-01-01","Archived":true,"Stale":true,"CloneCommit":"abc123"},
 {"Name":"org/a","Area":"parsers","LicenseSPDX":"ISC","Stars":0,"LastActivityAt":"2026-01-01","MetadataRefreshedAt":"2026-01-02","Archived":false,"Stale":false},
 {"Name":"org/x","Area":"analysis"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	reg, err := OpenRegistry(path)
	if err != nil {
		t.Fatal(err)
	}
	report, err := BuildAreaReport(dir, reg, "parsers")
	if err != nil {
		t.Fatal(err)
	}
	const rows = `| org/a | github.com | ISC | 0 | 2026-01-01 | false | false | unknown | pattern-reference |
| org/b | github.com | MIT | 20 | 2024-01-01 | true | true | abc123 | pattern-reference |
| org/z | github.com | unknown | unknown | unknown | unknown | unknown | unknown | pattern-reference |`
	if !strings.Contains(report.Markdown, rows) || strings.Contains(report.Markdown, "org/x") {
		t.Fatal(report.Markdown)
	}
	all, err := BuildAreaReport(dir, reg, "")
	if err != nil {
		t.Fatal(err)
	}
	first, second, ok := strings.Cut(all.Markdown, "## parsers\n")
	if !ok || !strings.Contains(first, "## analysis\n") || !strings.Contains(first, "org/x") || !strings.Contains(second, rows) {
		t.Fatal(all.Markdown)
	}
}

func TestOSSRegistryRejectsInvalidDisposition(t *testing.T) {
	registry, err := OpenRegistry(filepath.Join(t.TempDir(), "oss.json"))
	if err != nil {
		t.Fatal(err)
	}
	study, err := NewRepositoryStudy(RepositoryStudyInput{Name: "owner/repo"})
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Add(study); err != nil {
		t.Fatal(err)
	}
	if err := registry.SetDisposition(study.Name, "copy", "not allowed"); err == nil {
		t.Fatal("accepted copy")
	}
}
