# Installation

`install.sh` is the single installation entry point. It installs ResearchForge
for the **current user**: the `rforge` engine, the public agent skills, and the
native Claude Code, Codex, Pi, Pi-Bolt and Hermes integrations. Nothing is installed
system-wide, no step needs `sudo`, and no unrelated host configuration is
changed.

```sh
curl -fsSL https://raw.githubusercontent.com/TrebuchetDynamics/research-forge/main/install.sh | bash
```

From a checkout, `./install.sh` does the same and prefers the local skill copies:

```sh
git clone https://github.com/TrebuchetDynamics/research-forge
cd research-forge
./install.sh
```

Run `./install.sh --list` to check which hosts are available. A normal run shows
progress and a summary. Use `--verbose` to see host probes, commands and live
output, or `--quiet` for the summary and errors. Combine `--verbose` with
`--dry-run` to see how the installer decides what to change.

You can rerun `./install.sh` after an interruption. It checks the engine and
host registrations, installs missing components and compares skill files
before copying them. The summary marks working installations as `current`.
This means they satisfy the installer checks. Use `./install.sh update` to
request newer releases and plugin versions.

## What gets installed

| Component | Key | Installed to | Notes |
| --- | --- | --- | --- |
| Engine | `binary` | `~/.local/bin/rforge` | Release binary by default; verified against the release checksums |
| Public skills | `skills` | `~/.agents/skills/<name>/SKILL.md` | Generic Agent Skills scope: `research-forge`, `lit`, `paper`, `brief`, `compare`, `replicate` |
| Claude Code | `claude` | Claude's user plugin scope | `claude plugin marketplace add` + `claude plugin install` |
| Codex | `codex` | Codex's user plugin scope | `codex plugin marketplace add` + `codex plugin add` |
| Pi | `pi` | Pi user packages | `pi install git:github.com/TrebuchetDynamics/research-forge` |
| Pi-Bolt | `pi-bolt` | Pi user packages | `pi-bolt install git:github.com/TrebuchetDynamics/research-forge` |
| Hermes | `hermes` | Current Hermes profile | `hermes plugins install` + `hermes plugins enable` |

Only the six public research skills are installed. The repository's developer
`*-tdd` skills are never published to user scope.

After installing a host integration, open a new host session so it discovers the
skills. Available components are installed by default; a host whose CLI is absent
is reported as skipped and does not fail the run. Claude Code and Codex
plugin detection uses Node.js to read the host's JSON listing. The installer
leaves disabled Claude Code and Codex plugins disabled. A failed listing
stops that component before installation so existing settings stay intact.

Pi and Pi-Bolt normally share the same user packages. When both are selected,
the installer checks the second host and skips a redundant installation or
update. To use Pi-Bolt alone, run `./install.sh --only binary,pi-bolt`.
The installer also accepts `pibolt` as a component name and executable.

## Choose by intent

Most people want one of three things. A profile selects the components for that
intent, so you do not have to know the component names first:

| You want | Command | Installs |
| --- | --- | --- |
| `rforge` commands in your shell | `./install.sh --for cli` | the engine only |
| the research skills in your agent | `./install.sh --for skills` | public skills plus each installed host's plugin |
| typed MCP tools in your agent | `./install.sh --for mcp` | the engine plus host plugin/MCP registration |
| everything | `./install.sh --for all` | both (this is the default) |

