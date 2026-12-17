# Paired discovery v1

Compare ordered outputs on the same captured inputs, separately from
[`benchmark run`](spec.md). The file comparison below scores existing outputs without running connectors.
Neither mode changes engine ranks, locks or baselines. From the repository root:

```bash
d=internal/benchmarks/testdata/discovery
rforge benchmark discovery --snapshot "$d/snapshot.json" --scorer "$d/scorer.json" \
  --baseline "$d/baseline.json" --candidate "$d/candidate.json"
```

The [fixture files](../../internal/benchmarks/testdata/discovery/) are invented
dev data, not evidence of quality. Expect canonical JSON on stdout with
`status: partial`, macro recall 0.25 → 0.5 and request delta −1. Both arms
retain a failed second question. Identical inputs produce byte-identical reports.
Invalid comparisons exit 1 with no stdout. For example, on `candidate: snapshot
mismatch`, regenerate the candidate against the exact public snapshot; do not
patch the hash. Usage errors exit 2.

## Replay the synthetic discovery workflow

Use `--replay` instead of `--baseline` and `--candidate` to export a development
check from [original synthetic recordings](../../internal/benchmarks/testdata/discovery-replay/):

```bash
d=internal/benchmarks/testdata/discovery-replay
rforge benchmark discovery --snapshot "$d/snapshot.json" --scorer "$d/scorer.json" \
  --replay "$d/http.json" > discovery-pairs.json
```

Each arm compiles a plan, selects the arm's source rows, previews and approves
that **synthetic plan only**, and runs `search discover` in a fresh temporary
project. The regular connectors and saved-result ranker run against injected
HTTP recordings, without service configuration or live fallback. The compiler
gets a public term and, where enabled, an approved synthetic synonym. Private
judgments are never copied into projects or passed to planning.

`arms` records plan, run and ranking digests, chronological calls, stop reason
and edge count. `pairs[i]` is the canonical v1 comparison of `arms[i]` against
`arms[i+1]`, including snapshot and policy hashes. `replay_sha256` pins the
HTTP file. Expected results for the one dev family (four relevant studies):

| Arm | Change from previous arm | Dispatches | Recall | Recall@10 |
| --- | --- | ---: | ---: | ---: |
| direct | Crossref then Semantic Scholar, first occurrence of each group | 2 | 0.25 | 0 |
| fused | Same records and groups, fusion order | 2 | 0.25 | 0.25 |
| variants | Add `drizzle` to `rain` on both sources | 4 | 0.50 | 0.50 |
| wigolo | Add Wigolo paper search for both terms | 6 | 0.75 | 0.75 |
| citations | Add references and citations for the fixed seed | 8 | 1 | 1 |

Fusion moves an overlapping paper from rank 11 into the top ten; it retrieves
nothing new. Each later step finds one additional relevant study. These are
**conditional** differences, not independent effects or real quality estimates.
All arms share the eight-dispatch ceiling, not equal usage. A repeated, failed
or interrupted connector dispatch costs one request. Each arm also observes one
HTTP retry on the first dispatch; that retry does not spend a second request.

Replay accepts one `dev` question, no `--lock`. Use a slug for the base term,
variant and seed. `http.json` maps snapshot capture keys under `responses` to
exact `request` strings (method, request URI and, for Wigolo, JSON body),
`statuses` in HTTP attempt order (0 simulates interruption), and a JSON response
`body`. The snapshot binds the source and ordered raw IDs (Semantic Scholar
paper ID or synthetic `10.9999/` DOI suffix). Missing requests or mismatched
results invalidate replay: on `replay snapshot mismatch` (exit 1, empty stdout),
restore the matching recordings and snapshot. A budget stop instead retains
observed results with `budget_exhausted` and a partial pair.

### Qualification and agent handoff

Do not qualify on this example or tune on the locked v1 benchmark. Before real
measurement obtain a previously unseen, independently approved evaluation set
with families disjoint from development. Freeze arm definitions, versions,
query and seed policy, response universe, budgets and analysis **before**
execution. Keep labels and all review aliases private. Use the held-out paired
input and trusted lock below; a scorer lock alone does not lock the arms. If
results inform tuning, mark the set exposed and obtain a fresh approval and set.

