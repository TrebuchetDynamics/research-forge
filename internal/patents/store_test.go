package patents

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/TrebuchetDynamics/research-forge/internal/provenance"
)

func csvFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "patents.csv")
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestImportPreservesPatentsAndProvenance(t *testing.T) {
	root := t.TempDir()
	input := csvFile(t, fixtureCSV)
	summary, err := Import(root, input, "battery", "test-version")
	if err != nil {
		t.Fatal(err)
	}
	if summary.Imported != 2 || summary.Duplicates != 0 || summary.Total != 2 {
		t.Fatalf("summary=%+v", summary)
	}
	records, err := List(root)
	if err != nil || len(records) != 2 {
		t.Fatalf("records=%+v err=%v", records, err)
	}
	if records[0].PublicationNumber == records[1].PublicationNumber {
		t.Fatal("merged same-title publications")
	}
	ref := records[0].SourceRefs[0]
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(fixtureCSV)))
	if ref.Source != "google-patents" || ref.Metadata["sha256"] != hash || ref.Metadata["query"] != "battery" || ref.Metadata["record"] != "1" || ref.Metadata["imported_at"] == "" || ref.RetrievedAt != "" {
		t.Fatalf("ref=%+v", ref)
	}
	raw, err := os.ReadFile(filepath.Join(root, ref.RawPayloadRef))
	if err != nil || string(raw) != fixtureCSV {
		t.Fatalf("raw=%q err=%v", raw, err)
	}
	events, err := provenance.Read(root)
	if err != nil || len(events) != 1 || events[0].Action != "patents.import" || events[0].Inputs["sha256"] != hash || events[0].Inputs["rforge_version"] != "test-version" {
		t.Fatalf("events=%+v err=%v", events, err)
	}
	if _, err := os.Stat(filepath.Join(root, "data", "library.json")); !os.IsNotExist(err) {
		t.Fatal("patents polluted paper library")
	}
	summary, err = Import(root, input, "battery", "test-version")
	if err != nil || summary.Imported != 0 || summary.Duplicates != 2 || summary.Total != 2 {
		t.Fatalf("repeat summary=%+v err=%v", summary, err)
	}
	records, _ = List(root)
	if len(records[0].SourceRefs) != 1 {
		t.Fatal("identical import duplicated source ref")
	}
	_, err = Import(root, input, "another query", "test-version")
	if err != nil {
		t.Fatal(err)
	}
	records, _ = List(root)
	if len(records[0].SourceRefs) != 2 {
		t.Fatal("new query provenance lost")
	}
}

func TestImportDeduplicatesPublicationNumbersOnly(t *testing.T) {
	root := t.TempDir()
	input := csvFile(t, "id,title\nUS-12345-A1,Title\nUS12345A1,Other title\nUS12345B2,Title\n")
	summary, err := Import(root, input, "query", "test")
	if err != nil || summary.Imported != 2 || summary.Duplicates != 1 {
		t.Fatalf("summary=%+v err=%v", summary, err)
	}
	records, _ := List(root)
	if records[0].Title != "Title" || len(records[0].SourceRefs) != 2 {
		t.Fatalf("record=%+v", records[0])
	}
}

func TestImportRejectsInvalidCSVBeforeWrites(t *testing.T) {
	root := t.TempDir()
	input := csvFile(t, "id,title\nUS123A1,Title\n,Missing ID\n")
	if _, err := Import(root, input, "query", "test"); err == nil {
		t.Fatal("invalid import succeeded")
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("partial import: %v %v", entries, err)
	}
}

func TestImportPreservesExistingFilesOnFailure(t *testing.T) {
	for _, failure := range []string{"corrupt-store", "invalid-record", "null-store", "store-symlink", "raw-conflict", "ledger-directory", "corrupt-ledger"} {
		t.Run(failure, func(t *testing.T) {
			root := t.TempDir()
			input := csvFile(t, fixtureCSV)
			if _, err := Import(root, input, "battery", "test"); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(root, "data", "patents.json")
			ledger := filepath.Join(root, provenance.EventsRelativePath)
			switch failure {
			case "corrupt-store":
				if err := os.WriteFile(path, []byte("{broken"), 0600); err != nil {
					t.Fatal(err)
				}
			case "invalid-record":
				if err := os.WriteFile(path, []byte(`[{}]`), 0600); err != nil {
					t.Fatal(err)
				}
			case "null-store":
				if err := os.WriteFile(path, []byte(`null`), 0600); err != nil {
					t.Fatal(err)
				}
			case "store-symlink":
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				outside := filepath.Join(t.TempDir(), "outside.json")
				if err := os.WriteFile(outside, data, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, path); err != nil {
					t.Skip(err)
				}
			case "raw-conflict":
				hash := fmt.Sprintf("%x", sha256.Sum256([]byte(fixtureCSV)))
				if err := os.WriteFile(filepath.Join(root, "raw", "patents-"+hash+".csv"), []byte("tampered"), 0600); err != nil {
					t.Fatal(err)
				}
			case "ledger-directory":
				if err := os.Remove(ledger); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(ledger, 0700); err != nil {
					t.Fatal(err)
				}
			case "corrupt-ledger":
				if err := os.WriteFile(ledger, []byte("{broken"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Import(root, input, "new query", "test"); err == nil {
				t.Fatal("import succeeded")
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("store changed on failure: %v", err)
			}
		})
	}
}

func TestImportRollsBackNewFilesWhenProvenanceFails(t *testing.T) {
	root := t.TempDir()
	ledger := filepath.Join(root, provenance.EventsRelativePath)
	if err := os.MkdirAll(ledger, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := Import(root, csvFile(t, fixtureCSV), "query", "test"); err == nil {
		t.Fatal("import succeeded")
	}
	if _, err := os.Stat(filepath.Join(root, "data", "patents.json")); !os.IsNotExist(err) {
		t.Fatalf("store survived rollback: %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(root, "raw"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("raw files survived rollback: %v %v", entries, err)
	}
}

func TestListMissingAndCorruptStore(t *testing.T) {
	root := t.TempDir()
	records, err := List(root)
	data, _ := json.Marshal(records)
	if err != nil || string(data) != "[]" {
		t.Fatalf("records=%s err=%v", data, err)
	}
	if _, err := Import(root, csvFile(t, fixtureCSV), " ", "test"); err == nil {
		t.Fatal("accepted blank query")
	}
}
