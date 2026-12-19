# ResearchForge

Search scholarly databases and build a reading list from your terminal or coding
agent. ResearchForge saves the queries, results and source failures on your computer.

[Quick start](#quick-start) · [Agents](#use-it-from-an-agent) · [Examples](#scientific-research-examples) · [CLI docs](./docs/cli.md)

**[What changed when DART hit Dimorphos?](./research/first-searches/dart/report.md)**
Explore the saved search offline.

[![Five DART queries across four sources returned 50 records, 34 after deduplication. Semantic Scholar rate limited queries 1, 4 and 5.](./assets/readme/dart-coverage.svg)](./research/first-searches/dart/batch-state.json)

[Five queries](./research/first-searches/dart/queries.txt) returned 50 records.
The [brief](./research/first-searches/dart/brief.md) reports 34 after deduplication.
The [failure log](./research/first-searches/dart/failures.jsonl) explains the three gaps.

## Quick start

Already installed? Check `rforge version` and [skip to the search](#2-search-and-inspect).

### 1. Install and verify

Choose one option. This Bash command installs the **CLI only** without `sudo`.

```sh
base=https://raw.githubusercontent.com/TrebuchetDynamics/research-forge/main
curl -fsSL "$base/install.sh" | \
  bash -s -- --for cli
```

<a name="install-with-agent-skills"></a>

<details>
<summary>Install the CLI with agent skills and plugins</summary>

This installs public skills and plugins for available hosts on your `PATH`
(Claude Code, Codex, Pi, Pi-Bolt and Hermes). From a checkout, preview changes
with `./install.sh --dry-run` or select components with `./install.sh --menu`.

```sh
base=https://raw.githubusercontent.com/TrebuchetDynamics/research-forge/main
curl -fsSL "$base/install.sh" | bash
```

</details>

<a name="1-install-the-current-source"></a>

<details>
<summary>Build from source (Git and Go 1.26+)</summary>

```sh
git clone https://github.com/TrebuchetDynamics/research-forge.git
cd research-forge
./install.sh --for cli --from-source
```

</details>

<a name="1-check-your-installation"></a>

Verify your [installation](./docs/install.md) before searching.

```sh
export PATH="$HOME/.local/bin:$PATH"
rforge version
```

### 2. Search and inspect

This smaller search sends **one query to OpenAlex and arXiv**.
It saves metadata locally without downloading PDFs.

```sh
dir=./my-research/dart
rforge search batch --out "$dir" \
  --query "DART Dimorphos orbit" \
  --sources openalex,arxiv \
  --continue-on-error --stats

rforge brief "$dir" \
  --out "$dir/brief.md"
```

Check coverage in `my-research/dart/brief.md`. A completed search can still
have missing results.

### 3. Build a reading list

```sh
rforge citations build \
  --research-dir ./my-research \
  --scope discovered
```

Open `my-research/CITATIONS.md`. This **unscreened** bibliography uses saved
metadata offline. It skips records without a DOI or arXiv ID and leaves missing
fields blank. [Without `--scope discovered`](./docs/cli.md#bibliography-scopes), only papers
with downloaded PDFs qualify.

## How it works

<a name="what-stays-on-disk"></a>

<details>
<summary>What stays on disk and how duplicate records are matched</summary>

A batch saves queries and sources in `manifest.json`, coverage in `search-stats.txt`,
errors in `failures.jsonl` and a checkpoint in `batch-state.json`.
Each `raw/` line summarizes a record with a DOI (possibly empty), a tab and a title
with normalized whitespace. Failed requests may leave no file.

`results.jsonl` holds normalized records. For `results-deduped.jsonl`, ResearchForge
matches trimmed, lowercased DOIs. When a DOI is missing, it uses the lowercased
title with normalized whitespace. Matching titles can remain separate if only one has a DOI.

An [older run](./research/open-source-project-search/manifest.json) reported 280 results.
It retains [237 deduplicated records](./research/open-source-project-search/results-deduped.jsonl)
and [10 failures](./research/open-source-project-search/failures.jsonl).
Its [original file](./research/open-source-project-search/results.jsonl) is empty.
Without a checkpoint, that run cannot resume.

</details>

<a name="continue-a-search"></a>

<details>
<summary>Continue an interrupted search</summary>

Repeat the search with `--resume` to skip completed query and source pairs.
Check progress with `rforge search stats --dir ./my-research/dart`.

Resuming preserves the [request budget](./docs/cli.md#search-budgets-and-stop-reasons).
If you reach the cap, raise it explicitly to continue. Failures remain until a retry succeeds.

</details>

<a name="resolve-rank-and-synthesize"></a>

<details>
<summary>Resolve a paper, rank results or compare searches</summary>

Resolve a DOI, arXiv ID, URL or title with `rforge paper`. Follow references
with `rforge citations expand`, prioritize papers with `rforge rank`, check
overlap with `rforge compare` or summarize topics with `rforge lit`.

</details>

## Use it from an agent

[Install the plugins](#install-with-agent-skills) and restart your host.
Its `PATH` must include `rforge` and, for MCP tools, Node 22+.

| Host | Start a search |
| --- | --- |
| Claude Code | `/research-forge:research-forge <question>` |
| Codex | `$research-forge:research-forge <question>` |
| Pi or Pi-Bolt | `/skill:research-forge <question>` |

**Hermes** registers only the [research skill](./skills/research-forge/SKILL.md).
Ask it to load `skill_view(name="research-forge:research-forge")`, then ask your
question. The skill works without MCP.

> How did DART change the orbit of Dimorphos? Cite the measurements and flag gaps in coverage.

Claude Code, Codex, Pi and Pi-Bolt include typed tools and five [explicit workflows](./docs/agent-install.md)
(`lit`, `paper`, `brief`, `compare`, `replicate`). Plugins leave permissions, approvals
and schedules unchanged.

<details>
<summary>Enable typed tools in Hermes or a standalone MCP client</summary>

For [Hermes](./docs/agent-install.md#hermes), add `rforge` under `mcp_servers`
in your profile's `config.yaml`. Use `node` and the absolute path to `adapters/mcp.mjs`
in a separate full checkout. Keep that checkout. Run `hermes mcp test rforge`,
then restart the session or gateway or use `/reload-mcp`.

[Standalone stdio clients](./docs/cli.md#mcp-stdio-server) can run `rforge mcp serve` directly.

</details>

## Scientific research examples

[Offline walkthroughs and live reruns](./research/first-searches/README.md)

- [DART](./research/first-searches/dart/report.md) — Separate measurements from estimates.
- [Thermal diodes](./research/first-searches/thermal-diodes/report.md) — Compare ratios and percentages.
- [Quantum superposition](./research/first-searches/quantum-mass/report.md) — Find a paper missed by keywords.

[Majorana zero modes (Comprehensive)](./research/frontier-science/frontier-20261021-vfs2-live/majorana/report.md)
and [Nickelates (Standard)](./research/frontier-science/frontier-20261021-vfs2-live/nickelates/report.md)
include [citation audits](./research/frontier-science/README.md).
Agents wrote these reports without peer review or human scientific approval.

## When a search becomes a review

Guided projects record decisions and require human approval for the question,
screening, full-text acquisition, evidence, analysis, claims and export.

```sh
rforge project create ./my-review --title "DART and Dimorphos"
rforge forge init --project ./my-review \
  --question "How did DART change the orbital period of Dimorphos?"
rforge forge status --project ./my-review
```

[Review packages](./docs/reproducible-review-package.md) support offline audits and replay.

## Trust boundaries

- **Privacy.** Check what you can share with [external sources](./docs/outbound-api-data-flow.md) before searching.
- **Evidence.** Quotas, outages and incomplete metadata limit coverage. Read and screen papers before relying on briefs, rankings or citations.
- **Full text.** ResearchForge uses legal open-access routes and never bypasses paywalls. Privacy, licensing and export checks still apply.

## Development

[Contribute](./CONTRIBUTING.md) · [Developer setup](./docs/developer-setup.md) · [Architecture](./docs/architecture.md) · [All docs](./docs/README.md) · [Releases](https://github.com/TrebuchetDynamics/research-forge/releases)

The Go core uses SQLite and offers an optional local HTMX web UI.
Run `make check` locally. Normal tests are offline and deterministic.

<details>
<summary>Decision-gated scope and maintenance</summary>

[Owner decisions](./docs/owner-decisions.md) record the MIT License (issue #1)
and local web UI (issue #2, [ADR 0006](./docs/adr/0006-rescope-fyne-desktop-to-local-web-gui.md)).
Run `make todo-audit`, `make todo-completion-audit` and `make decisions-markdown`
to inspect the checklist.

[Requirements](./RESEARCH-FORGE-PRD.md) · [Roadmap](./ROADMAP.md) · [Development skills](./SKILLS.md)

</details>

## License

[MIT License](./LICENSE) (SPDX: `MIT`) © 2026 Trebuchet Dynamics.
