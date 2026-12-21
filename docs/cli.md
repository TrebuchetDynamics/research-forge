# CLI reference

Core commands:

- `rforge capabilities --json [--min-rforge-version <version>] [--require <family>=<contract-version>]...` reports build metadata and command contracts, and optionally checks engine compatibility for skills, plugins, and adapters (see [compatibility checks](#capability-report-and-compatibility-checks))

- `rforge automation policy [--action <action>]` prints the hybrid agent/human decision policy: LLM agents may decide reversible assists such as batch retrieval/dedupe, screening queues, extraction suggestions, analysis preparation, and claim-trace audits, while humans must approve inclusion/exclusion, full-text acquisition, extraction acceptance, analysis method selection, final claims, and package export
- `rforge [--project <path>] mcp serve` serves the eight read/run tools over stdio using the official Go MCP SDK (see [MCP stdio server](#mcp-stdio-server)); stdout is exclusively JSON-RPC
- `rforge project create [path] --title <title>`
- `rforge project inspect <path>`
- `rforge forge init --project <path> --question <text> [--sources openalex,semantic-scholar --tools grobid,qdrant]`, `rforge forge status --project <path>`, `rforge forge next --project <path>`, `rforge forge approve --project <path> --gate <gate> [--note <text>]`, `rforge forge reopen --project <path> --state <state> --reason <text>`, and `rforge forge run-dag --project <path> --question <text> [--max-steps N]` run the guided Meta-analysis spine workflow and resumable discovery→report DAG, persisting `data/forge-state.json`, source/tool choices, privacy/legal previews, `data/forge-workflow/*` checkpoints, transition provenance, next safe actions, and reviewer gates for irreversible scientific/data-sharing decisions
- `rforge search web --query <text> [--limit N]` or `rforge search --query <text> [--limit N]` for [opt-in web search](#web-search-with-wigolo)
- `rforge search --source openalex|arxiv|crossref|semantic-scholar|europepmc|pubmed --query <query> [--category arxiv-category] [--filter source-filter] [--preset systematic-review|open-access-review|recent-domain-map] [--from-year YYYY] [--to-year YYYY] [--type article] [--open-access true|false] [--concept C41008148] [--entity authors|institutions|concepts]`; OpenAlex entity searches include disambiguation review queues when people, institutions, or concepts are ambiguous
- `rforge search discover --plan <file> --out <dir>` previews or runs [approved discovery rounds](#approved-discovery-rounds) with optional one-hop citations and an offline review draft.
- `rforge search batch --queries <queries.txt> --sources all|scholarly-fast|biomedical|preprints|datasets|open|oa|openalex,crossref,... --out <dir> [--query <query>] [--limit N] [--depth quick|standard|comprehensive] [--max-requests N] [--dedupe doi,title] [--continue-on-error] [--stats] [--resume]` runs bounded multi-query/multi-source sweeps (see [search budgets](#search-budgets-and-stop-reasons)), writes raw per-source files plus `results.jsonl`, DOI/title `results-deduped.jsonl`, `results.md`, `manifest.json`, optional `search-stats.txt`, `failures.jsonl`, and an incremental `batch-state.json` checkpoint so agents do not need shell loops for resumable literature scouting. The checkpoint records every completed (query, source) pair after each network call; an interrupted sweep (SIGINT/SIGTERM/timeout — exit 130/143) keeps its partial results in the topic dir, and re-running the same command with `--resume` skips completed pairs, retries failed ones, and completes never-run ones. `rforge search stats --dir <dir>` reports checkpoint progress (`completed/failed/pending`) and prints the exact resume command when work remains
- `rforge search import --source openalex --query <query> --pages N [--limit N] [--filter source-filter] [--preset systematic-review|open-access-review|recent-domain-map] [--from-year YYYY] [--to-year YYYY] [--type article] [--open-access true|false] [--concept C41008148] [--resume-state state.json]`
- `rforge search related --source openalex --paper <work-id> [--limit N]`
- `rforge search patents --query <query> [--open]`, `rforge --project <path> search patents import --csv <file> --query <query>`, and `rforge --project <path> library patents` support [keyless, browser-assisted patent search](#patent-search-without-an-api-key)
- `rforge citations build --research-dir <dir> [--scope downloaded|discovered] [--out <file>]` builds a numbered bibliography across immediate topic directories; default scope is PDF-backed `downloaded`, while `discovered` is explicitly unscreened and local-only (see [bibliography scopes](#bibliography-scopes))
- `rforge citations expand --source semantic-scholar|openalex|crossref --paper <id> --direction references|citations|both [--limit N] --depth N [--max-records N --max-api-calls N --retry-budget N --resume-cursor <cursor> --dry-run] --out <file> [--run-state <semantic-run.json>] [--import-library]` expands citation graphs. OpenAlex keeps up to `--limit` works per direction (default 25), with citing works ordered most-cited first. Text, JSON and the graph show how many were kept and the source totals when known. Raise `--limit` for broader coverage. The dry-run emits a budget estimate before live expansion, and Semantic Scholar run-state files record quota/resume fields, API field restrictions, and graph budget controls
- `rforge citations import-bibliography (--parsed <parsed.json>|--parsed-dir <dir>) --out <graph.json> --report <report.json> [--evidence <evidence.json>]` imports parsed bibliography references as citation-graph edges across one or many parsed documents and links citation spans back to passages and accepted report evidence support
- `rforge citations domain-map --parsed-dir <dir> --out <domain-map.json> [--graph <graph.json> --label topic=label --history action:topic1,topic2:result:reviewer:reason --model <name>]` writes BERTopic-style domain-map artifacts with representative papers/passages, reviewer labels, topic merge/split history, model settings, and citation-graph links
- `rforge citations accessible-view --graph <graph.json> --out <view.md|view.json> [--domain-map <domain-map.json> --filter <text> --format markdown|json]` exports accessible/no-JS citation/domain graph views with graph summaries, filtered node tables, edge lists, keyboard navigation notes, and domain topic rows
- `rforge citations report --graph <graph.json> --out <report.md>`
- `rforge protocol compile --type pico|peco|spider|freeform --question <text> [framework flags]` drafts source-specific query plans, inclusion/exclusion criteria, extraction schema seeds, and reviewer prompts; all outputs require reviewer approval before use
- `rforge protocol plan-sources --type pico|peco|spider|freeform --question <text> [framework flags]` previews the Meta-analysis spine source plan for OpenAlex, Semantic Scholar, Crossref, arXiv, PubMed/Europe PMC, NASA ADS, DOAJ/CORE, Unpaywall, Zotero/JabRef, and local imports with dry-run estimates, auth/privacy warnings, and CLI equivalents
- `rforge protocol capabilities` prints the connector capability registry: supported entities, rate-limit policy, auth needs, live-smoke status, license/shareability policy, cacheability, and provenance fields
- `rforge protocol live-smoke-snapshot --output <project>/data/source-live-smoke-snapshots/latest.json [--connector <id> --status pass|fail|skipped --message <text> --fields <csv>]` stores API drift/live-smoke snapshots for connector dashboard alerts
- `rforge protocol live-smoke-dashboard --snapshot <latest.json> [--previous <prior.json> --provenance connector=path#event]` renders the source-API drift dashboard for OpenAlex, Semantic Scholar, PubMed, Europe PMC, Crossref, arXiv, and Unpaywall with response-shape changes and connector provenance links
- `rforge protocol suggest-expansions --question <text> --source-text <quoted passage> [--source-ref <id> --paper-id <id>]` drafts KeyBERT/SciSpaCy/LLM-style query-expansion suggestion records with source text links; suggestions cannot change a source plan until reviewer-approved
- `rforge oa fetch --dir <dir> [--out <dir>] [--all]` downloads open-access PDFs from `results.jsonl` into `pdfs/` under the output directory (default: the search directory). When `screening.jsonl` contains decisions, only `include` and `uncertain` records qualify. With `--all` or no decisions, every record qualifies. Text output, `--json` and `fetch-report.txt` report `skipped_excluded` and `skipped_unscreened` separately from unavailable PDFs.
- `rforge oa lookup <doi>` resolves Unpaywall metadata for one DOI
- `rforge oa resolve-plan <doi>` prints a legal OA source plan across Unpaywall, OpenAlex OA locations, Europe PMC/PMC, preprint servers, DOAJ, CORE, Semantic Scholar/Crossref hints, Internet Archive/Open Library, and Software Heritage
- `rforge oa sources` lists supported legal OA resolver sources
- `rforge --project <path> oa candidates` compares legal full-text candidates from Unpaywall, DOAJ, CORE, PubMed/Europe PMC/PMC, arXiv, and local files; every candidate requires reviewer approval before acquisition
- `rforge --project <path> oa acquisition-queue` writes `data/legal-acquisition-queue.json` with OA/license status, source URL, expected local path, restricted/shareable flags, and reviewer approval gates; `rforge --project <path> oa acquisition-approve <id> --reviewer <name> --reason <text>` records explicit approval before download/archive inclusion
- `rforge --project <path> oa privacy-review [--report <file>]` writes `data/privacy-licensing-review.json` with gates for imported attachments, notes, annotations, local paths, copyrighted/missing-license PDFs, and shareable-report leaks; `rforge --project <path> oa privacy-approve --reviewer <name> --reason <text>` records explicit approval
- `rforge --project <path> fetch pdfs` downloads legal/OA PDFs by default, writes `documents/text/*.txt` and `documents/images/*`, and gitignores `documents/`; package/export approval gates remain separate
- `rforge --project <path> library notices [--csv <path> | --doi <doi>]` lists the project's publication notices in date order. With no flags it reads local history only.
  - `--csv` checks a local [Crossref Retraction Watch CSV](https://www.crossref.org/documentation/retrieve-metadata/retraction-watch/) offline. Keep the `Record ID`, `OriginalPaperDOI`, `RetractionDOI`, `RetractionNature` and `RetractionDate` columns. A missing notice DOI falls back to `retraction-watch:<Record ID>`.
  - `--doi` sends **one** original or notice DOI to Crossref. `updated-by` points to the notice; `update-to` points back to the original. Only a unique original DOI match in the library links a notice. Review missing IDs, ambiguous matches and unknown types manually.
  - `--json` separates `notices` (all known events) from this check's `evidence`, `review`, `result` and `coverage`. `no_match` means no match in the supplied rows, not that a paper is clear. Missing information means unknown status. On a fetch or CSV error the command exits 1 with incomplete coverage; fix the CSV or retry the lookup. Previous alerts remain visible.
  - `data/publication-notices.jsonl` (v1) records each original DOI, notice ID and type once. Corrections, concerns, retractions and reinstatements do not remove earlier events or change papers or claims. `library.notices` provenance retains corroborating sources and SHA-256 evidence digests by event ID (response bytes or the JSON array of CSV header and row). Keep your source file locally to reproduce an import.
- `rforge library list`, `rforge library refresh-doi <doi>`, `rforge library refresh-crossref`, `rforge library import-crossref-refs <doi>`
- `rforge import json|csv|bibtex|ris|csl-json|zotero-rdf <file>`
- `rforge export json|csv|bibtex|ris|csl-json|zotero-rdf <file>`
- Zotero RDF and JabRef/BibTeX imports preserve reference-manager fidelity metadata in source refs: collections/groups, tags, notes, annotations, citation keys, BibTeX cleanup diffs, and linked-file privacy redaction checks
- `rforge --project <path> library reference-manager-matrix` round-trips BibTeX/RIS/CSL-JSON/Zotero RDF and reports the interchange fidelity matrix, including Better BibTeX citation keys, tags, notes, collections/groups, redacted attachments, and per-field preserved/lost counts
- `rforge --project <path> library jabref-quality` writes a JabRef-inspired BibTeX/BibLaTeX quality report for citation-key collisions, groups/saved searches, field cleanup diffs, linked-file privacy, and reviewer-approved normalization
- `rforge --project <path> library identity-resolve` reports source-fusion identity clusters with explainable match rules across DOI, arXiv, PMID, PMCID, OpenAlex, Semantic Scholar, Crossref, Zotero item keys, and NASA ADS bibcodes
- `rforge --project <path> library identity-resolve --review` inspects the library without writing it. `rforge library identity-resolve --batch <dir>` runs the same review on `results.jsonl`, **not** `results-deduped.jsonl`. When `batch-state.json` specifies `result_count`, only that committed prefix is read. If rows are missing, restore the matching results file and checkpoint before retrying.
  - Add global `--json` for `data.groups` in first-appearance order. Each group includes a stable `id`, zero-based `recordIndexes` in the input, raw `sourceRefs`, `matchKind` and `reasons`. Only exact identifier matches group records. A conflicting identifier anywhere in a connected cluster leaves every member separate.
  - `candidates` link separate groups by `relatedId`. A `review` suggestion requires the same year and first-author family name, a shared author and title token Jaccard ≥ 0.8. `titleJaccard` and `authorOverlap` show token and author-name set overlap (intersection divided by union). `related` flags possible preprint/publication pairs; explicit Crossref version relations take precedence even when descriptive metadata is missing. Neither kind merges records.
- `rforge --project <path> library pmcid-pmid-links` reports normalized PMID/PMCID/DOI links for biomedical records
- `rforge --project <path> library identity-conflicts` records and reports identity-cluster conflict records; `rforge --project <path> library identity-decision record --action merge|split ...` appends reversible merge/split decisions to `data/identity-decisions.jsonl`; `library identity-decision apply --id <decision-id>` applies the recorded after-state to the local library and appends an application receipt with the decision ID and SHA-256 digest.
- `rforge --project <path> library identity-decision undo --id <decision-id> --reviewer <name> --reason <text>` restores only the original members and source references of one applied merge. Find the exact ID with `rforge --json --project <path> library identity-decision log`. Undo appends a linked split and records the reviewer and reason in provenance. It refuses ambiguous IDs, missing images or receipts (including older unproven merges), repeated undo, changed members and collisions. Review the log and current library before recording a new decision; matching records alone are not proof of application.
- `rforge duplicate report [--source <source>]|merge|split` (use `--source semantic-scholar` for graph-import dedupe review)
- `rforge oss search-plan --query <text> [--ecosystem all|go|python|js|rust|data]` prints a multi-provider open-source project discovery plan across GitHub, GitLab, Codeberg, SourceHut, Software Heritage, OpenSSF Scorecard, package registries, and research archives with ranking signals and human review gates
- `rforge oss search --query <text> [--sources github,gitlab,codeberg] [--limit N] --out <dir>` searches GitHub and GitLab by default (25 results per forge, limit 1–100). It saves `repositories.jsonl` and `repositories.md` in forge order with an `oss.search` receipt. No project is required. If one forge fails, check `failures.jsonl` or `--json` for gaps; if all fail, the command exits 1 without writing results. To change endpoints, set `RFORGE_GITHUB_URL` (default `https://api.github.com`) or `RFORGE_GITLAB_URL` (default `https://gitlab.com`). Optional `RFORGE_GITHUB_TOKEN` and `RFORGE_GITLAB_TOKEN` authenticate only to their respective endpoints. `codeberg` is opt-in (`RFORGE_CODEBERG_URL`, default `https://codeberg.org`, and `RFORGE_CODEBERG_TOKEN`): Codeberg can refuse search requests under load, and that refusal is reported as a source failure.
- `rforge oss inventory-check <manifest.json>`
- `rforge oss inventory-refresh <manifest.json> --source github [--base-url <url>]`
- `rforge oss inventory-policy <manifest.json> [--stale-after 18mo]`
- `rforge oss inventory-drift <manifest.json>`
- `rforge oss inventory-roadmap <manifest.json> --todo CHECKLIST.md` groups inventory `nextSlice` entries by area, reports notes/next slices missing TODO coverage, and suggests adapter/test/live-smoke implementation slices without marking them complete
- `rforge oss inventory-report <manifest.json> [--area <area>]`
- `rforge oss add|list|clone|license-check|note|scan|report|refresh|disposition`
- `rforge --project <path> oss add <name> [--area <area>] [--disposition <value>]` registers a study. New and older studies without a decision default to `pattern-reference`.
- `rforge --project <path> oss disposition <name> <value> [--reason <text>]` records a reviewer decision and optional reason. Both commands accept `pattern-reference`, `adapter-only`, `integrate`, `needs-license-review` or `avoid`. Other values exit 2 without changing the registry. Use `oss list --json` to read the reason.
- `rforge --project <path> oss report [--area <area>]` compares stored studies by name, host, license (forge first, then clone), stars, last activity, archived, stale, cloned commit and disposition. Rows are sorted by name and grouped by area when `--area` is omitted. Missing values display as `unknown`. With `--json`, `data.report` contains the Markdown table and `data.rows` contains its display strings and each study’s area.
- `rforge --project <path> oss refresh <name> --fetch [--stale-after 18mo]` updates one registered github.com, gitlab.com or codeberg.org study using the same endpoints and tokens as `oss search`. Run `rforge --project <path> oss list --json` to see the description, license (an SPDX identifier where the forge reports a known license), stars, forks, activity, archive status, default branch, language, topics and UTC refresh time. `Stale` is true when activity predates the cutoff (default 18 months). Unsupported hosts and failed requests exit 1 without updating the study. Omit `--fetch` to set `--interval` (`daily`, `weekly`, `monthly`, `<N>d`, `<N>w` or `<N>mo`; another value exits 2), `--stale` and `--archived` manually without contacting a forge.
- `rforge --project <path> oss refresh --all --fetch [--due] [--stale-after 18mo]` refreshes every registered study in one run, so a host scheduler needs one command. It prints `refreshed`, `failed` or `skipped` for each study (`data.results` with `--json`), saves the studies that succeeded and exits 1 if a study failed. A study on an unsupported host is skipped. With `--due`, a study is read only when its `--interval` (`daily`, `weekly`, `monthly`, `<N>d`, `<N>w` or `<N>mo`) has passed since its last refresh; a study without an interval is skipped. A study counts as due once nine tenths of the interval have passed, so a daily scheduler that starts a few seconds early does not skip it.
- `rforge --project <path> oss scan <name> --topic <topic>` reads the local clone and writes `opensource/scans/<name>/<topic>.json`: the files whose lines contain every term of the topic (case-insensitive substring match, so `screen` finds `screening`), with the match count and the first 20 line numbers for each file, the 50 files with the most matches, and the commit that `oss clone` recorded. It records no text of the studied project. It skips `.git`, symlinks, binary files and files over 1 MiB. Without a clone it exits 1 with `oss_not_cloned`.
- `rforge pdf fetch --doi <doi>`, `rforge pdf fetch-arxiv --paper <arxiv-id> --kind pdf|source --url <url>`
- `rforge --project <path> pdf import-biomedical --xml <jats-or-pmc.xml> --out <json>` imports structured biomedical full text with PMCID/PMID/DOI metadata, sections, and supplementary-file links; `rforge --project <path> pdf biomedical-drift-smoke-plan` prints PubMed/Europe PMC live-drift smoke expectations
- `rforge parse --paper <id> --parser grobid --pdf <file>` or `rforge parse --paper <id> --parser tex --tex <file>` or `rforge parse --paper <id> --parser s2orc --s2orc <file>` or `rforge parse --paper <id> --parser papermage --papermage <file>` writes parser-output manifests with source/version/command, input/output checksums, license constraints, shareability, and reviewer-gate fields; parsed documents include stable offsets, layered annotations, citation spans, parser confidence, and reconciliation-compatible fields
- `rforge parse manifest-policies` lists parser-output license/provenance policies for GROBID, S2ORC-style JSON, PaperMage, CERMINE, Science Parse-style metadata, and Anystyle outputs; the CERMINE adapter seam is represented by `CERMINEXMLParser` and the default fallback policy requires parser conflict review before accepting output
- `rforge parse references --paper <id> --parser anystyle --file <refs.txt> --out <refs.json>` (requires `RFORGE_ANYSTYLE_CMD`) writes an Anystyle parser-output manifest beside the parsed references
- `rforge parse compare --left <parsed.json> --right <parsed.json> --out <report.json>`
- `rforge parse quality --parsed <parsed.json> [--parsed <parsed.json>...] --out <report.json>` writes a reviewer-gated parser quality/confidence report across GROBID, S2ORC-style JSON, PaperMage, CERMINE, Science Parse-style metadata, and Anystyle reference output without auto-accepting conflicting fields
- `rforge parse maintenance-risk --out <report.json>` writes stale-parser maintenance/risk scores and comparative parser benchmark fixtures; historical fallbacks such as Science Parse require a maintenance-risk review gate before enablement
- `rforge parse arbitrate (--left <parsed.json> --right <parsed.json>|--parsed <parsed.json> --parsed <parsed.json>...) --out <report.json> [--accept <parser> --reason <text> --reviewer <name>]` scores GROBID/S2ORC-style/PaperMage/CERMINE/Science Parse/Anystyle parser output per field, compares raw text/offsets/warnings, routes conflicts to review, and records why one parser output was accepted, including field-level multi-parser reconciliation outputs
- `rforge parse normalize-refs --parsed <parsed.json> --source crossref|openalex|semantic-scholar|ads --out <report.json>` preserves raw reference strings, parser name/version/confidence, request/response provenance, match confidence, candidate counts, and reviewer-visible ambiguity queues; `NormalizeParsedReferencesAcrossConnectors` combines Crossref, OpenAlex, and Semantic Scholar normalization reports for multi-source review
- `rforge parse review-refs --parsed <parsed.json> --out <report.json> [--threshold 0.75]`
- `rforge parse adjudicate-ref --parsed <parsed.json> --index <n> --decision accept|correct|reject|defer --reviewer <name> --reason <text> [--title <text> --doi <doi> --raw <text> --log <jsonl>]` persists parsed-reference reviewer decisions to `data/reference-adjudications.jsonl` by default
- `rforge parse adjudicated-refs --parsed <parsed.json> [--log <jsonl> --out <report.json> --matches <normalization.json> --ambiguity-out <queue.json>]` exports adjudicated references with accepted/corrected/rejected/deferred/unreviewed counts and reviewer-persistent ambiguity queues linked to match/provenance metadata
- `rforge knowledge query --project <path> [--term <text>]` builds and queries the project knowledge graph by merging library collections/tags/concepts, citations, parsed references, evidence items, screening decisions, analysis runs, report claims, and provenance events
- `rforge knowledge path --project <path> --from <node-id> --to <node-id>` finds an offline shortest path through the local project knowledge graph
- `rforge --project <path> graph papers` downloads legal/OA PDFs when library metadata has PDF URLs, extracts text/images under gitignored `documents/`, then writes `data/knowledge-graph.json`, central-node/community/path report `data/knowledge-graph-report.md`, and browser-openable interactive force-directed `data/knowledge-graph.html`
- `rforge benchmark run --set <dir> [--replay|--record] [--split dev|held_out] [--out <report.json>]` scores the [research-quality benchmark contract](benchmark/spec.md). Default replay is network-free and accepts only checksum-locked sets; default split is `held_out`. Requests, retries, redirects and clock checkpoints must match recorded API bytes. The harness uses actual connectors, normalization and production dedupe, rejects reference-review leakage before dedupe, enforces publication-date caps, and reports recall, fixed-denominator precision@K, pairwise dedupe and recorded request/latency counts. Citations/tokens/cost are explicitly unmeasured, not perfect/zero. Initial qualifying adapters are OpenAlex and Crossref (provider `filter` date caps required); other sources fail closed with `date_cap_unenforceable` until they expose enforceable caps/dates. Replay latency is the captured workload, **not** a new implementation speed measurement.
  - `--record` is the explicit live-network opt-in, accepts only owner-approved sets with no existing snapshots, captures both splits, projects legal metadata (no abstracts/full text), and publishes the complete bundle before atomically locking the manifest. Failed captures retain the approved manifest and discard the incomplete bundle. Newly captured raw identities are unjudged; do not interpret unjudged pairs as correct merges. Never overwrite a locked set: changed inputs/labels require new approval and a new set ID/checksum. Live recording is not a historical database reconstruction.
  - Reports are canonical JSON plus LF on stdout, or at `--out` with a path message on stderr. A scorer-private, mode-0600 raw/membership sidecar is written as `<out>.audit.json`, or to a temporary path announced on stderr. **Never expose sets, review sheets, labels, audits or reports to agents/query planners.** Exit 0 means valid scoring (including poor recall, visible source errors or budget stops), 1 means invalid/checksum/leakage/replay failure, and 2 means usage error. Invalid runs have no usable aggregate. Gold-set precision does not assert that non-gold papers are irrelevant.
- `rforge benchmark discovery --snapshot <json> --scorer <private.json> --baseline <json> --candidate <json> [--lock <sha256>]` compares two ordered discovery runs offline. See [paired discovery v1](benchmark/discovery.md) for the synthetic example, private scoring boundary, partial stops and qualification lock.
- `rforge benchmark cross-tool --out <report.json>` writes explicitly labeled **demo** constants and fixture descriptors; these illustrative numbers are not measured research-quality results and never feed `benchmark run`.
- `rforge index embedding-providers` lists embedding-provider registry entries for local and remote/provider-service models with model IDs, dimensions, license notes, text-egress/consent/redaction policy, vector-index invalidation, and retrieval benchmark compatibility; HTTP embedding/Qdrant runs require `RFORGE_EMBEDDING_CONSENT=1` and `RFORGE_EMBEDDING_MODEL`
- `rforge index rebuild [--backend sqlite|opensearch|qdrant|hybrid]` (writes `data/retrieval.lock.json`; OpenSearch also writes `data/opensearch.mapping.lock.json` and `data/opensearch.bulk-report.json`; Qdrant also writes `data/qdrant.vector.lock.json` and `data/qdrant.index-report.json`, honors `RFORGE_EMBEDDING_DIMENSIONS` or opt-in `RFORGE_EMBEDDING_URL`/`RFORGE_EMBEDDING_MODEL`, `RFORGE_QDRANT_PAYLOAD_PRIVACY=redacted-checksum`, and `RFORGE_QDRANT_INVALIDATE=1`), `rforge retrieve --query <query> [--backend sqlite|opensearch|qdrant|hybrid] [--max-bytes N [--cursor <next_cursor>]]` (unpaged OpenSearch results include highlights when available; see [Evidence pages](#evidence-pages))
- `rforge retrieve benchmark --out <report.json> [--k N]` compares SQLite FTS, OpenSearch, Qdrant vector search, and hybrid ranking on deterministic passage-query fixtures with query-set checksums plus reproducibility/privacy notes
- `rforge retrieve tune-hybrid --queries <queries.json> --lexical <results.json> --vector <results.json> --out <tuning.json> [--k N]` writes calibrated hybrid retrieval tuning files with lexical/vector/backend weights, deterministic RRF calibration method, evaluation scores, selected configuration, reproducibility notes, and query-set checksums
- `rforge research acquire-pdftotext --doi <doi> --pdf-url <url> --license <license> --oa-status <status> --out <parsed.json>` downloads a legal OA PDF and parses it with local `pdftotext`; `rforge research parse-pdftotext --paper <id> --pdf <file> --out <parsed.json> [--title <title>] [--chunk-size N]`, `rforge research screen-queue --out <queue.csv> [--markdown <queue.md>] [--library <library.json>] [--search-results <dir>]`, `rforge research leakage-audit (--parsed <parsed-dir> | --text <text-dir>) --out <audit.json> [--markdown <audit.md>] [--chunk-size N]`
- `rforge screen configure|decide|adjudicate|assign|panel|audit-bundle|queue|prioritize|model-prioritize|uncertainty|active-run|sensitivity|progress|recall|stopping|conflicts`, `rforge prisma counts`
- `rforge screen stopping --stage <title_abstract|full_text|final_inclusion> [--target-recall 0.95]` reports the eligible denominator, unresolved count, reason and recall bounds. Title/abstract uses unique library IDs; each later stage uses only resolved inclusions from the preceding stage. Repair missing or ambiguous IDs and resolve upstream decisions before relying on bounds.
  `currentRecall` is **observed only**: it reaches 1 with the first confirmed inclusion. With decided labels fixed, `recallLower` is I/(I+U) and `recallUpper` is 1, where I counts confirmed inclusions and U (`unscreened`) counts undecided, uncertain and conflicting papers once each. The latest adjudication takes precedence. For example, one inclusion and 99 unresolved papers gives 1% to 100%, not a confidence interval. Bounds are `null` without a confirmed inclusion or reliable membership. `canStop` requires a complete eligible pool and at least one inclusion, even for a lower target. `screen progress` counts papers reviewed, not necessarily resolved.
- `rforge screen active-run --stage <stage> --method active-learning|model|uncertainty --out <run.json> [--target-recall 0.95]` persists ASReview-style active-learning runs with input/decision hashes, seed decisions, ranked output, reviewer progress, stopping diagnostics, and adjudication state
- `rforge screen sensitivity --stage <stage> --relevant <paper-id> --out <report.json> [--target-recall 0.95]` compares balanced exploration/exploitation policies with recall/effort simulations and sensitivity diagnostics
- `rforge screen sensitivity --simulate corpus.json --stage title_abstract --seed 7 --initial s --out report.json` replays a fully labelled local collection without loading or changing project decisions. Use `title_abstract`, `full_text` or `final_inclusion`. Supply a JSON array with one unique `id` and one `include` or `exclude` decision per record, for example:

  ```json
  [
    {"id":"s","title":"Solar","decision":"include"},
    {"id":"a","title":"Solar catalyst","decision":"include"},
    {"id":"b","title":"Battery","decision":"exclude"},
    {"id":"c","title":"Catalyst","decision":"include"}
  ]
  ```

  Repeat `--initial` for ordered seed IDs or omit it for a cold start. All seeds count toward effort. Random shuffles the remaining input with the integer seed. Static ranks once after seeding; iterative reranks after each reveal. Both use the same balanced policy (70% exploitation, 30% exploration) with title and optional abstract text and only revealed decisions.

  `report.json` records the first screened counts at 90%, 95% and 100% known recall, workload saved versus full screening (`1 − screened/N`, **not** WSS adjusted for target recall), and absolute gaps from random in records and workload fraction. With no positives, recall and target metrics are `null`. The report hashes features, labels and the separate `report.json.trace.json` file. Each trace step lists candidates and decisions before selection, then the selected ID, revealed decision, cumulative count and recall. The full trace grows quadratically; keep it private. This retrospective comparison is not a live stopping rule.
- `rforge screen assign --stage <stage> --reviewer <name> [--reviewer <name>] [--per-record N] --out <assignments.json>` assigns reviewers; `rforge screen panel --stage <stage> --out <panel.json>` exports conflict/adjudication panels; `rforge screen audit-bundle --stage <stage> --out <bundle.json> [--assignments <assignments.json> --active-run <run.json>]` exports ASReview-style audit bundles with uncertain queues, frozen dataset, seed labels, ranking iterations, reviewer actions, stopping diagnostics, deterministic random seeds, and model/version metadata
- `rforge extraction schema add`, `rforge extract add|suggest`, `rforge evidence audit`, `rforge evidence grid --out <grid.json> [--parsed <parsed.json>] [--analysis <run.json>]` exports an evidence extraction grid linking fields to support refs, parser offsets, PDF anchors, reviewer status/history, and downstream analysis inclusion; `rforge evidence gaps --out <report.json> [--question <text> --screened-in <paper-id> --parsed-paper <paper-id> --outcome <name> --comparator <name> --full-text <paper-id> --available-full-text <paper-id> --claims <queue.json> --analysis <run.json>]` reports missing outcomes/comparators, screened-in papers without evidence or parsed passages, unsupported claims, incomplete full text, research-question terms without accepted evidence, and analysis-input readiness
- `rforge evidence risk-bias-templates --out <templates.json>` exports RobotReviewer-inspired risk-of-bias schema templates; `rforge evidence risk-bias-suggest --paper <id> --support <ref=text> --out <queue.json> [--model <name> --version <version>]` creates automated judgment queues with exact support text, support refs, uncertainty, model/version metadata, and suggested status; `rforge evidence risk-bias-review --queue <queue.json> --id <suggestion-id> --decision accepted|rejected|corrected --reviewer <name> --out <queue.json> [--note <text>]` records reviewer decisions
- `rforge evidence entity-suggest --parsed <parsed.json> --out <queue.json> [--model <name> --version <version>]` creates SciSpaCy-inspired scientific entity suggestions with passage offsets, abbreviation expansions, entity-link candidates, confidence, and model provenance; `rforge evidence entity-review --queue <queue.json> --id <suggestion-id> --decision accepted|rejected|corrected --reviewer <name> --out <queue.json> [--note <text>]` records reviewer decisions
- `rforge evidence citation-suggest --paper <id> --support <ref=text> --out <queue.json> [--kind query_expansion|screening_rationale|extraction|report_prose --prompt <text> --model <name> --version <version>]` creates citation-locked LLM query-expansion/screening-rationale/extraction/report-prose suggestions where every suggested sentence is linked to exact support and stays `suggested`; `rforge evidence citation-review --queue <queue.json> --id <suggestion-id> --decision accepted|rejected|corrected --reviewer <name> --out <queue.json> [--note <text>]` is required before acceptance
- `rforge analysis prepare [--effect smd|log-odds-ratio|risk-ratio|mean-difference|risk-difference|fisher-z-correlation]|run|engine-compare|method-workbench|sensitivity|influence|moderators|subgroup|meta-regression|publication-bias|bayesian|export`; `analysis run` writes publication-ready styled plots, artifact manifests, settings, checksums, scripts, engine versions, warnings, and report embedding metadata; `analysis engine-compare <run-id> --out <report.json>` writes a PyMARE-style secondary-engine comparison with locks/parity/warnings/deltas; `analysis method-workbench <run-id> --category <name> --out <report.json> [--method <name> --select <method> --reviewer <name> --reason <text>]` compares parser/retrieval/screening/effect-size/publication-bias method choices side-by-side and can record the reviewer-selected method locked into the final report; `subgroup` and `meta-regression` accept `--from-evidence <field>` to derive moderator values from accepted evidence instead of manual per-paper entry; `publication-bias` supports `--method egger|begg`; `bayesian` supports `--method normal-approx|grid`
- `rforge report build --out <file> [--parsed <parsed.json>]` includes per-passage parser/version/source-offset provenance links; `rforge report trace --claims <queue.json> --analysis <run.json> --out <trace.json>` exports citation-to-evidence trace views; `rforge report claim-panel --trace <trace.json> --out <panel.json>` audits generated paragraph/table/figure trace strength; `rforge report final-export --in <report.md> --panel <panel.json> --out <final.md>` blocks export when the panel has unresolved or weak claims; `rforge report audit` checks package/report provenance
- `rforge --project <path> report claim-manifest --in <report.md> --spans <spans.json> --out <manifest.json>` binds reviewed claim IDs and byte ranges to the Markdown and ledger. See the [strict report contract](claim-evidence-schema.md#strict-report-export).
- `rforge --project <path> claim approve --id <id> --reviewer <name>` records a human reassessment of that claim and its current inbox events. Inspect the evidence and notices first. This does not pass any mechanical or semantic check.
- `rforge --project <path> report final-export --strict --manifest <manifest.json> --in <report.md> --panel <panel.json> --out <final.md>` requires all declared claims to pass. Check the ready/declared count and named blockers; failures leave the destination untouched.
- `rforge forge source-fixture --project <path>` writes deterministic artificial-photosynthesis source plans, fake source payload refs, import receipts, and library records from `import_plan`, then advances to `dedupe_review`; `rforge forge reference-fixture --project <path>` adds Zotero/JabRef-style citation keys, collections/groups, tags, notes, annotations, redacted attachment basenames, approved privacy review, and reference-manager fidelity reports while staying at `dedupe_review`; `rforge forge acquisition-fixture --project <path>` writes approved OA/license acquisition metadata, export-safe Document asset metadata, and harmless open-access fixture text from `full_text_acquisition`, then advances to `parser_arbitration`; `rforge forge package-fixture --project <path> --out <dir>` completes the guided Meta-analysis spine from `package_export` to `done` by writing deterministic fixture artifacts, creating a package, and requiring package audit/replay to pass; `rforge package create --out <dir> [--created-by <name> --question <text>]` creates the Reproducible review package directory format with manifest, redaction report, copied project artifacts, and SHA-256 checksums; `rforge package fixture --out <dir>` creates a standalone offline artificial-photosynthesis fixture package for deterministic audit/replay validation; imported reference-manager attachments, notes, and annotations require an approved `oa privacy-review` before packaging/shareable copying; `rforge package archive <dir> <archive.tar>` and `rforge package restore <archive.tar> <dir>` round-trip packages.
- `rforge package verify <package-dir>` inspects a [transferred review package](reproducible-review-package.md#verify-a-transferred-package) offline. Use `--json` for named checks, computed provenance, redaction counts, available replay inputs and blocking reasons. `rforge package audit <dir>` and `rforge package replay <dir>` perform the same audit only. None runs scripts or statistics.
- `rforge [--project <path>] ui [--addr :8080]` serves the local Go + HTMX research cockpit for a research folder (address also configurable via `RFORGE_UI_ADDR`); run multiple instances on different ports to view several projects at once. `rforge --json ui` reports the resolved address, project, and route list without binding a port. Routes: `/` (shell), `/papers` and `/papers/{id}` (read parsed full text + native PDF), `/papers/{id}/pdf`, `/library`, `/artifacts` (PRISMA flow, meta-analysis heterogeneity/plots, interactive pan/zoom/click citation graph with a static SVG fallback), `/notebook` (browsable provenance journal for imports, source refreshes, parser runs, reviewer decisions, extraction edits, analysis reruns, report builds, and `/notebook/snapshot.json` export), `/map` (concept maps, citation neighborhoods, screening priority, parser quality, retrieval hits, evidence coverage, and `/map/snapshot.json` audit export), `/oss`, `/search`, `/projects` and `/projects/switch` (in-browser folder switcher)
- `rforge decisions` lists owner decisions and implementation trackers that intentionally keep remaining TODO items open
- `rforge decisions --check CHECKLIST.md` verifies unchecked TODO items, line references, and tracking issue references are decision/tracker-covered
- `rforge decisions --completion-audit CHECKLIST.md docs/todo-completion-audit.md` verifies decision/tracker coverage plus the closeout prompt-to-artifact audit; JSON output includes `completion_blocked`, `blocked_decisions`, `blocked_decision_ids`, and `license_resolution_verified` so automation does not treat covered TODOs as finished work
- `rforge --json decisions` exposes blocker routing and choice metadata such as `issue_title`, `todo_refs`, `issue_labels`, `milestone`, `options_considered`, and `owner_response_required_fields` for owner-decision automation
- `rforge decisions --markdown` prints a review-friendly decision/evidence table with routing/options metadata
- `rforge decisions --issue-body <decision-id>` prints an owner-decision issue body scaffold
- `make license-decision-live-audit` inspects live issue #1 approval fields; `make license-decision-approval-gate` passes only when the aggregate is `approved:true`
- `rforge paper <id> [<id>...]` resolves one or more papers by DOI, arXiv ID, OpenAlex ID, URL, or title — merges metadata from OpenAlex, Crossref, arXiv, Semantic Scholar, and Unpaywall into a single normalized record with OA status; batch resolution with `rforge paper <id1> <id2> "<title>"`
- `rforge paper --file <ids.txt> [--out <file>]` batch-resolves many IDs from a file (one per line, `#` comments)
- `rforge rank <topic> [--sources openalex,crossref,semantic-scholar] [--limit N] [--out <file>] [--graph <graph.json>]` scores papers by citation count (log), recency (1/(1+age)), and open-access bonus to decide what to read first — prints a numbered ranking with DOIs and arXiv IDs; `--graph` adds citation-graph prestige (log2(2+indegree)) from a `citations expand` graph; use `rforge --json rank ...` for machine-readable output. In either display mode, `--out` saves the complete ranked list and a validator-compatible `<file>.provenance.json` sidecar; it never writes the directory's `provenance.json` (that filename is rejected as an output destination). Output/provenance write failures return a nonzero exit code
- `rforge brief <search-dir> [--out <brief.md>]` summarizes a `search batch` directory: [coverage and recovery](#persistent-research-jobs), queries, papers with DOI/arXiv links and evidence gaps. Inspect without `--out` while a sweep is publishing; only `--out` saves Markdown.
  - The title shows the first query and the number of additional queries. **Top Ranked Papers** follows the saved group order when `ranked-results.json` matches the SHA-256 of `results.jsonl`. Otherwise **Most Recent Papers** lists the newest years first, then titles alphabetically. Run `rforge search rank-results --dir <search-dir>` to create or refresh the ranking; `brief` only reads it.
- `rforge compare <dir1> <dir2> [<dir3>...] [--out <diff.md>] [--labels l1,l2,...]` builds an overlap matrix across search directories (✓ = present), counts shared and unique papers, and lists gaps.
  - Each titled row uses its first nonblank identifier in this order: DOI, arXiv, DOI-form Crossref ID, `pmid:`, `pmcid:`, `openalex:`, `semantic_scholar:`, `ads_bibcode:`, then opaque `crossref:`. DOI-form Crossref IDs match DOIs. Other schemes never match each other.
  - Directory totals count titled input rows. Overlap and gaps count each selected identifier once per directory and omit unidentified rows.
- `rforge [--json] diff <before-dir> <after-dir>` compares two saved `search batch` directories offline without changing them. It checks `manifest.json`, `results.jsonl` and, when present, `batch-state.json`. SHA-256 covers the committed prefix only for checkpointed results. Restore matching batch files if counts disagree.
  - Added and unobserved mean seen on just one side, not publication, removal or retraction. Capture times label searches only. Check query, provider, cap and failure warnings before interpreting differences.
  - Exact identifier groups retain one-based result positions, match reasons and related editions. Missing identifiers and conflicts stay unresolved. Changed fields compare distinct observed values on both sides, not retrieval timestamps or duplicate counts. Use `compare` for an overlap matrix or `search refresh` to run a new search.
- `rforge lit --research-dir <dir> [--out <dir>] [--project <dir> [--questions <file>]]` summarizes topic subdirectories in `LIT.md` with a checksum-bound `LIT.provenance.json` receipt. It does not modify the corpus or call an LLM.
  - **Recurring Terms** lists the first 20 normalized terms found in at least two papers or records. Rank by descending paper/record count, then descending occurrences in titles and abstracts, then alphabetical term. Repetitions within a record increase occurrences only. JSON `keyword_themes` counts all eligible terms, not just the displayed rows. Vocabulary does not establish agreement or disagreement.
  - Count each normalized DOI once, falling back to arXiv ID without its version. Keep every topic membership. For duplicate IDs use the longest trimmed abstract (by character count), then the lexically first abstract, then title. Rows without either ID remain separate and the term table counts records, not distinct papers. JSON `total_papers` counts input rows; legacy `unique_dois` counts distinct DOI and fallback arXiv identities only.
  - **Claim evidence** is unassessed by default. Supply a project to compare [recorded relations and reviewer questions](claim-evidence-schema.md#literature-synthesis) without reading agreement into term counts.
  - **Coverage gaps** reports failed searches, missing abstracts, missing screening decisions and open-access gaps, not open scientific questions.
- `rforge note add|list|clear --project <path> [--paper <id>]` manages per-paper annotations in `data/paper-notes.json`, analogous to a persistent paper-notes layer for later recall
- `rforge history search <term> --research-dir <dir> [--limit N] [--out <file>]` searches across all research topic directories for matching papers by title, abstract, DOI, or arXiv ID — Feynman session-search analog; finds papers across topics with per-dir origin
- `rforge audit paper --input <replication.json> --repo <local-dir> --rev <full-commit> --map <bindings.json>` [compares paper and implementation literals offline](#paper-implementation-audit)
- `rforge replicate <doi|arxiv-id> [--out <plan.md>] [--record-out <record.json>]` resolves paper access, repositories and method summary separately from the replication checklist
- `rforge replicate --input <v1.json> [--out <plan.md>] [--record-out <record.json>]` checks [per-result evidence offline](#replication-readiness-v1)
- `rforge draft <doi|arxiv-id> [--out <draft.md>]` generates a structured research-note draft from a resolved paper: identifiers, OA status, method signals extracted from abstract, and placeholder tables for claims, evidence, and limitations — ready for human review and completion
- `rforge draft --search-dir <dir> [--out <draft.md>]` generates the same draft template from a completed search-batch directory, populating topic summary, top-papers table, and gaps from the manifest

Workflow configuration and provenance:

- `paper`, `draft`, and `replicate` use `RFORGE_UNPAYWALL_EMAIL` as the Unpaywall contact; without it, the resolver skips Unpaywall and retains available source metadata. Source endpoints honor `RFORGE_OPENALEX_URL`, `RFORGE_CROSSREF_URL`, `RFORGE_ARXIV_URL`, `RFORGE_SEMANTIC_SCHOLAR_URL`, and `RFORGE_UNPAYWALL_URL` ([resolver](../internal/sources/resolve/paper_resolver.go)).
- Successful `paper`, `rank`, `brief`, `compare`, `lit`, `note`, `history search`, `replicate`, and `draft` runs with the global prefix `rforge --project <path> ...` append a `cli.command` event to `provenance/events.jsonl`; append failures return nonzero instead of reporting success ([dispatch](../internal/cli/workflow_command.go)).
- `lit` and `replicate` outputs include generation timestamps; remote metadata may also change between runs, so their outputs are not promised to be byte-reproducible.
- Validate rank sidecars with `rforge provenance validate <file>.provenance.json` ([rank output](../internal/cli/rank_command.go), [validator](../internal/cli/provenance_command.go)).

### Replication readiness v1

A DOI or arXiv ID gives a metadata plan with result ID `unspecified`. Open access
applies to the paper only. A detected repository is `located` (uninspected);
it does not establish the revision, dependencies, correctness or dataset access.
For separate reported results, supply a local record instead. This route makes
no resolver or network calls:

```bash
printf 'test dev' > paper.txt
rforge replicate --input results.json --out plan.md --record-out checks.json
rforge --json replicate --input results.json
```

Example `results.json` beside that eight-byte `paper.txt` (no final newline):

```json
{
  "version": 1,
  "paper_id": "paper-7",
  "oa": true,
  "results": [
    {
      "id": "table1",
      "requirements": [
        {
          "field": "split",
          "reported_value": "test",
          "unit": "",
          "status": "inspected",
          "source": "paper",
          "paper_locator": {
            "path": "paper.txt",
            "start": 0,
            "end": 4,
            "excerpt_hash": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
          },
          "evidence_hash": "2977e1c1fe73105a013c3dd5e8617f2226fa86e8bf20355311120cbc81e6d24e"
        }
      ]
    },
    {
      "id": "table2",
      "requirements": [
        {"field":"split", "reported_value":"dev", "status":"reported", "source":"appendix"}
      ]
    }
  ]
}
```

- Supply integer `version: 1`, a public `paper_id`, optional boolean `oa`
  (omitted means unknown), and at least one result with a unique stable string `id`.
- Each requirement names a `field`: `repository`, `revision`, `dependencies`,
  `dataset`, `split`, `method`, `parameters`, `seeds`, `compute`, `metrics`,
  `baselines` or `result_artifacts`. Use a string, number or boolean
  `reported_value` (nullable for missing), optional string `unit`, and a public
  `source` label. Repeat a field for multiple items. Label inferences with
  `inferred: <origin>`; omitted fields become `missing` with source
  `inferred: replication v1 checklist`. Use short identifiers and values, not
  documents, excerpts, private paths or secrets.
- Set `status` to `reported` (a claim), `located` (a pointer), `inspected`
  (local paper evidence checked), `missing` (unresolved) or `conflicting`
  (disagreeing sources; record each alternative). Only `inspected` requires
  evidence. If supplied, both hashes and the locator are required together.
  `path` is a slash-separated local text reference relative to the input
  directory, without symlinks or `..`. Use half-open byte offsets `[start,end)`.
  Both hashes are lowercase hex SHA-256: `excerpt_hash` covers those bytes;
  `evidence_hash` covers the entire file, without normalization. A missing file,
  short text or mismatch changes that check to `missing`. Restore the source or
  inspect the new version and update the offsets and hashes before retrying.
- Normal stdout equals the Markdown saved by `--out`. `--json` puts v1 fields
  in `data` alongside `paper`, `oa`, `code`, `planLen` and `out` (basename only).
  Only `--record-out` saves standalone v1 JSON. References stay relative to the
  original input directory; keep that layout when rechecking. Use distinct
  output paths separate from inputs and evidence. Invalid records fail before
  publication; both requested files are replaced together or rolled back.

Inspection checks byte identity, not interpretation. No environment is provisioned,
repository cloned, dataset fetched or experiment run. A plan is not replication.

### Paper implementation audit

Use `checks.json` from `replicate --record-out` above, **not** the `--json`
envelope. Keep `paper.txt` beside it. For a local checkout with a tracked
`config.json` containing `{"data":{"split":"test"}}`, save `bindings.json`:

```json
{
  "paper_id": "paper-7",
  "mapped_by": "Ada",
  "bindings": [
    {"result_id":"table1", "field":"split", "expected":"test",
     "path":"config.json", "pointer":"/data/split", "unit":""}
  ]
}
```

```bash
rev=$(git -C implementation rev-parse HEAD)
rforge audit paper --input checks.json --repo implementation --rev "$rev" --map bindings.json
```

- Use a full lowercase commit hash, not `HEAD`, a branch or a short ID. Save
  that hash for replay. Only regular tracked blobs up to 1 MiB are read;
  dirty edits are ignored. Paths are slash-separated from the repository
  root. Escapes, symlinks, submodules and invalid revisions fail the command.
- Give the human mapper's name or public identifier in `mapped_by`. Each
  binding selects a v1 result ID and requirement field. `expected` is the
  literal **text** of the reported value (e.g. `"0.001"` for JSON number
  `0.001`, no extra quotes for a string). It must occur as a whole value in
  the cited byte span. Only `reported` or `inspected` entries with verified
  document and excerpt hashes can supply a reported value. Restore stale
  evidence and regenerate the record before retrying.
- Choose one selector: an RFC 6901 JSON `pointer` (`""` for the root), or
  inclusive one-based `"start_line":2, "end_line":2` instead of `pointer`.
  The selected text must be a single JSON scalar, not an assignment,
  expression, array or object. Give the implementation `unit` explicitly
  (`""` for unitless). No unit conversion, string coercion or numeric tolerance.
- Markdown lists observations in binding order; `--json` returns `data.commit`,
  `data.paper_id`, `data.mapped_by` and `data.observations` with paper byte
  ranges, digests and implementation path, line and blob ID where available.
  `match` and `mismatch` compare literals only. Absent evidence, pointers or
  files (including `result_artifacts`) are `missing`; competing bindings for
  the same result, field and expected text or duplicate keys are `ambiguous`.
  Uncertain selectors, unsupported literals and unit differences are
  `unresolved`. Findings return exit 0, not scientific approval or proof that
  a default was used. No checkout, build or experiment is run.

## Saved searches and the project inbox

```bash
rforge --project review watch add solar --source openalex --query "solar cells"
rforge --project review --json watch run solar
rforge --project review --json inbox
```

Use a unique name and one scholarly connector (`openalex`, `crossref`,
`arxiv`, etc.). A manual run requests one page (limit 25) using the saved
query. To opt into [Wigolo paper search](#web-search-with-wigolo), configure
its loopback endpoint first and use `--source wigolo` (limit 20). Check
`run.Wigolo` or inbox `diagnostics` for partial results and discarded hits.
No preset, polling, PDF download or automatic library inclusion is involved.

`run.NewCount` and `run.Records` report additions to `data/inbox.json`.
`run.FirstSeenCount` compares with complete observations by this watch, even
if another watch already found the paper. Exact, non-conflicting identifiers
can group results across sources; inspect `SourceRefs` for origins. A title
update keeps PDF approval; distinct revisions and conflicting identities
start unapproved. Unidentified payloads enter `needs_review` once per source
and payload digest. Old synthetic entries remain `legacy_unverified`.

### Reviewing changes and repeating a refresh

```bash
rforge --project review --json watch run solar --notice-csv notices.csv
rforge --project review --json inbox
```

Use the same local Retraction Watch CSV columns as `library notices`. To
check an approved list instead, replace `--notice-csv notices.csv` with
`--notice-doi 10.5555/a --notice-doi 10.5555/b`. At most ten DOI flags are
accepted; each distinct normalized DOI authorizes one Crossref request.
Without either option only saved notices are read. `NoticeCoverage` refers
to this check, not the paper's status. Inspect `NoticeReview` for gaps.
No match, a failed check or a paper missing from a page never establishes
clearance or withdrawal. Fix the input or connection and repeat the command;
notice events already recorded are not duplicated. For scheduled refreshes,
have an external timer run that same `watch run` command with absolute paths,
the connector environment and explicit notice inputs. Serialize all writers
for the project and check the exit status before reading the inbox.

`changes` compares the latest page with each paper's last complete observation;
partial pages never replace that baseline. `impacts` links metadata changes,
version candidates, changed local passages and saved notice types to current
claim IDs and digests. Follow `eventId` and `source` to the notice ledger or
the observation pair; `priorEvidenceDigest` and `currentEvidenceDigest` are
the two metadata hashes, cited and recomputed passage hashes, or cited and
incoming evidence hashes for notices and related versions. If a citation lacks
a passage hash and its quote no longer matches, the prior digest hashes the
cited quote instead. `inbox` recomputes
these rows offline for all watches and the full claim ledger. A new paper
without an evidence link has only its saved watch names in `Topics`, not an
inferred claim. Review the evidence yourself; no conclusions are revised.

`data/watch-<WatchKey>.json` holds v1 runs keyed by name, source and query
digest. Each run preserves all observations (`new`, `changed`, `unchanged`),
including identifiers, source references and available author and version
metadata. `RunID` matches the `watch.refresh` provenance event's `run_id`.
Source failures record `watch.refresh.failed` separately; retry after restoring
access. For `watch_busy`, wait for the writer to finish. After interruption,
retry the command to recover the last committed state. Repair malformed JSON
from a known-good copy rather than deleting the inbox or history.

## Web search with Wigolo

Install [Wigolo](https://github.com/KnockOutEZ/wigolo) separately and run
`wigolo serve` in another terminal. ResearchForge does not start the daemon.
**Setting `RFORGE_WIGOLO_URL` opts in to web search:** Wigolo may send your
query to third-party search engines and keep results in its local cache.
Get consent before sending someone else's queries. Use a trusted HTTP loopback
IP and port (see [connection and token settings](external-services.md#wigolo-web-search)).

```sh
export RFORGE_WIGOLO_URL=http://127.0.0.1:3333
rforge search --query "solar cells"
rforge --json search web --query "solar cells" --limit 10
```

Both forms return ranked general web hits. Only `--query` and optional `--limit`
are accepted (default 5, range 1–20). Text shows titles and URLs; partial
results include a warning on stderr. JSON includes `data.status`, `reason`,
`engines_used` and `results`. An empty search succeeds; a failed search exits
nonzero without falling back to another provider. Check that the daemon is
running and the URL matches its listener. No hits are written to a project.

Unset `RFORGE_WIGOLO_URL` to disable web search. Then `search --query` requires
`--source` again, and `search web` reports how to configure the URL.

### Identifiable papers from Wigolo

With the same configuration and consent, name `wigolo` explicitly. No preset,
including `all`, selects it. For example:

```sh
rforge --json search --source wigolo --query "solar cells" --limit 10
rforge search batch --query "solar cells" --sources wigolo,openalex --out research/solar
```

The paper route keeps titled DOI and arXiv links, not ordinary web pages.
It makes one request for at most 20 hits, even with the default limit of 25;
the direct source keeps its requested limit. There are no filters, follow-up
lookups or downloads. Batches containing `wigolo` reject `--fetch-pdfs`.
If `missing_source_configuration` appears, set `RFORGE_WIGOLO_URL` or use
`--continue-on-error` to skip the source without spending a request.

Inspect `data.wigolo` for a single search. In batches, `manifest.json` and
job result `data.diagnostics` list the exact source, query, raw TSV path,
record count and `wigolo` summary (`Status`, `Reason`, `EffectiveLimit`,
`Discarded`). Text output warns about partial results or discarded hits.
Even zero retained papers can be a completed pair: `batch-state.json` stores
the summary and `--resume` skips that pair. Check `SourceRefs[].Metadata`
for `url` and `status` in **undeduplicated** `results.jsonl`; raw TSVs remain
DOI and title, with an empty DOI for arXiv-only records. Use MCP `search`
with `sources: ["wigolo", "openalex"]` for the same durable job.

## Rank a saved batch

```sh
rforge search rank-results --dir research/solar
rforge --json search rank-results --dir research/solar
```

Run this offline after `search batch` reports `stop_reason: completed`.
It writes `ranked-results.json` (schema version `1`); `--json` returns the
same object under `data`. This does not change `rank <topic>` or the batch inputs.

- `groups` uses review identity, not title deduplication. Each group lists
  zero-based `recordIndexes` into undeduplicated `results.jsonl` and matching
  `positions` with source, query, identifiers, URLs and one-based paper rank.
  Only the best rank per source contributes `1 / (60 + rank)`; repeated hits
  show zero contribution. `nasa-ads` and `ads` share one vote and one yield
  under `ads`. Higher sums come first, then stable group ID.
- `sources` counts groups found only by that source (`unique`) or also found
  by another (`overlap`). `pairs` preserves completion order and Wigolo
  diagnostics even for zero papers. Discarded web hits earn no votes.
- `checksums` contains SHA-256 hex digests of `batch-state.json`, the committed
  `result_count` prefix of `results.jsonl`, and each raw DOI/title file.
  If a pair count, path or row cannot be verified, the previous ranking stays
  intact. Restore matching files from the same batch before retrying.

## Patent search without an API key

Use Google Patents in your browser, then import its search-result CSV:

```sh
rforge search patents --query "solid state battery" --open
# Download the search results as CSV in your browser.
rforge --project ./my-research search patents import \
  --csv ./patents.csv --query "solid state battery"
rforge --project ./my-research --json library patents
```

Without `--open`, the search command only prints the URL and import instructions.
This also works on a headless host. `--open` launches the default browser through
`xdg-open` on Linux, `open` on macOS, or `rundll32` on Windows. If launch fails,
the command returns an error with the URL for manual use. With `--json`, it returns
the URL and launch status. Explicit `--open` still launches the browser.

No API key is needed. ResearchForge does not crawl Google Patents or call its
undocumented search endpoint. Opening the URL sends the query to Google through
your browser. CSV import and `library patents` are offline.

The importer accepts UTF-8 CSV with `id` and `title` columns, an optional BOM,
and an optional `search URL:` preamble. Column names are case-insensitive.
It preserves assignees, inventor/author text, priority dates, filing/creation
dates, publication dates, grant dates, result links, and additional columns.
Dates must be empty or use `YYYY-MM-DD`. Missing result links are derived from
the publication number. Missing metadata is not inferred from other records.
Malformed CSV or invalid records reject the whole import.

Files under the project directory:

- `data/patents.json`: patent publications, separate from the paper library.
- `raw/patents-<sha256>.csv`: the exact imported CSV bytes.
- `provenance/events.jsonl`: import query, source filename, checksum, engine
  version, timestamp, and counts.

Each publication also has source references with the raw CSV path, checksum,
query, one-based data-record number, and import time. Import time is not the
original retrieval time. The supplied query is user-declared. Any search URL
from the CSV preamble is retained separately.

Deduplication uses the publication number with hyphens removed and letters
uppercased. Different publications with the same title stay separate, including
applications and grants. Patent families are not merged. On repeat publications,
existing metadata stays unchanged and new source references are added.
The raw CSV retains conflicting metadata. If provenance cannot be saved, the
patent-store and raw-file changes are rolled back. Run imports one at a time
per project.

This workflow does not join `search batch`, paper ranking, bibliography generation,
or the paper library UI. It does not download patent PDFs, assess legal status,
or establish exhaustive coverage. Google can change its export format. Review
source terms and query privacy before browser use or sharing saved files.

## Bibliography scopes

For a bibliography before screening or PDF download:

```sh
rforge citations build --research-dir ./research --scope discovered
```

Discovered scope reads saved `results.jsonl` files in immediate topic directories,
using only saved titles, authors, years, venues and identifiers. It makes **no
network requests**, does not read PDF directories or screening logs, and does not
invent missing metadata. Records without a DOI or arXiv ID are skipped. Exact,
trimmed DOI-first/arXiv-fallback keys are deduplicated across topics; the first
record in topic-name/file order wins without field merging. Citations sort by
first-author surname, then year; discovered ties retain that deterministic order.
Malformed input fails without changing output.

Markdown prominently labels the bibliography **Unscreened search metadata — not
evidence of inclusion or full-text review**. This does not approve inclusion or
replace human review gates. An empty discovery still produces a labeled, empty
bibliography. Default output is `<research-dir>/CITATIONS.md`; `--out` selects
another Markdown destination, with transactional replacement and symlink protection.

`rforge --json citations build --research-dir ./research --scope discovered`
returns citations on stdout only, adding `scope: "discovered"` and
`screening_status: "not_assessed"` alongside the existing `count`, `citations` and
`warnings`. It never writes Markdown, even with `--out`.

Omitting `--scope`, or specifying `--scope downloaded`, preserves the existing
PDF-backed selection, Crossref/arXiv enrichment and metadata warnings. Downloaded
scope does not itself establish screening approval either. A missing or invalid
scope value returns usage error (exit 2) before reading inputs or changing outputs.

## Approved discovery rounds

Save just `data.discoveryPlan` from `rforge --json protocol plan-sources --question "Rain in cities?" --concepts concepts.json` as `plan.json`. Use a fresh output directory. Preview makes no requests and writes nothing. Review every row and source, the depth, request cap, limit (default 25), seed IDs and both directions before approving. For a full seven-source compiler plan, configure the local Wigolo provider and use comprehensive depth.

```sh
rforge --json search discover --plan plan.json --out round --depth comprehensive --max-requests 20 --seeds S1,S2 --texts texts.json --preview
# Only after human review: supply data.planDigest and data.runDigest respectively.
rforge search discover --plan plan.json --out round --depth comprehensive --max-requests 20 --seeds S1,S2 --texts texts.json --approve-plan "$PLAN_DIGEST" --approve-run "$RUN_DIGEST"
```

`--texts` is optional: pass only approved local JSON passages, e.g. `[{"id":"a","text":"storm runoff"},{"id":"b","text":"storm water"}]`. Repeated terms and their passages stay in `next-draft.json`; nothing executes that draft. Omit `--seeds` to search only. Otherwise each named Semantic Scholar paper gets one references call and one citations call, never recursive expansion. The run digest binds the full ordered plan, sources, seed order, directions, local text digest and effective limits. A mismatch requires a new preview and review, not a budget reset.

Only listed pairs run, grouped by first-seen query in row order within each query. [Depth limits](#search-budgets-and-stop-reasons) apply (including Semantic Scholar as a source); `--max-requests` may lower the cap. Each connector dispatch reserves one request before starting, even on failure or interruption. Observable HTTP retries are separate. On `error_threshold` repair the failing source; after interruption or failure add `--resume` to the same approved command. It skips completed pairs, retaining cumulative usage. A saturated or exhausted plan needs human review before another round.

`manifest.json` is the v1 checkpoint and gap report. Round pair indices are zero-based into `completed` in `results.jsonl` append order. Citation pairs use `references:<id>` or `citations:<id>`; edges point from citing to cited paper and retain the parent and direction. `ranked-results.json` uses the same identity groups and source votes as `search rank-results`, including partial results. Novel records count groups first seen in each round; duplicate rate is the fraction of hits beyond the first per group. Empty concepts require all their rows to have completed without hits; missing work is not evidence of a gap.

## Search budgets and stop reasons

`search batch` defaults to **standard**. Presets bound the first query variants and sources in the supplied order; they do not generate queries or automatically escalate depth.

| `--depth` | Query variants | Sources | Requests | Low yield: new unique records/query | Consecutive low-yield queries | Consecutive errors |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `quick` | 3 | 2 | 6 | < 1 | 2 | 3 |
| `standard` (default) | 10 | 5 | 50 | < 2 | 3 | 5 |
| `comprehensive` | 30 | 20 | 600 | < 1 | 5 | 10 |

`--max-requests N` overrides the preset's total request cap (positive integer). A request is one connector search invocation, including a failed or interrupted attempt; connector-internal HTTP retries and multi-endpoint lookups are not separate budget units. `--limit` still bounds records requested per invocation.

Both `manifest.json` and `batch-state.json`, plus `--json` output, expose:

- `budget`: effective depth, query/source/request caps and thresholds (`max_api_calls` uses the graph budget's `MaxAPICalls` naming).
- `requests_used`: cumulative dispatched attempts, checkpointed **before** each call.
- `coverage`: `unique_records`, per-query `new_unique`/`complete`, and `consecutive_low_yield`. Yield counts newly added records under the same DOI/title dedupe policy as aggregate output, across all selected sources for a query. Failed/incomplete queries cannot signal saturation. This measures retrieval yield, not relevance or proof of exhaustive coverage.
- `stop_reason`: `completed` (selected sweep attempted, possibly with failures under `--continue-on-error`), `budget_exhausted` (query, source or request cap), `coverage_saturated`, `interrupted`, or `error_threshold` (consecutive failed attempts reach the preset threshold). Graceful SIGINT/SIGTERM retains exit 130/143; normal structured stops return 0. Without `--continue-on-error`, the first error remains fail-fast/nonzero.

Re-run the same command with `--resume` to skip completed pairs and retry failed/pending ones. Omitting budget flags preserves the checkpoint's budget; it never replenishes requests. An explicit `--depth` selects that preset, and an explicit `--max-requests` sets a new **total**, not additional allowance. Raise it to continue a capped run, or explicitly choose comprehensive when warranted. Changed query/source lists reconcile the coverage signal without resetting request usage. Failures remain recorded until actually retried successfully. Error streaks reset on resume.

The checkpoint's `result_count` identifies the committed prefix of `results.jsonl`; resume discards uncheckpointed or torn trailing appends before recomputing yield. Legacy checkpoints without this field retain their full results and infer minimum request usage from recorded completed/failed pairs. A fresh fail-fast run still rolls back all batch artifacts; a failed resume restores prior results but retains consumed request usage. `search resume --failures ...` retries only listed failures through the same budget service when a batch checkpoint exists; it cannot bypass its cap.

`citations expand --json` uses the same typed `stop_reason` and reports `requests_used`; Semantic Scholar recursive expansion no longer encodes `budget_stopped` in `rawRef`. Its `--max-api-calls` counts references and citations separately for `--direction both`.

Implementation: [search service](../internal/search/batch.go), [checkpoint/resume](../internal/search/batch_state.go), and [shared stop reasons](../internal/sources/core/graph_budget.go). Update this section when preset values, checkpoint accounting, or stop semantics change.

## Persistent research jobs

Each `search batch` registers a job under `<out>/jobs/`; its ID appears as
`job_id` in JSON output and `job:` in text output. Inspect or resume it with:

```sh
rforge jobs list --dir ./research/topic
rforge jobs status <id> --dir ./research/topic
rforge jobs resume <id> --dir ./research/topic
```

`--dir` defaults to the current directory. With `--json`, list returns
`data.jobs` and status returns `data.job`, including `id`, `kind`, `status`,
`progress.completed`, `progress.total`, and `stop_reason`. Progress counts
committed pairs in the selected worklist; budget or saturation stops can finish
before total progress is reached. Statuses are `queued`, `running`, `completed`,
`interrupted`, and `failed`. Published search results are saved in `data.job.result`
as the same `{"ok":...,"data":...}` envelope printed by `search batch --json`,
including manifest and output file references; older jobs may lack `result`.

`rforge --json brief <dir>` and `rforge --json jobs status <id> --dir <dir>`
(and MCP `research_status` and `job_status`) add `data.summary` version 1.
`job.status` describes execution. Even a `completed` job can have `partial`
coverage after a rate limit or `blocked` coverage if all sources failed.
`complete` means all selected pairs succeeded, possibly with zero hits, not
that the literature is exhausted. `unknown` means the artifacts cannot establish
coverage, for example a legacy manifest or a superseded job. Missing counts
are `null`. Do not attribute current directory results to an earlier job.

- `requests_used` counts cumulative connector attempts. `attempted_pairs`,
  `completed_pairs`, `failed_pairs` and `pending_pairs` count distinct pairs
  on the current worklist. A successful retry replaces the earlier failure.
- `records` and `deduped` count committed evidence. `artifacts` lists relative
  references. `retry_candidates` samples up to five failed pairs by one-based
  query number and source, without copying provider errors.
- Read `stop_reason` and `next_action` before acting. Wait for a live writer.
  For interruption, use `jobs resume` only for a resumable job. Never resume a
  completed job by ID. After backoff or repair, use `search resume --failures
  <dir>/failures.jsonl --out <dir>` only when the list matches remaining failures.
  Pending pairs require the original batch with `--resume`. At a cap, obtain
  approval before raising the total budget; never restart to reset usage.
  Restore damaged checkpoints and their matching results before continuing.

Jobs run in the invoking process, never a detached daemon. A process-held lease
allows only one job writer per research directory. Inspecting a live job does
not interrupt it; after its host exits (including SIGKILL), the next inspection
or resume persists `interrupted`. Resumption uses saved, resolved queries and
options, so the original query file is not required. Connector credentials and
endpoints still come from the current host configuration. Completed pairs and
consumed request budget come from `batch-state.json`. Fail-fast artifact rollback
is preserved; its durable job record remains `failed` and can be retried.

Implementation: [job service](../internal/jobs/persistent.go),
[search integration](../internal/search/batch.go),
[shared request](../internal/search/jobs.go), and
[CLI adapter](../internal/cli/jobs_command.go). Update this section when job
lifecycle, request persistence, or command flags change.

## Evidence pages

```sh
rforge --json --project ./study retrieve --query atlas --max-bytes 1024
rforge --json --project ./study retrieve --query atlas --max-bytes 1024 --cursor "$next_cursor"
```

Copy `data.next_cursor` from each response into the next request. Stop when
it is absent. MCP `evidence_retrieve` takes `{"project":"./study","query":"atlas","max_bytes":1024}`;
add `cursor` to continue. Repeat the project, backend, query and byte limit.
Omit both paging arguments for the original response. Paging selects JSON
output. The 1024–65536 byte limit covers compact UTF-8 JSON for `data`,
including escapes, IDs, hashes and cursor, not the CLI envelope or MCP
transport. Bytes are not tokens; host token savings are unmeasured.

Append `results[].Text` in order. `Start` (inclusive) and `End` (exclusive)
are byte offsets within the backend passage, not document offsets. Fragments
retain `PaperID`, `SectionID`, `PassageID` and `ContentHash` (`sha256:` plus
hex for the entire returned passage text), without duplicate highlights.
These are retrieval previews, not verified quotations. Check the full passage
against stored evidence before quoting. Paging cannot recover redacted text.

Each continuation reruns retrieval, including any configured embedding and
remote requests. It pages only the backend's returned list, not beyond its
limit. A changed ordered result digest, different request context or edited
cursor requires restarting without the cursor. Unrelated index changes are
not detected. If metadata and the next character cannot fit, increase the
byte limit; no passage is silently skipped.

## MCP stdio server

### Standalone client setup

Any MCP client supporting local **stdio** servers can launch the installed
`rforge` binary directly. No ResearchForge plugin, SDK installation, credentials,
or initialized project is required to connect and list tools. First [install the
engine](../README.md#quick-start) and verify support:

```sh
rforge capabilities --json --require mcp=1
rforge mcp serve
```

The server waits for an MCP client on stdin; a quiet terminal is expected, not a
startup failure. Normally let the client launch it rather than starting a second
process yourself. Merge this entry into a client configuration using `mcpServers`:

```json
{
  "mcpServers": {
    "research-forge": {
      "command": "rforge",
      "args": ["mcp", "serve"]
    }
  }
}
```

If your client uses a different config format, set its transport to stdio and
copy the same command and argument array into its local-server fields. Do not
supply a URL or use `--json`: stdout is already exclusively newline-delimited
MCP JSON-RPC, with diagnostics on stderr. There is no HTTP listener, startup
search, index opening, or project creation. This is standalone, manual setup;
plugin-managed registration is separate.

Use the absolute installed executable path for `command` if the client's `PATH`
differs from your terminal (on Windows, use `rforge.exe` and JSON-escaped paths).
To set a default project for library imports during search and evidence retrieval,
replace `args` with `["--project", "/absolute/path/to/review", "mcp", "serve"]`,
equivalent to:

```sh
rforge --project /absolute/path/to/review mcp serve
```

The project is not created at startup. Relative project paths and tool arguments
such as `dir`, `dirs`, and `out` resolve from the **server process's working
directory**, not the config file's directory; use absolute paths when uncertain.
Pass connector credentials and endpoint overrides through the client's server
environment settings or inherited environment, just as for CLI commands. Keep
secrets out of versioned configuration. Retrieval still needs an existing index
and any backend-specific configuration/consent.

### Offline connection smoke check

Reload/reconnect the client after saving its config. Its MCP initialization must
identify the server as `rforge`; `tools/list` must return exactly `search`,
`web_search`, `job_status`, `source_get`, `research_status`, `compare`,
`claim_check`, and `evidence_retrieve`.
Initialization and tool discovery use no network or project data. Do not call
`search`, `web_search` or `source_get` for this offline check: those operations
can contact external services. Disconnecting should stop the server cleanly.

If launch fails, verify the executable path and the client's stderr log. If the
capability check fails, upgrade the engine; installing a skill alone does not add
MCP support. If artifact paths are wrong, check the server's working directory or
pass absolute paths.

### Tools and CLI equivalence

MCP is a thin adapter over the same services, persistence, search budgets and
provenance as CLI. Prefer typed MCP tools when registered in an agent host; use
CLI for shell scripts, offline batch automation, resuming jobs, or commands not
in this allowlist. Equivalent inputs produce equivalent research results, not a
separate MCP research workflow.

| Tool | Arguments | Equivalent CLI JSON operation |
| --- | --- | --- |
| `web_search` | `query`; optional `limit` (1–20, default 5) | `search web --query <text> [--limit N] --json`, ordered general hits without a job |
| `search` | `dir`, `queries` array, `sources` array; optional `limit` (25), `depth` (standard), `max_requests`, `continue_on_error`, `stats` | `search batch --out <dir> --query ... --sources ... --json`, asynchronously |
| `job_status` | `dir`, `id` | `jobs status <id> --dir <dir> --json` |
| `source_get` | `id` (identifier, URL, or title) | `paper <id> --json`, using `sources.ResolvePaper` |
| `research_status` | `dir`; optional `out` | `brief <dir> [--out <file>] --json` |
| `compare` | `dirs` array; optional `labels` array, `out` | `compare <dirs...> [--labels <csv>] [--out <file>] --json` |
| `claim_check` | `id`; optional `project`, `semantic_support` (agent-reported assessment, not approval) | `--project <path> claim check --id <id> --json` for offline checks without the optional assessment |
| `evidence_retrieve` | `query`; optional `project`, `backend` (sqlite), `max_bytes`, `cursor` | `--project <path> retrieve --query <query> [--backend sqlite\|opensearch\|qdrant\|hybrid] [--max-bytes N [--cursor <next_cursor>]] --json` |

Successful results preserve the CLI `{"ok":true,"data":...}` envelope in MCP
`structuredContent` and JSON text content. Results contain compact summaries,
metadata, bounded evidence passages, and artifact references, not full documents.
Invalid arguments or engine errors are MCP tool errors. Connector credentials,
endpoints, rate limits, and retrieval-backend privacy policy remain the CLI's.

For example, call `search` with
`{"dir":"./research/topic","queries":["battery recycling"],"sources":["scholarly-fast"],"depth":"quick"}`.
It returns `data.job_id` immediately. Poll `job_status` with that ID and the same
`dir`; a completed job's `data.job.result` contains the `search batch --json`
response, including its `manifest` path. Identity and timestamps differ between
separate executions; the shared engine publishes the same fixture results and
manifest fields. Search inherits the server's project for library imports.

Jobs run in the server process, not in the tool-call context or a detached daemon.
Searches sharing the configured project are serialized within the server to
protect library import/rollback, even with different output directories.
Disconnect or SIGINT/SIGTERM cancels active search work and paper resolution,
saves resumable search checkpoints, and joins the workers before exit. A queued
job waiting for a busy directory remains resumable. Use `rforge jobs resume <id> --dir <dir>` to continue
an interrupted or queued job. No approval, claim-acceptance, full-text acquisition,
or export tools are registered.

Implementation: [MCP adapter](../internal/mcp/server.go),
[CLI host wiring](../internal/cli/mcp_command.go), and
[offline parity/lifecycle tests](../internal/mcp/server_test.go).
Update this section when the tool allowlist, schemas, or lifecycle changes.

## Capability report and compatibility checks

`rforge capabilities --json` is an offline, read-only engine compatibility report.
It needs no project, credentials, network, or external tools. The usual JSON envelope
is `{"ok":true,"data":{...}}`; `data` contains:

- `name`, `version`, `commit`, `date`: the same build metadata as `rforge version`.
- `capabilities`: a map of family names to positive integer contract versions.
  Currently `search`, `paper`, `brief`, `compare`, `provenance`, and `mcp` each report `1`.
  `claims` is absent until implemented; absence never implies support.
- `error_codes`: the stable codes for this command, listed below (not a catalog of
  every error emitted by other commands).

Contract versions are minimum-compatible and monotonically increasing. Consumers
must check every required family, not infer support from the release number or
ignore unknown/missing entries. A reported version must be at least the required
contract version. Without `--json`, the command prints a human-readable report.

For a consumer with `min_rforge_version: "1.0.0"` and required contracts
`search: 1`, `paper: 1`, invoke:

```sh
rforge capabilities --json --min-rforge-version 1.0.0 --require search=1 --require paper=1
```

`--require` is repeatable; all requirements must pass. `--json` also works before
`capabilities`. No check flags means report-only mode. When checks are supplied:

- **Release:** the build version must be at least `--min-rforge-version` (when
  supplied), and all required capabilities must be present and sufficiently new.
- **Exact `dev` build:** skip the release-version comparison, but still verify all
  required capabilities. Never order the string `dev` against a release number.
- **Version syntax:** semantic `MAJOR.MINOR.PATCH` with an optional `v` prefix,
  prerelease, and build metadata. Use SemVer precedence, not lexical comparison;
  prereleases precede their release, and build metadata does not affect ordering.
  Non-SemVer build strings fail closed when a version minimum is requested.

Success exits `0`. Compatibility failures exit `1` with `ok:false` and an `error`
object containing `code`, `message`, `actual`, `required`, and `install` (always
`"install.sh"`); capability gaps also include `capability`. Values of `actual` and
`required` are strings; a missing capability uses `actual:"missing"`. The message
names the gap and points to `install.sh`. The command never installs anything or
changes host settings.

| Code | Meaning |
| --- | --- |
| `version_invalid` | Installed build version cannot be compared to the requested minimum. |
| `version_too_old` | Release version is below the requested minimum. |
| `capability_missing` | A required family is not reported. |
| `capability_too_old` | A reported family has an older contract than required. |
| `usage` | Invalid flags, minimum version, or contract requirement; exits `2`. |

Checks report the first failure: build version first, then required capabilities
in argument order. Usage errors use the standard `error.code`/`error.message`
envelope. A binary too old to implement `capabilities` (or a missing executable)
cannot pass a consumer's compatibility check; the consumer must name that gap and
point users to [`install.sh`](../install.sh), never silently fall back to a version
string. `rforge help --json` includes the capability command.

Behavior source: [command implementation](../internal/cli/capabilities_command.go)
and [public CLI tests](../internal/cli/capabilities_test.go). Update this section
when capability contracts or compatibility/error semantics change.
