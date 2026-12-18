# Reproducible review package

The Reproducible review package is the first "done" artifact for the Meta-analysis spine. It lets a recipient inspect the included evidence, recorded analysis artifacts and reports without the original project. A passing audit establishes consistency with the packaged checksums and the checks listed in the report. It does not authenticate the sender or independently reproduce scientific results.

## Verify a transferred package

```sh
# Sender: use an approved project, or substitute `rforge package fixture --out review`.
rforge --project ./project package create --out review
rforge package archive review review.tar

# Recipient: transfer only review.tar to a clean directory.
rforge package restore review.tar restored
rforge package verify restored
rforge --json package verify restored
```

`package verify`, `package audit` and `package replay` run the same offline audit once. They inspect the executable bit and exact contents of `replay.sh` without executing it. They do not contact sources, run R, fit models or compare newly computed estimates. See [analysis execution](adr/0010-analysis-execution.md) for that separate workflow.

Read `data.verify` (or the existing `data.audit` and `data.replay`):

- `validation_scope: audit_only` and `statistical_execution: not_run` apply even when `ok` is true.
- `checks` lists each check actually performed by `code`, `ok` and `message`. These include path containment, file presence, SHA-256 coverage, privacy scanning and applicable evidence, parser and claim checks. Unsafe references stop further inspection.
- `provenance_level` is computed from the packaged project, not copied from the manifest. A consistent fixture can pass with `unverified` provenance. A conflicting declaration fails the `provenance_level` check.
- `redactions` counts policy entries by action, not individual files. For example, `documents/local/` and `cache/` are intentionally excluded, not missing inputs. See `redaction-report.json` for details.
- `replay_inputs` lists present lockfiles, source plans, records, receipts, extraction schema, evidence and analysis artifacts. Presence does not guarantee that a model can run.
- `blocking_reasons` lists failed checks. Exit 0 means the audit passed, 1 indicates failure and 2 indicates incorrect usage. For `checksums ok=false: checksum mismatch project/reports/report.md`, restore a trusted archive into a new directory and verify again. Do not regenerate checksums to silence the failure.

## Package goals

A package must allow an independent reviewer to answer:

- What question and protocol drove the review?
- Which sources were searched and with what query/version/cursor state?
- Which records were imported, merged, split, screened, excluded, or included?
- Which full-text assets were legally acquired and which were excluded/redacted?
- Which parser outputs and parser-arbitration decisions created accepted passages/references?
- Which evidence items were accepted and what exact source support backs them?
- Which analysis inputs, model settings, tool versions, outputs, warnings, and checksums produced the statistical result?
- Which report claims are supported, weak, blocked, or reviewer-approved?
- Can the package be restored and verified without private local state?

## Required package layout

This illustrative, non-exhaustive tree shows selected package paths, not an implementation-completeness claim. Optional artifacts appear only when present and eligible for export.

```text
review.rforgepkg/
  manifest.json
  checksums.sha256
  redaction-report.json
  replay.sh
  audit-report.json
  project/
    rforge.project.toml
    rforge.lock.json
    provenance/
      events.jsonl
    data/
      library.json
      forge-state.json
      source-plans/
      connector-capabilities.json
      identity-decisions.jsonl
      screening-audit.jsonl
      evidence.schemas.json
      evidence.items.json
      parser-manifests/
      claim-trace.json
    documents/            # only shareable/approved assets
    parsed/
    analysis/
    reports/
```

Current package creation uses `project/provenance/events.jsonl` for the canonical ledger. For legacy compatibility, it selects `project/data/provenance.jsonl` only when the canonical ledger is absent. An invalid canonical file does not trigger fallback. When included, the selected ledger is recorded in `provenanceRef`. See [`Create`](../internal/reviewpkg/package.go) and [`provenance.ReadRelativePath`](../internal/provenance/provenance.go).

`Create` copies the extraction schema from `data/evidence.schemas.json`, accepted evidence from `data/evidence.items.json`, and the library from `data/library.json` into `project/data/`. Existing [offline fixture](../internal/reviewpkg/fixture_test.go) and [provenance-redaction](../internal/reviewpkg/provenance_redaction_test.go) tests cover synthetic package behavior, not approval to export real user data.

The physical archive format may be `.tar`, `.zip`, or a directory during early development, but the logical layout and manifest semantics must remain stable.

## Required `manifest.json` fields

