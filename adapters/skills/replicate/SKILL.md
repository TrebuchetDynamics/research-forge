---
name: replicate
description: Use only when explicitly asked to run the ResearchForge replicate workflow.
disable-model-invocation: true
---

# Replication plan

Load the `research-forge` methodology skill first, including its engine compatibility
check. It owns research decisions, provenance, verification and human gates.

For the requested paper and plan output file, make this engine call:

```sh
rforge replicate <doi-or-arxiv-id> --out <plan.md>
```

For a user-supplied v1 record with stable result IDs, use the offline route instead:

```sh
rforge --json replicate --input <results.json> --out <plan.md> --record-out <checks.json>
```

Keep output paths distinct from the input and local evidence. Report paper access
separately from each result's requirements. A located repository is uninspected;
inspection verifies local paper hashes and byte ranges, not code or data access.
Surface missing and conflicting checks and label inferred requirements by origin.
Ask for corrected evidence rather than guessing hashes or sharing private paths.

This requests a plan, not permission to execute experiments. Resolve missing inputs
with the user and preserve their scope and restrictions. Use the engine's results;
this adapter supplies no research logic. If rforge is missing or incompatible,
follow `research-forge` installation guidance and stop.
