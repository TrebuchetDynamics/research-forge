# Three searches you can check yourself

Start with [DART](dart/report.md). You can read every example here without an API key or a new search. Each report asks one question, shows how to check the answer and ends with a short exercise.

| Question | Practice | Records → deduplicated | Successful pairs |
| --- | --- | ---: | ---: |
| [What changed when DART hit Dimorphos?](dart/report.md) | Separate a measurement from a model estimate | 50 → 34 | 17/20 |
| [Is a thermal diode ratio of 1.21 bigger than 26%?](thermal-diodes/report.md) | Check units and denominators before comparing devices | 48 → 42 | 16/20 |
| [What does it mean to put a large mass in superposition?](quantum-mass/report.md) | Find a missing paper by DOI and distinguish two meanings of mass | 42 → 34 | 15/20 |

## Try the first example offline

From the repository root with [rforge installed](../../docs/install.md), run these commands in Bash.

```sh
case_dir=research/first-searches/dart
rforge search stats --dir "$case_dir"
rforge brief "$case_dir"
rforge provenance validate "$case_dir/provenance.json"
```

1. **Check the search.** The [five queries](dart/queries.txt) ran against four sources. Each query paired with each source once. The [checkpoint](dart/batch-state.json) shows 17 successful pairs, three failures and zero pending. The [failure log](dart/failures.jsonl) identifies the three rate limits.
2. **Find the paper.** Open the [generated brief](dart/brief.md). The first title concerns the rotation of Didymos. The question concerns the orbit of Dimorphos. Look for DOI ending `05805-2` in the [full list](dart/results.md), then follow the [report](dart/report.md) to the primary source.
3. **Check the evidence trail.** Expect `agent_reported` for the combined index. ResearchForge recorded the searches and citation graphs in [engine receipts](dart/provenance/runs/). An agent selected sources and wrote the conclusions. Validation checks file integrity and run links. Scientific interpretation still needs review.

Replace `dart` with `thermal-diodes` or `quantum-mass` to inspect the other examples. For a compact machine-readable summary, run `rforge --json brief "$case_dir"` and read `data.summary`.

## Repeat a search with live sources

The following commands contact scholarly services. They save a **fresh run** in a new directory and leave the example intact. Choose a topic by changing the first line. Each line in its query file is a separate search.

```sh
topic=dart
example="research/first-searches/$topic"
out=$(mktemp -d)
echo "$out"
rforge search batch --queries "$example/queries.txt" --out "$out" \
  --depth standard --sources scholarly-fast --limit 3 --continue-on-error --stats
rforge search stats --dir "$out"
rforge brief "$out" --out "$out/brief.md"
```

For your own topic, supply a new plain-text query file. Keep one broad question, one method and at least one alternative explanation in mind when writing variants. Check the source and the exact figure or passage before adding a number to your report.

The saved runs used **rforge v0.2.3 on 19 December 2026**. Each requested at most three records per pair from OpenAlex, Crossref, Semantic Scholar and arXiv. Small result lists keep this exercise readable. A record can be irrelevant or represent another version of the same work. Each file under `raw/` contains DOI and title summaries. The two JSONL result files preserve normalized records before and after deduplication.

All three searches reached `completed` with **partial coverage**. Semantic Scholar returned HTTP 429 on 12 of the 60 pairs. A failed pair tells you nothing about whether matching papers exist. None of the searches reached the low-yield stopping threshold. To recover failures in your own run, wait for the rate limit to clear and follow the [retry guidance](../../docs/cli.md#search-budgets-and-stop-reasons). Keep the original budget and checkpoint. Results and ordering can change over time.

## Follow one reference list

After the live DART search, this optional command asks OpenAlex for references from the momentum paper. The work ID comes from `Identifiers.OpenAlexID` in [the saved records](dart/results-deduped.jsonl).

```sh
rforge --json citations expand --source openalex --paper W4322732450 \
  --direction references --depth 1 --max-api-calls 1 --out "$out/momentum.json"
```

Each report links its three graphs and names the seeds. To repeat another expansion, change the work ID and output filename. Each graph used a separate one-call budget. An edge points from the citing work to a reference. It gives you a reading lead, without establishing agreement.

These are exploratory reading notes. No full papers, formal screening decisions or scientific approvals are included. A fresh search creates engine receipts. To add your own analysis, keep it separate from the generated brief and follow the [provenance instructions](../../skills/research-forge/SKILL.md#provenance-rules-always-required) for a new index.