For the separate [agent tier](agent-tier.md), follow its registered paired
protocol with fresh isolated sessions, identical caps and an explicitly ordered
bibliography in both conditions. Score the agent's final or partial bibliography
in submitted order using the [existing metrics](spec.md), not the search ranks.
Keep call logs, arm identities, partner outputs and these development scores out
of blind artifacts. Blind, score and freeze before joining the condition mapping.
Replay measures neither agent performance nor live cost, latency or coverage.

## Preparing inputs

Use strict JSON (`version: 1` in all four files). Use opaque lowercase keys
matching `[a-z][a-z0-9-]*` for IDs, sources, families and approval identities.
Assign a stable raw ID to each captured identifier before running either strategy.
Do not put answers, reference-review aliases or private labels in strategy inputs.

* **Public snapshot**: `split` (`dev` or `held_out`), `policy` (`protocol` =
  `discovery-v1`, nonempty approved `sources`, positive per-question
  `request_limit`) and ordered `questions`. Each has a unique `question_id`,
  distinct `family`, nonblank `input` and a nonempty `captures` map from
  capture ID to `{source, ids}`. Lists of sources and IDs within a capture
  contain no duplicates. This file fixes the whole available response universe.
* **Baseline and candidate**: repeat `split`, `snapshot_sha256` (input digest:
  lowercase SHA-256 of the exact snapshot bytes), `policy_sha256` (SHA-256 of
  RFC 8785 canonical policy JSON without trailing LF) and all `questions` in
  snapshot order. Each repeats `question_id` and `family`, with `status`,
  chronological `calls`, ranked `groups` and optional `usage` (nonnegative
  integer `tokens` and/or nonnegative `cost_usd`). A call specifies `capture`,
  positive nondecreasing `round`, `status` (`ok`, `failed`, `interrupted`) and
  optional nonnegative `http_retries`. One connector dispatch is one request,
  including failed, interrupted and repeated attempts. Transport retries are
  separate. Each group is a nonempty array of `{call, id}` members referencing
  a one-based successful call and an ID in that response. Empty outputs use `[]`.
* **Private scorer only**: `snapshot_sha256` and `questions` keyed by question
  ID. Each contains a nonempty set `relevant` of paper IDs, `labels` mapping
  judged raw IDs to paper IDs (including nonrelevant papers), and nonempty
  `review_aliases` listing forbidden raw IDs. Include all known aliases.
  Relevance need not be reachable. A reference review even in an unreturned
  capture invalidates the comparison. Keep real scorer files and locks outside
  strategy workspaces. Reports contain no labels or returned identifiers.

Dev uses no approval or lock. For qualification, an independent reviewer must
verify disjoint families and the frozen inputs, and supply a trusted `--lock`
(lowercase SHA-256 of the exact private scorer bytes, which in turn pin the
snapshot). The held-out scorer requires `approval` with distinct `curator`
and `approver` keys and a nonempty, complete `dev_families` list disjoint
from every held-out family. The check verifies the supplied lock and metadata,
not the human identities: never derive the expected lock from an untrusted
submission. Do not tune on held-out scores.

## Reading results

`questions` preserves each arm's stop label. `failed`, `interrupted` and
`budget_exhausted` (at the limit) are partial, not invalid; they retain observed
outputs. All other valid rows are `complete`. Exceeding the limit, changing the
policy, or omitting a question invalidates both arms.

* `returned` counts ranked groups after dropping repeated raw-only results and
  compacting known duplicate papers at first rank. Conflicting judged identities
  in one group consume a rank without credit. `source:*` and `round:*` count
  yield attributed to the first member of each retained group.
* Recall divides distinct hits by relevant papers, overall and at 10, 20, 50.
  Precision at each cutoff divides hits by **K**, even for empty or short lists.
  Macro averages over all questions; micro pools numerators and denominators.
* For dedupe, use each raw ID's first group. Within-group pairs are true or
  false merges for equal or unequal judged labels, unjudged if either is absent.
  Judged equal pairs across groups are missed merges.
* `delta` is candidate minus baseline for each metric. Missing usage or retries
  make the corresponding total and delta `null`, not zero.
