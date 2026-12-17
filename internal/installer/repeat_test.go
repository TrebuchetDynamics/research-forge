package installer_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExistingPluginProbeFailureDoesNotInstall(t *testing.T) {
	for _, host := range []string{"codex", "claude", "pi", "pi-bolt"} {
		t.Run(host, func(t *testing.T) {
			s := newSandbox(t, host)
			s.seed(host, "research-forge")
			s.failOn(host, "list")
			out, code, log := s.run("--only", host)
			if code == 0 {
				t.Fatalf("ignored failed probe: %s", out)
			}
			for _, action := range []string{" marketplace ", " install ", " plugin add "} {
				wantNotContains(t, log, action, "failed host probe")
			}
			wantContains(t, out, "list", "actionable failure")
		})
	}
}

func TestBrokenHermesLauncher(t *testing.T) {
	s := newSandbox(t, "hermes")
	s.writeScript(filepath.Join(s.bin, "hermes"), "#!/bin/sh\nexit 127\n")
	out, code, _ := s.run()
	if code != 0 {
		t.Fatal(out)
	}
	wantContains(t, out, "hermes", "skip reason")
	wantContains(t, out, "cannot run", "skip reason")
	if out, code, _ = s.run("--only", "hermes"); code == 0 {
		t.Fatalf("explicit request must fail: %s", out)
	}
}

func TestOutputLevelsAndCurrentSkills(t *testing.T) {
	s := newSandbox(t, "pi")
	out, code, _ := s.run("--only", "skills")
	if code != 0 {
		t.Fatal(out)
	}
	wantContains(t, out, "6 public skills", "normal progress")
	out, code, _ = s.run("--only", "skills", "--quiet")
	if code != 0 {
		t.Fatal(out)
	}
	wantContains(t, out, "1 current", "summary")
	for _, noise := range []string{"[1/1]", "Next steps", "Selected:", "Installing public", "current: lit"} {
		wantNotContains(t, out, noise, "quiet rerun")
	}
	out, code, _ = s.run("--only", "pi", "--verbose")
	if code != 0 {
		t.Fatal(out)
	}
	wantContains(t, out, "$ pi list", "verbose detection")
	wantContains(t, out, "$ pi install", "verbose action")
	out, code, _ = s.run("--only", "pi", "--dry-run")
	if code != 0 {
		t.Fatal(out)
	}
	wantNotContains(t, out, "$ pi install", "current package")
	wantContains(t, out, "0 planned", "honest preview")
}

func TestFailedReplacementPreservesEngine(t *testing.T) {
	s := newSandbox(t)
	bin := s.path(".local", "bin", "rforge")
	s.writeScript(bin, fakeRforgeScript)
	s.writeScript(filepath.Join(s.bin, "go"), `#!/bin/sh
printf '%s\n' '#!/bin/sh' 'exit 1' > "$GOBIN/rforge"
chmod +x "$GOBIN/rforge"
`)
	out, code, _ := s.run("--only", "binary", "--from-source")
	if code == 0 {
		t.Fatal(out)
	}
	if data, err := os.ReadFile(bin); err != nil || string(data) != fakeRforgeScript {
		t.Errorf("failed build replaced the working engine: %v", err)
	}
}

func TestPinnedEngineAndUpdate(t *testing.T) {
	s := newSandbox(t)
	s.writeScript(s.path(".local", "bin", "rforge"), fakeRforgeScript+"# existing\n")
	for _, args := range [][]string{{"--version", "v0.2.1"}, {"update"}} {
		if err := os.WriteFile(s.log, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		out, code, log := s.run(append(args, "--only", "binary")...)
		if code != 0 {
			t.Fatal(out)
		}
		wantContains(t, log, "curl ", "explicit release or update")
	}
}

func TestPluginDetailsAndDisabledPreference(t *testing.T) {
	s := newSandbox(t, "claude", "codex")
	s.seed("claude", "research-forge")
	s.seed("codex", "research-forge")
	out, code, _ := s.run("--only", "claude,codex")
	if code != 0 {
		t.Fatal(out)
	}
	wantContains(t, out, "1.2.3", "Claude installed version")
	wantContains(t, out, "2.3.4", "Codex installed version")
	s.writeScript(filepath.Join(s.bin, "codex"), `#!/bin/sh
if [ "$1 $2" != "plugin list" ]; then exit 42; fi
echo '{"installed":[{"pluginId":"research-forge@research-forge","enabled":false}]}'
`)
	out, code, _ = s.run("--only", "codex")
	if code != 0 {
		t.Fatal(out)
	}
	wantContains(t, out, "disabled", "user preference")
}

func TestMenuMultipleTogglesAndUnavailableLauncher(t *testing.T) {
	s := newSandbox(t, "hermes")
	s.writeScript(filepath.Join(s.bin, "hermes"), "#!/bin/sh\nexit 127\n")
	out, code, _ := s.run("--list")
	if code != 0 {
		t.Fatal(out)
	}
	wantContains(t, out, "cannot run", "unusable launcher")
	out, code, _ = s.runInput("n\n1 2\n\n", "--menu")
	if code != 0 {
		t.Fatal(out)
	}
	s.mustExist(".local", "bin", "rforge")
	s.mustExist(".agents", "skills", "research-forge", "SKILL.md")
}

func TestUpdateWithoutChecksumKeepsWorkingEngine(t *testing.T) {
	for _, mode := range []string{"missing", "unlisted"} {
		t.Run(mode, func(t *testing.T) {
			s := newSandbox(t)
			path := filepath.Join(s.fixtures, "checksums.txt")
			if mode == "missing" {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			} else {
				s.writeScript(path, "other asset only\n")
			}
			bin := s.path(".local", "bin", "rforge")
			old := fakeRforgeScript + "# existing version\n"
			s.writeScript(bin, old)
			out, code, _ := s.run("update", "--only", "binary", "--quiet")
			if code == 0 {
				t.Errorf("accepted unverified download: %s", out)
			}
			wantContains(t, out, "checksum", "visible cause")
			if data, err := os.ReadFile(bin); err != nil || string(data) != old {
				t.Error("unverified update replaced the working binary")
			}
		})
	}
}