Field names use the serialized JSON spelling from [`Manifest`](../internal/reviewpkg/package.go).

- `schemaVersion`
- `packageId`
- `createdAt`
- `createdBy`
- `researchForgeVersion`
- `projectTitle`
- `question`
- `metaAnalysisSpineVersion`
- `packageRole`
- `sourcePlanRefs`
- `lockfileRef`
- `lockfileRefs`
- `provenanceRef`
- `screeningAuditRef`
- `extractionSchemaRef`
- `acceptedEvidenceRef`
- `analysisArtifactRefs`
- `reportRefs`
- `redactionReportRef`
- `checksumManifestRef`
- `replayCommand`
- `auditCommand`
- `warnings`

Current package creation writes `packageRole: meta-analysis-spine-first-done-artifact`, `replay.sh`, a placeholder `audit-report.json`, `redaction-report.json`, and `checksums.sha256` covering every included file. `rforge package fixture --out <dir>` creates an offline artificial-photosynthesis fixture package that exercises source plans, fake source payload refs, import receipts, source records, Zotero/JabRef-style reference-manager fidelity reports and approved privacy review, legal acquisition approval, export-safe Document asset metadata, harmless open-access fixture text, parser manifests, screening audit, accepted evidence with source support, analysis artifacts, report output, package audit, and package replay without live network calls or copyrighted full text.

## Required contents

| Content | Required evidence |
| --- | --- |
| Project config | `rforge.project.toml`, workflow lockfile, package manifest |
| Source plans | query text, filters, connector capability snapshot, cursor/resume state, API/privacy warnings |
| Source records | normalized records plus raw source refs and import receipts, not necessarily raw restricted payloads; when source plans are packaged, audit expects imported source records and import receipts |
| Reference-manager context | citation keys, collections/groups, tags, notes, annotations, cleanup diffs, redacted attachment basenames, privacy-review approval, and fidelity/interchange reports when Zotero/JabRef-style records are included |
| Identity/dedupe | duplicate reports, reversible merge/split decisions, conflict status |
| Legal acquisition | OA/license metadata, source URLs, approval decisions, Document asset metadata, excluded/restricted asset list, and package audit checks that included assets are export-safe |
| Parser outputs | parser manifests, versions, command/config, input/output checksums, selected parsed documents |
| Parser arbitration | field/passages/reference conflict decisions and reviewer corrections |
| Screening | decisions by stage, reviewer attribution, conflict/adjudication log, uncertain queue status, PRISMA counts |
| Evidence | extraction schema, accepted evidence, correction history, exact source support links |
| Analysis | input snapshot, effect-size settings, scripts, engine versions, warnings, outputs, forest/funnel artifacts, checksums |
| Report | Markdown/HTML/LaTeX or scaffold outputs, claim traceability matrix, report audit |
| Redaction | local path, credentials, reviewer notes, restricted assets, embedding/cache redactions |
| Replay/audit | replay script/command, audit report, validation receipts |

## Checksum requirements

- `checksums.sha256` covers every regular file except itself, including `manifest.json`.
- The checksum list is not signed. Verification cannot detect a coordinated rewrite of both files and their checksums.

## Redaction requirements

The package must exclude or redact:

- secrets and credentials;
- private local absolute paths;
- copyrighted/restricted PDFs not approved for sharing;
- private reviewer notes not marked shareable;
- cache files and temporary local clones;
- remote embedding payload caches unless explicitly approved and shareable.

The redaction report must list what was removed or transformed and why.

## Audit failure modes

Package audit must fail with actionable error codes for:

- missing required manifest fields;
- missing referenced files;
- checksum mismatch;
- unsupported package schema version;
- unresolved screening conflicts;
- accepted evidence without source support;
- analysis input/evidence mismatch;
- unsupported report claims;
- missing redaction report;
- detected secrets/private local paths;
- restricted document assets included without approval;
- missing parser manifests for included parsed documents.

## Done criteria

The Reproducible review package format is complete when ResearchForge has:

- package create/verify/audit/replay commands;
- deterministic fixture package tests;
- archive/restore/move tests on a temp directory;
- redaction tests for paths, credentials, reviewer notes, restricted documents, and cache files;
- separate analysis execution checks against known-result fixtures;
- report claim-trace checks;
- documentation for what is and is not included in a shareable package;
- HTMX package preview that shows manifest, redaction, checksums, warnings, and replay status before export.
