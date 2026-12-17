package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPatentSearchBrowserIsExplicit(t *testing.T) {
	original := openPatentBrowser
	t.Cleanup(func() { openPatentBrowser = original })
	calls := []string{}
	openPatentBrowser = func(u string) error { calls = append(calls, u); return nil }
	query := `solid state battery & "lithium"`
	for _, open := range []bool{false, true} {
		args := []string{"--json", "search", "patents", "--query", query}
		if open {
			args = append(args, "--open")
		}
		out, errOut := new(bytes.Buffer), new(bytes.Buffer)
		if code := Execute(args, out, errOut); code != 0 {
			t.Fatalf("code=%d stdout=%s stderr=%s", code, out, errOut)
		}
		var response struct {
			Data struct {
				URL             string `json:"url"`
				BrowserLaunched bool   `json:"browser_launched"`
				Mode            string `json:"mode"`
			} `json:"data"`
		}
		if err := json.Unmarshal(out.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(response.Data.URL)
		if err != nil || u.Host != "patents.google.com" || u.Query().Get("q") != query || response.Data.BrowserLaunched != open || response.Data.Mode != "browser-assisted" {
			t.Fatalf("response=%s err=%v", out, err)
		}
		if !open && len(calls) != 0 {
			t.Fatal("launched browser without --open")
		}
	}
	if len(calls) != 1 {
		t.Fatalf("browser launches=%v", calls)
	}
}

func TestPatentSearchBrowserFailureGivesManualURL(t *testing.T) {
	original := openPatentBrowser
	t.Cleanup(func() { openPatentBrowser = original })
	openPatentBrowser = func(string) error { return errors.New("no desktop") }
	out, errOut := new(bytes.Buffer), new(bytes.Buffer)
	code := Execute([]string{"search", "patents", "--query", "battery", "--open"}, out, errOut)
	if code == 0 || !strings.Contains(errOut.String(), "https://patents.google.com/?q=battery") {
		t.Fatalf("code=%d stdout=%s stderr=%s", code, out, errOut)
	}
}

func TestPatentBrowserCommandUsesArgumentsNotShell(t *testing.T) {
	for system, want := range map[string][]string{
		"linux":   {"xdg-open", "https://patents.google.com/?q=battery"},
		"darwin":  {"open", "https://patents.google.com/?q=battery"},
		"windows": {"rundll32", "url.dll,FileProtocolHandler", "https://patents.google.com/?q=battery"},
	} {
		command, err := patentBrowserArgs(system, want[len(want)-1])
		if err != nil || !reflect.DeepEqual(command, want) {
			t.Fatalf("%s args=%v err=%v", system, command, err)
		}
	}
	if _, err := patentBrowserArgs("unsupported", "https://patents.google.com/"); err == nil {
		t.Fatal("unsupported platform succeeded")
	}
}

func TestPatentCSVImportAndLibraryList(t *testing.T) {
	root := t.TempDir()
	csvPath := filepath.Join(t.TempDir(), "patents.csv")
	if err := os.WriteFile(csvPath, []byte("id,title,assignee,inventor/author,publication date,result link\nUS-12345-B2,Battery,Example Co,Jane Doe,2024-01-02,https://patents.google.com/patent/US12345B2/en\n"), 0600); err != nil {
		t.Fatal(err)
	}
	out, errOut := new(bytes.Buffer), new(bytes.Buffer)
	args := []string{"--project", root, "--json", "search", "patents", "import", "--csv", csvPath, "--query", "battery"}
	if code := Execute(args, out, errOut); code != 0 || !strings.Contains(out.String(), `"imported":1`) {
		t.Fatalf("code=%d stdout=%s stderr=%s", code, out, errOut)
	}
	out.Reset()
	if code := Execute([]string{"--project", root, "--json", "library", "patents"}, out, errOut); code != 0 || !strings.Contains(out.String(), `"publication_number":"US12345B2"`) || !strings.Contains(out.String(), `"assignee":"Example Co"`) {
		t.Fatalf("code=%d stdout=%s stderr=%s", code, out, errOut)
	}
	out.Reset()
	if code := Execute([]string{"--project", root, "library", "patents"}, out, errOut); code != 0 || !strings.Contains(out.String(), "US12345B2\tBattery") {
		t.Fatalf("code=%d stdout=%s stderr=%s", code, out, errOut)
	}
}

func TestPatentCommandRejectsInvalidArguments(t *testing.T) {
	root := t.TempDir()
	for _, args := range [][]string{
		{"search", "patents"}, {"search", "patents", "--query", " "}, {"search", "patents", "--query", "battery", "--limit", "5"},
		{"search", "patents", "--query", "battery", "extra"}, {"search", "patents", "--open"},
		{"search", "patents", "import", "--csv", "missing.csv", "--query", "battery"},
		{"--project", root, "search", "patents", "import", "--csv", "missing.csv"},
		{"--project", root, "search", "patents", "import", "--query", "battery"},
		{"--project", root, "search", "patents", "import", "--csv", "missing.csv", "--query", "battery", "--open"},
		{"library", "patents"}, {"--project", root, "library", "patents", "extra"},
	} {
		out, errOut := new(bytes.Buffer), new(bytes.Buffer)
		if code := Execute(args, out, errOut); code != 2 {
			t.Fatalf("args=%v code=%d stdout=%s stderr=%s", args, code, out, errOut)
		}
	}
}

func TestPatentCommandReportsIOErrors(t *testing.T) {
	root := t.TempDir()
	out, errOut := new(bytes.Buffer), new(bytes.Buffer)
	if code := Execute([]string{"--project", root, "search", "patents", "import", "--csv", "missing.csv", "--query", "battery"}, out, errOut); code != 1 {
		t.Fatalf("code=%d stdout=%s stderr=%s", code, out, errOut)
	}
	if err := os.MkdirAll(filepath.Join(root, "data"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "data", "patents.json"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if code := Execute([]string{"--project", root, "library", "patents"}, out, errOut); code != 1 {
		t.Fatalf("code=%d stdout=%s stderr=%s", code, out, errOut)
	}
}

func TestPatentHelpIsDiscoverable(t *testing.T) {
	out := new(bytes.Buffer)
	if code := Execute([]string{"help"}, out, new(bytes.Buffer)); code != 0 {
		t.Fatal(code)
	}
	for _, text := range []string{"search patents --query", "search patents import --csv", "library patents"} {
		if !strings.Contains(out.String(), text) {
			t.Fatalf("missing help for %s", text)
		}
	}
}
