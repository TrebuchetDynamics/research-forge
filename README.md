# ResearchForge

![Search broadly. Keep the evidence trail. A tracked run shows 6 queries, 4 sources, 280 records and 237 unique records, with manifest.json, results-deduped.jsonl and 10 saved source failures.](./assets/readme/hero.svg)

ResearchForge is an open-source command-line tool for finding papers across
scholarly sources, combining duplicate records, and turning search results into
briefs and bibliographies. It saves the queries, records, source failures and
checkpoints as ordinary files you can inspect, version and reuse.

Use it to scout a research question yourself or give a coding agent the same
workflow through a skill or MCP tools. For a formal review, a separate guided
project records the decisions that need human approval.

[Installation](./docs/install.md) · [Command reference](./docs/cli.md) ·
[Documentation](./docs/README.md) ·
[Releases](https://github.com/TrebuchetDynamics/research-forge/releases)

## Install with agent skills

For the CLI and agent skills, run this once in Bash. It installs `rforge`
for your user and adds plugins for Claude Code, Codex, Pi, Pi-Bolt and Hermes
when it finds them on your `PATH`. For the CLI alone, use the
[source build](#1-install-the-current-source) instead.

```sh
curl -fsSL https://raw.githubusercontent.com/TrebuchetDynamics/research-forge/main/install.sh | bash
```

From a checkout, run `./install.sh --dry-run` to preview changes or
`./install.sh --menu` to choose hosts.

## Quick start

This walkthrough asks **what has been published about phononic thermal diodes?**
It searches two sources, saves a brief, and creates an unscreened bibliography.
It does not download papers or make inclusion decisions.

### 1. Check your installation

**Already installed?** Run `rforge version`. If it prints a version, go to
[step 2](#2-search-and-inspect). If Bash reports `rforge: command not found`,
add the binary directory to your `PATH` and try again:

```sh
export PATH="$HOME/.local/bin:$PATH"
rforge version
```

<a name="1-install-the-current-source"></a>

**CLI-only alternative:** With Git and Go 1.26+, build from source instead of
using the agent installer. This installs only `rforge` for your user, without
`sudo` or changes to your agents.

```sh
git clone https://github.com/TrebuchetDynamics/research-forge.git
cd research-forge
./install.sh --for cli --from-source
export PATH="$HOME/.local/bin:$PATH"
rforge version
```

See the [installation guide](./docs/install.md)
for release binaries, updates, Windows setup and agent integrations.

### 2. Search and inspect

The example writes to `my-research/`, separate from this repository's saved examples.

```sh
rforge search batch --out ./my-research/thermal-diodes \
  --query "phononic thermal diode" \
  --sources openalex,arxiv --continue-on-error --stats

rforge brief ./my-research/thermal-diodes \
  --out ./my-research/thermal-diodes/brief.md
```

Read `my-research/thermal-diodes/brief.md` for the search summary, paper list and
limitations. Check the reported failures: a completed command can still have
missing results from a rate-limited or unavailable source.

### 3. Build a reading list

```sh
rforge citations build --research-dir ./my-research --scope discovered
```

Open `my-research/CITATIONS.md`. It is built from saved metadata, without more
network calls or PDFs, and labeled **unscreened**: listing a paper does not mean
it was included in a review or read in full. Missing metadata stays missing.
The default bibliography mode, without `--scope discovered`, instead selects
papers with downloaded PDFs; see [bibliography scopes](./docs/cli.md#bibliography-scopes).

### What stays on disk

A new run of the walkthrough typically produces these files:

```text
my-research/
├── CITATIONS.md
└── thermal-diodes/
    ├── brief.md
    ├── manifest.json           # queries, sources and run summary
    ├── results.jsonl           # normalized source records
    ├── results-deduped.jsonl   # combined records
    ├── failures.jsonl          # source/query errors, including rate limits
    ├── batch-state.json        # resume checkpoint
    ├── search-stats.txt        # source coverage
    └── raw/                    # summaries by source and query
```

Each line in [`raw/`](./research/open-source-project-search/raw/) is a summary,
not the provider’s response: a DOI (possibly empty), a tab, then the title with
whitespace trimmed and collapsed to single spaces. A failed or rate-limited
source/query pair may have no file.

**“237 UNIQUE” counts deduplicated records, not necessarily distinct papers.**
The historical [manifest](./research/open-source-project-search/manifest.json)
reports 280 results. The snapshot retains
[237 deduplicated records](./research/open-source-project-search/results-deduped.jsonl)
and [10 failures](./research/open-source-project-search/failures.jsonl).
The original [results.jsonl](./research/open-source-project-search/results.jsonl)
is empty, and there is no `batch-state.json` checkpoint to resume this run.

## How it works

![Five stages: frame the topic, search broadly, normalize the trail, screen first, cite or replay. A trace bar names manifest.json, provenance.json, checksums.sha256 and audit-report.json, and human gates stay human.](./assets/readme/workflow.svg)

Five stages: frame the topic, search broadly, keep the trail, screen first,
cite or replay. Each stage writes an ordinary file. Discovery saves the manifest,
results and failures.

Batch search groups records by trimmed, lowercased DOI. If the DOI is missing,
it uses the lowercased title with whitespace trimmed and collapsed to single
spaces. Two records with the same title can therefore remain separate if only
one has a DOI.

Screening and open-access download add `pdfs/`. Citations and review packages
add `CITATIONS.md`, `checksums.sha256` and `audit-report.json`.

## Scientific research examples

Start with [three searches you can inspect offline](./research/first-searches/README.md).
Trace DART's orbit measurement to its source, compare two ways of reporting
heat flow, or recover a quantum experiment that a keyword search missed.
Each walkthrough includes the original queries and a live rerun option.

For a deeper investigation, explore the evidence tables and citation audits:

- [Majorana zero modes — Comprehensive](./research/frontier-science/frontier-20261021-vfs2-live/majorana/report.md): distinguishing topological signatures from trivial alternatives in nanowires.
- [Nickelates — Standard](./research/frontier-science/frontier-20261021-vfs2-live/nickelates/report.md): comparing structural conditions and measurements relevant to pairing.

The reports retain source limitations and supporting artifacts. They are
agent-authored syntheses, not peer review or human scientific approval.
The [examples index](./research/frontier-science/README.md) links their citation
audits, provenance and reproduction instructions.

## Continue a search

Rerun the same search with `--resume` to skip completed query/source pairs and
continue within its saved budget:

```sh
rforge search batch --out ./my-research/thermal-diodes \
  --query "phononic thermal diode" \
  --sources openalex,arxiv --continue-on-error --stats --resume

rforge search stats --dir ./my-research/thermal-diodes
```

Resume does not replenish the request allowance. If the budget is exhausted,
you must explicitly raise its total cap to make more requests. Failed pairs stay
recorded until retried successfully. See [search budgets and stopping rules](./docs/cli.md#search-budgets-and-stop-reasons)
for deeper sweeps, query files, retry previews and refreshes.

## Resolve, rank, and synthesize

Beyond the walkthrough, you can:

- Resolve a paper by DOI, arXiv ID, URL or title with `rforge paper`.
- Prioritize a reading list with `rforge rank`.
- Compare overlap between search directories with `rforge compare`.
- Summarize several topic directories with `rforge lit`.
- Follow citation links with `rforge citations expand`.

These help organize discovery; a ranking or generated synthesis is not a
scientific verdict. Find arguments and examples in the [command reference](./docs/cli.md).

## When a search becomes a review

Use a guided project when you need attributable screening, extraction, analysis
and export decisions—not just a folder of search results:

```sh
rforge project create ./my-review --title "Phononic thermal diodes"
rforge forge init --project ./my-review \
  --question "Which mechanisms and validation conditions govern thermal rectification?"
rforge forge status --project ./my-review
```

The workflow stops at required human approvals. It does not approve its own
question, inclusion decisions, full-text acquisition, evidence, analysis, claims
or package export. See the [review-package guide](./docs/reproducible-review-package.md)
for the complete workflow and offline package audit/replay commands.

## Use it from an agent

After installing the plugins, make sure your **host process** has the `rforge`
binary directory (normally `~/.local/bin`) on its `PATH`. The plugin MCP
launcher also needs Node 22+ on that path. Restart your agent, then try the
[research skill](./skills/research-forge/SKILL.md):

- **Claude Code:** `/research-forge:research-forge <question>`
- **Codex:** `$research-forge:research-forge <question>`
- **Pi and Pi-Bolt:** `/skill:research-forge <question>`
- **Hermes:** Ask it to load `skill_view(name="research-forge:research-forge")`
  and research your question. The skill needs no MCP entry.

For example:

> Use research-forge to research phononic thermal diodes. Save the search,
> source coverage and a report with references and limitations.

Claude Code, Codex, Pi and Pi-Bolt also provide typed tools and five workflows
that you invoke explicitly: `lit`, `paper`, `brief`, `compare` and `replicate`.
See [agent setup](./docs/agent-install.md) for each host’s commands.

**Hermes registers only the methodology skill.** For typed tools, follow the
[manual Hermes setup](./docs/agent-install.md#hermes). Keep a separate full
checkout and add an `rforge` entry under `mcp_servers` in your profile’s
`config.yaml`. Use `node` with the absolute path to `adapters/mcp.mjs` in that
checkout, not the isolated plugin. Run `hermes mcp test rforge`, then restart
the session or gateway or use `/reload-mcp`.

Integrations leave host approvals, permissions and schedules unchanged.
Standalone stdio clients can run `rforge mcp serve` directly without a plugin;
see [manual MCP setup](./docs/cli.md#mcp-stdio-server).

## Trust boundaries

- **Sources can fail.** API quotas, outages and incomplete metadata affect
  coverage. Inspect failures and source statistics; retrieval is not exhaustive.
- **Local storage is not offline search.** Queries go to the selected source
  APIs; results are saved locally. See [outbound data flow](./docs/outbound-api-data-flow.md).
- **Metadata is not evidence of a result.** Briefs, rankings and unscreened
  bibliographies do not replace reading, screening or scientific judgment.
- **Acquisition and sharing need review.** Full-text retrieval is limited to
  supported legal open-access routes. Human privacy, licensing and export gates
  still apply; paywall bypass is not supported.

## Development

ResearchForge uses a Go core, SQLite and an optional Go + HTMX local web UI.
Start with the [contributing guide](./CONTRIBUTING.md),
[developer setup](./docs/developer-setup.md) and
[architecture tour](./docs/architecture.md). The full check is `make check`;
normal tests are offline and deterministic.

[Product requirements](./RESEARCH-FORGE-PRD.md) · [Roadmap](./ROADMAP.md) ·
[Development skills](./SKILLS.md)

<details>
<summary>Decision-gated scope and maintenance</summary>

The MIT License decision is tracked in issue #1 and
[owner decisions](./docs/owner-decisions.md). The local Go + HTMX UI decision is
tracked in issue #2 and ADR 0006. These are recorded decisions, not a request for
new approval. Maintainers can inspect the checklist with `make todo-audit`,
`make todo-completion-audit` and `make decisions-markdown`.

</details>

## License

[MIT License](./LICENSE) (SPDX: `MIT`) © 2026 Trebuchet Dynamics.
