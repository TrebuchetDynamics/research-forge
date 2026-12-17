# Require explicit inclusion before PDF download

status: accepted (2026-12-17)

[ADR 0008](0008-screen-on-title-abstract-before-full-text-acquisition.md) places title/abstract screening before acquisition.
At `bb6f595`, [the fetch command](../../internal/cli/source_commands.go) chooses download URLs from `results.jsonl` without reading the screening decisions.
An offline test server received a request for an excluded paper.

**Decision.** By default, `rforge oa fetch` may request a PDF only if the current title/abstract decision for that paper is `include`.
The paper must also meet the existing open-access requirements.

## Considered options

- Check inclusion before requesting each PDF. This enforces the reviewer’s decision even when the batch contains records at different stages.
- Rely on users to run screening first. The [CSV import](../../internal/cli/screen_dir_command.go) records decisions separately and leaves excluded papers in the search results.

## Consequences

WHEN four otherwise eligible papers have decisions of `include`, `exclude`, `uncertain` and no decision, THEN only the included paper may generate a download request.
For an entirely unscreened batch, the default command must send no PDF requests.
