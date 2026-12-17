# Preserve raw files when search queries change

status: accepted (2026-12-17)

At `bb6f595`, the [checkpoint](../../internal/search/batch_state.go) distinguishes exact queries.
The [CLI](../../internal/cli/source_commands.go) names raw files using the source, query position and simplified query text.
In an offline test, resuming with `C#` replaced the file for `C++`. Both entries pointed to `raw/search-openalex-001-c.txt`.

**Decision.** Keep support for changed queries in `search batch --resume`.
Each distinct source and query pair must retain its own raw file.
Preserve consumed requests under the [existing budget rules](../cli.md#search-budgets-and-stop-reasons).

## Considered options

- Separate files by exact pair. Researchers can refine a search in place and still inspect the earlier evidence.
- Require a fresh directory whenever queries change. This separates the files but splits one search across checkpoints and budgets.

## Consequences

WHEN a batch starts with `C++` and resumes with `C#` at the same position and source, THEN both checkpoint entries must resolve to their own original contents.
With one request for each query and no retries, the cumulative count must be two.
The file naming scheme can change without changing what identifies a pair.
