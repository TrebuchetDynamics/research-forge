---
name: lit
description: Use only when explicitly asked to run the ResearchForge lit workflow.
disable-model-invocation: true
---

# Literature synthesis

Load the `research-forge` methodology skill first, including its engine compatibility
check. It owns research decisions, provenance, verification and human gates.

For the requested corpus and output directory, make this engine call:

```sh
rforge lit --research-dir <research-dir> --out <output-dir>
```

Read Recurring Terms (`keyword_themes` in JSON) as vocabulary, not scientific
agreement. Preserve the paper or record label. Report Coverage gaps separately
from scientific questions.

When given a project, append `--project <dir>` for claim evidence. Add
`--questions <file>` only for a reviewer-supplied JSON array of `claim_id`,
`reviewer` and `question` entries. Keep supports, contradicts and context
separate, including minority findings, passage locators and verification gaps.
Counts are distinct cited papers, not independent studies or votes. Report
unknown fields as unknown. Without a ledger, evidence is unassessed.

Resolve missing inputs with the user and preserve their scope and restrictions.
Use the engine's results; this adapter supplies no research logic. If rforge is
missing or incompatible, follow `research-forge` installation guidance and stop.