Native plugins deliver skills and MCP registration together, so `skills` and
`mcp` differ mainly in whether the engine is installed: the skill works without
it, MCP tool calls need it. `--for mcp` also leaves the generic `~/.agents/skills`
copy alone because the plugins already provide those skills. With no host CLI
installed, `--for mcp` installs the engine for a manual stdio client entry; see
[MCP setup](./cli.md#mcp-stdio-server).

A profile is a convenience selection, not a per-component demand: a host whose
CLI is absent is skipped rather than failing the run, exactly like the default
suite. Combine a profile with `--skip` to drop a host, and use `--only` instead
when you want to name components yourself.

```sh
./install.sh --for mcp --skip codex
./install.sh --for cli --dry-run
```

## Choose components

```sh
./install.sh --list                        # components and availability
./install.sh --menu                        # interactive selection (needs a terminal)
./install.sh --only binary,skills          # exactly these
./install.sh --only binary,skills,hermes   # engine, skills, Hermes plugin
./install.sh --skip codex                  # everything else
./install.sh --all                         # every available component (default)
```

`--menu` lists the components with a checkbox; toggle them by number, `a` selects
all, `n` none, and Enter installs. Without a terminal, use `--only` or `--skip`.

## Engine options

The previous binary installer options keep working:

```sh
./install.sh --only binary                          # install a missing or incompatible engine
./install.sh --only binary --version v0.2.1        # a specific release
./install.sh --only binary --dir ~/bin              # a different directory
./install.sh --only binary --from-source            # build with Go 1.26 instead
```

`RFORGE_VERSION`, `RFORGE_INSTALL_DIR` and `RFORGE_INSTALL_FROM_SOURCE` remain
supported. For an internal mirror, set `RFORGE_RELEASE_BASE` (release downloads)
and `RFORGE_RAW_BASE` (skill downloads). A source build uses the same destination.
The installer stages each replacement in a temporary directory next to the
engine. It keeps the existing executable if the new build fails verification
or has identical contents. Checkout builds use the Git commit date so
repeated builds of the same source can produce identical binaries.

To verify an engine, the installer runs `rforge version`, then
`rforge capabilities --json --min-rforge-version <x> --require …` for the
search, paper, brief, compare, provenance and mcp contracts. A release download
requires a matching SHA-256 entry in `checksums.txt` and one of `sha256sum`,
`shasum` or `openssl`. Missing or mismatched checksums stop the replacement
before the installer runs the binary. If the engine fails the capability check,
the component fails (non-zero exit) while the other components still run —
except for one recoverable case: when the downloaded release fails the gate and
the installer runs from a buildable checkout with Go, it rebuilds that checkout
(reporting the fallback) rather than leaving a broken engine behind.

### PATH

The default directory is `~/.local/bin`, which needs no privileges. If it is not
on your `PATH`, the installer prints the exact line to add; it never edits your
shell profile itself:

```sh
export PATH="$PATH:$HOME/.local/bin"
```

If another `rforge` resolves earlier on `PATH`, the installer says so, so a stale
copy cannot silently shadow the new one.

## Update

```sh
./install.sh update
```

`update` upgrades only the components detected as already installed, and reports
the rest as `not installed`. Each host uses its own supported upgrade command:

| Component | Update command |
| --- | --- |
| `binary` | fetch the current release and replace the engine only if the binary changed |
| `skills` | copy the current public skills, keeping a backup of replaced copies |
| `claude` | `claude plugin marketplace update` + `claude plugin update` |
| `codex` | `codex plugin marketplace upgrade` + re-add the plugin |
| `pi` | `pi update git:github.com/TrebuchetDynamics/research-forge` |
| `pi-bolt` | `pi-bolt update git:github.com/TrebuchetDynamics/research-forge` |
| `hermes` | `hermes plugins update research-forge` |

A normal install keeps a compatible local engine without downloading a
release. An explicit `--version` selects a release tag. With `--from-source`
the installer builds again and compares the result before replacing the file.

## Dry run

```sh
./install.sh --dry-run
./install.sh --only binary,hermes --dry-run
```

`--dry-run` prints every command it would run and changes nothing: no files, no
host plugin state, no configuration. Detection commands (`claude plugin list`,
`pi list`, `pi-bolt list`, `hermes profile show NAME`, `hermes plugins list --plain --no-bundled`,
…) are read-only and do still run so the plan is accurate. A failed Hermes
preflight also fails a dry-run; a plan is not an installation or runtime check.

## Hermes profiles

The installer uses the self-contained [`hermes-plugin/`](../hermes-plugin/)
subdirectory, not the full repository tree, so Hermes scans only the passive
entry point, manifest and methodology skill. The equivalent manual install is:

```sh
hermes plugins install https://github.com/TrebuchetDynamics/research-forge/tree/main/hermes-plugin --no-deps
hermes plugins enable research-forge
```

Existing installs keep their source and revision: an exact, enabled
`research-forge` is a verified no-op, including a pinned install. A disabled
existing plugin is enabled without reinstalling. Only an absent plugin uses the
subdirectory install above. To switch an old repository-root install to the
subdirectory, explicitly reinstall through the native Hermes CLI after reviewing
its source and scan result; rerunning the unified installer does not switch it.

By default the **current** Hermes profile is used. Selection stays native to
Hermes, including `HERMES_PROFILE`, sticky selection and `HERMES_HOME`; the
installer does not guess profile directories. Name profiles explicitly to target
others, including `default`:

```sh
./install.sh --only hermes --hermes-profile default
./install.sh --only hermes --hermes-profile research-forge
./install.sh --only hermes --hermes-profiles research-forge,default
```

Every explicit name is validated with `hermes profile show NAME`, not by parsing
the human-readable profile list. All selected profiles are validated and their
plugin lists successfully read before any Hermes mutation, including multi-profile
requests. An invalid name or failed probe stops the Hermes component; detected
profile names are shown as error hints. Profiles that were not selected are never
modified.

Verification uses `plugins list --plain --no-bundled`, matching the exact last-field
name `research-forge` and first-field status `enabled`. Similar names and a
successful enable command alone do not establish success. Native install, enable,
list and update failures remain failures, including in quiet mode. Explicit
`update` delegates to Hermes: a pinned-update refusal stays visible, with no
automatic unpin, reinstall or scanner override. Follow native repin guidance only
when intentionally changing a pin.

The installer leaves **all Hermes standalone skills untouched**. Inspect potential
shadowing manually in the selected profile/home before deciding whether to move a
customized standalone copy. It does **not** register MCP servers or edit
`config.yaml`; that entry stays manual and reversible, as described in the
[agent installation guide](./agent-install.md#hermes).

### Pinned installation in every existing profile

For an authorized all-profile rollout, enumerate `hermes profile list` first and
repeat the following for `default` and **each named profile**. Run from a checkout
containing the exact commit; `file://` with `#hermes-plugin` selects only the
self-contained plugin, and `--ref` makes Hermes fetch, verify and record the pin:

```sh
R=c98d77ca34554efa2848767e707e3b6a631a7a5c
SOURCE="file://$(pwd)#hermes-plugin"
p=default # repeat with each name from hermes profile list

env -u GIT_DIR -u GIT_WORK_TREE -u GIT_INDEX_FILE \
  hermes --profile "$p" plugins install "$SOURCE" --ref "$R" --no-deps
hermes --profile "$p" plugins enable research-forge
hermes --profile "$p" plugins list --plain --no-bundled
hermes --profile "$p" skills list
```

Keep install scanning enabled and review its verdict before enabling. Do not use
`--force` or disable scanning to bypass a warning: a scan-warning override needs
the owner's decision for that exact commit. `--no-deps` initially leaves the
plugin disabled; the separate enable command selects only this plugin. This
native path does not move or replace standalone skills; the unified installer's
Hermes component also leaves them untouched. Preserve their customizations and all
unrelated profile settings. It does not install or update Pi, Claude Code or Codex.

Verify `research-forge` is enabled with source `git pinned@c98d77ca`. In each
profile's `plugins/.install-metadata.json`, its record must have `pinned: true`,
`revision: c98d77ca34554efa2848767e707e3b6a631a7a5c` and the local source URI.
A pinned install does not advance with `plugins update`; changing its revision
requires an explicit new `--ref` and a fresh scan review. Installed files are
copied into each profile; the source checkout is needed for a later reinstall,
not for loading the installed skill.

**Qualification (2026-10-21, V0-011-e3):** the local checkout source above was
installed and enabled in default and all 12 named profiles at that exact pin.
`plugin-guard-v11` returned **SAFE / ALLOWED**, with no scan-warning override.
Every profile's plugin list, full-revision metadata and installed file bytes were
verified; existing settings and standalone skills were preserved. Hermes runtime
`skills_list` discovered `research-forge:research-forge`, and `skill_view` loaded
it in every profile. The installed Hermes CLI's `skills list` currently lists
filesystem skills only and omits plugin-registered skills; it was run in every
profile but cannot establish this plugin's discovery. Use the runtime tools for
that check rather than creating a duplicate standalone skill.

## Verify

```sh
rforge version                  # runs from any directory
rforge doctor                   # local environment checks
rforge capabilities --json      # build and command contracts
claude plugin list              # contains research-forge
codex plugin list               # contains research-forge
pi list                         # contains the research-forge package
pi-bolt list                    # same package when sharing Pi settings
hermes plugins list --plain --no-bundled # exact research-forge row, enabled
ls ~/.agents/skills             # the six public skills
```

## Avoid duplicate skills

Pi and Pi-Bolt read both `~/.agents/skills` and their installed packages. If
either host already lists ResearchForge as a user package, the installer skips
creating a new generic `skills` copy. It still checks existing generic skills.
On a fresh install, use `./install.sh --skip skills`
if you only need the native integrations and the engine.

Claude Code can discover a `SKILL.md` even when its folder ends in `.bak`.
Rerun `./install.sh --only claude` to move legacy ResearchForge skills and old
`.bak` or `.bak.N` copies from `~/.claude/skills/` to `~/.claude/research-forge-backups/`.
Use `./install.sh update --only claude` to refresh the plugin at the same time.
Start a new Claude Code session and use `/research-forge:research-forge`.

Codex, Pi and Pi-Bolt use the same backup layout beside their `skills/` directory.
The generic `skills` component keeps the active skills in `~/.agents/skills/`
and saves replaced copies and older backups in `~/.agents/research-forge-backups/`.
The installer numbers backups to preserve existing copies. Preview moves with
`--dry-run`. Review Hermes standalone skills and project-local copies manually.

## Removal

Remove only what you no longer want; research directories, provenance and
user-authored work are untouched.

```sh
rm ~/.local/bin/rforge                    # engine
rm -rf ~/.agents/skills/{research-forge,lit,paper,brief,compare,replicate}

claude plugin uninstall research-forge@research-forge
claude plugin marketplace remove research-forge

codex plugin remove research-forge@research-forge
codex plugin marketplace remove research-forge

# Run once per shared package store using pi or pi-bolt.
pi remove git:github.com/TrebuchetDynamics/research-forge

hermes plugins disable research-forge
hermes plugins remove research-forge
# and remove any manual mcp_servers.rforge entry from your Hermes config
```

If you used `--hermes-profile`, add the same `--profile` flag to the Hermes
commands.

## Troubleshooting

| Symptom | Cause and fix |
| --- | --- |
| `binary` fails: `installed engine … does not meet the required rforge X` | The release predates the capabilities the plugins need. From a buildable checkout with Go, the installer rebuilds the checkout automatically and says so; otherwise install a release at or above that version, or run `make install`. |
| `binary` fails: `checksum mismatch` | The download was corrupted or the release is inconsistent; rerun, then report it if it persists. Nothing was installed. |
| `--dry-run` reports a host `not found` | That host's CLI is not on `PATH`; install it or select other components with `--only`. |
| `cannot run hermes` | The launcher exists but cannot start. Check `hermes --version`. Automatic selection skips that launcher. An explicit Hermes request still fails. |
| A host component fails while others install | Components are independent; rerun the failed one with `--only`, or `./install.sh update`. |
| Skills appear twice in a host | [Check for legacy skills and backups](#avoid-duplicate-skills) and restart the host. For Hermes, review customizations in the selected profile before moving a conflicting copy. |
| `rforge` not found after install | `~/.local/bin` is not on `PATH`; add the `export PATH=…` line printed by the installer. |

## Development

The installer is bash 3.2-compatible (macOS default bash) and has no runtime
dependency beyond the tools already used to install a release (`curl` or `wget`,
plus `sha256sum`/`shasum`/`openssl` for verification, which are optional).

Its end-to-end tests run offline against mocked host CLIs in an isolated `HOME`:

```sh
go test ./internal/installer
make install-script-smoke
```

`make check` runs both as part of the normal gate.
