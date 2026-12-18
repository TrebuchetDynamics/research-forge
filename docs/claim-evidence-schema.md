# Claim-evidence schema v0

## Purpose and boundary

`internal/claims` defines the storage-independent claim record for the
Research-quality benchmark and, later, the claim store. Start with
[`claims.Claim`](../internal/claims/claims.go). The governing decisions are
[ADR 0009](adr/0009-verification-facets-and-provenance-levels.md) and the
[verifiable research engine plan](verifiable-engine-plan.md).

V0 supplies Go types, JSON encoding and guarded assessment construction. The
append-only claim ledger and CLI live in `internal/claims` and
`internal/cli/claim_command.go`. V-D1 supplies stable passage hashes; V-D3 adds
[offline mechanical checks](../internal/claims/check.go), quoted-text results in
citation trace views, and [citation scoring](../internal/benchmarks/citation_correctness.go).
The opt-in [strict export guard](#strict-report-export) lives in `internal/report` and makes no LLM calls.

## Record and evidence

| JSON field | Go type | Meaning |
| --- | --- | --- |
| `schemaVersion` | `string` | `"0"` (`claims.SchemaVersion`); distinct from legacy schema `"1"`. |
| `id` | `string` | Stable assertion ID within the originating research project or benchmark artifact. |
| `text` | `string` | Assertion, not a truth label. |
| `workflowStatus` | `string`, optional | Legacy suggested/accepted/rejected/corrected workflow state; never a facet outcome. |
| `evidence` | `[]EvidenceReference` | Supporting, contradicting or contextual references; an empty array is valid for an unassessed draft. |
| `review` | `ReviewBinding`, optional | Claim and event binding for strict human approval. |
| `facets` | `VerificationFacets` | Five independent, nullable assessments. |

Each `EvidenceReference` contains:

- `identifier: {scheme, value}`: source identity, e.g. `doi`, `arxiv`, `pmid`,
  `openalex` or `local`. Preserve the source's normalized identifier. A local ID
  is project-scoped; do not infer its scheme from its spelling.
- `sourceMetadata` (optional): expected bibliographic `{title, year}`. Nonempty
  values are compared with the resolved library record; missing comparison data
  is inconclusive, not a match. Parsed-document titles also provide comparisons.
- `passageId` (optional): identity of the cited passage, not its ordinal position.
- `relation`: `supports`, `contradicts` or `context`. This is a supplied
  characterization of the citation, not an engine judgment.
- `exactText` (optional): the quoted support text, retained without rewriting.
- `contentHash` (optional): `sha256:<64 lowercase hexadecimal digits>` over the
  complete stored passage's UTF-8 text, not the quote, PDF bytes or identifier.
  No extra quote normalization is applied before hashing; parser normalization
  is part of the versioned stored text. `parsing.Passage.ContentHash` stores this
  digest. `EnrichParsedDocumentModel` recomputes it without changing parser-assigned
  passage IDs, so unchanged reparses retain their identity and hash. IDs alone do
  not detect edits or guarantee identity across paragraph insertions/reordering.
- `offsets` (optional): `{start, end, parserName, parserVersion}`. A half-open,
  zero-based UTF-8 byte range `[start, end)` in the parser's document text stream,
  locating the cited passage (not the quote). Require `0 <= start <= end`.
  The parser version identifies the offset convention; these are not PDF byte
  offsets or Unicode character indices. A passage hash accompanies reusable
  offsets. Do not transplant offsets between parser versions or changed content.

[`parsing.ParsedDocument.ContentHash`](../internal/parsing/model/parsing.go) uses the
same prefixed SHA-256 format over its normalized UTF-8 document text stream:
title, abstract, each section heading and its passages, then each reference's
display text (first nonblank title, raw text or DOI, trimmed). Fields, including
empty ones, are separated by one newline, with no trailing newline. This is the
text stream used by parser offsets; IDs, parser versions, warnings, confidence
and annotations are excluded. Legacy parsed JSON without hashes remains readable,
but missing hashes do not establish content integrity.

The identity tuple is source identifier + passage ID + passage content hash.
Offsets are versioned location hints, not passage identity. Re-parsing unchanged
content should preserve passage identity; changed text requires rechecking the
reference and its facets. Legacy references can lack hashes, offsets or even a
passage ID; absence is not success. Non-passage legacy supports remain source-only
references until a future extension can identify their table/figure/etc. explicitly.

These plain data types do not validate source schemes, reference completeness,
range bounds, hash syntax or schema versions on JSON decoding. Those checks belong
at the future ingestion/checking boundary. In particular, providing a hash is not
proof that it recomputes.

## Five independent verification facets

The five JSON keys are always emitted. A `null` facet means **not checked**:
there is no fabricated checker or timestamp. A recorded assessment has:

```json
{
  "state": "passed",
  "checker": {"kind": "engine", "id": "rforge", "version": "dev"},
  "timestamp": "2026-10-19T12:00:00Z"
}
```

`state` is `passed`, `failed` or `inconclusive` (attempted but unable to decide).
`timestamp` is the time the assessment was made, encoded by Go's `time.Time` as
RFC3339 with optional fractional seconds; callers supply it, not an implicit clock.
`checker` carries kind (`engine`, `agent`, `human`), a nonblank actor ID, optional
software/agent `version`, and optional `model` (include the model version in its
identity when available).

| Facet | Question answered | Attribution |
| --- | --- | --- |
| `sourceIdentity` | Does the identifier resolve to the intended source and matching metadata? | May be engine-checked. |
| `contentIntegrity` | Does stored passage content recompute to the expected hash? | May be engine-checked. |
| `passageMatch` | Does the quoted text occur in the referenced passage under the declared matching policy? | May be engine-checked. |
| `semanticSupport` | Does the agent judge that the evidence bears the stated relation to the assertion? | Always agent-reported; named agent **and model** required. |
| `humanApproval` | Did the named reviewer approve this assertion and evidence? | Named human only; `failed` means declined, not scientific falsification. |

Each assessment covers this exact claim text and **all** listed evidence
references. A mechanical facet may pass only when every reference meets that
facet's criterion; any failure means failed, and missing/uncheckable references
prevent a pass. Do not carry assessments across edits to the text or evidence.
Per-reference mixed results are not represented by v0; a later detailed-check
extension can add them without replacing the record or these five fields.

There is no overall verification state, combined success flag or truth label.
Source identity can pass while passage match fails. A passage match says nothing
about semantic support. Agent-reported semantic support or a human approval does
not establish the truth of a conclusion. Workflow acceptance also proves none of
these properties.

### Construction and trust

The first three fields use `*Assessment`: their data may come from legacy or
external artifacts. A declared `checker.kind: "engine"` is attribution only, not
proof of an engine run. Computed provenance levels and checksum/run-event
validation are separate under ADR 0009; no caller-supplied level exists here.

`NewSemanticSupport(Assessment)` requires kind `agent`, a nonblank agent ID and
model identity, a supported state and a nonzero timestamp. The resulting
`SemanticSupport` has private fields. Its `Assessment()` method returns a copy;
callers cannot mutate it into an engine assessment. Its JSON decoder applies the
same constructor, including when nested in a `Claim`. Its attribution is always
`agent_reported`; it cannot promote a run's provenance level.

`NewHumanApproval(Assessment)` similarly requires kind `human`, a named reviewer,
a supported state and nonzero timestamp. JSON decoding enforces the same rule.
The zero values of these two guarded types are uninitialized and cannot be JSON
encoded. Use a nil pointer for an unchecked facet. Marshal also validates the
guarded value. Neither wrapper authenticates a person or an agent: this protects
against accidental mislabeling, not forgery.

Example construction (the caller supplies `at` and the assessment's real origin):

```go
semantic, err := claims.NewSemanticSupport(claims.Assessment{
    State: claims.StatePassed,
    Checker: claims.Checker{Kind: claims.CheckerAgent, ID: "pi", Model: "model-1"},
    Timestamp: at,
})
if err != nil {
    return err
}
record := claims.Claim{
    SchemaVersion: claims.SchemaVersion,
    ID: "claim-1", Text: "Artificial photosynthesis efficiency increased.",
    Evidence: []claims.EvidenceReference{{
        Identifier: claims.Identifier{Scheme: "local", Value: "paper-1"},
        PassageID: "p1", Relation: claims.RelationSupports,
        ExactText: "Efficiency increased.",
    }},
    Facets: claims.VerificationFacets{SemanticSupport: &semantic},
}
```

This illustrates construction only; an agent must actually assess the supplied
evidence before recording an outcome. Mechanical checks are not inferred from it.

## Mapping existing models

These are projection rules, not newly wired adapters or automatic upgrades. Keep
legacy artifacts available for fields that are outside the v0 projection.

| Existing model | V0 projection | What must not be inferred |
| --- | --- | --- |
| [`evidence.CitationLockedSuggestion`](../internal/evidence/citation_locked_suggestions.go) | `ID` → `id`; `SuggestedText` → `text`; `Status` → `workflowStatus`. Each `CitationLocks` entry maps `PaperID` to the source identifier, `Ref` to `passageId` only if it is a passage reference, and `ExactText` to `exactText`; characterize as supplied `supports`. | Model name/version describes the generator, not a semantic assessment. `ReviewerDecision` has no timestamp, so it cannot alone construct a human facet. Nonempty locks do not prove passage match. Preserve prompt/kind/reviewer note in the original artifact. |
| [`report.ClaimTraceView`](../internal/report/citation_trace.go) | `ClaimID`, `ClaimText`, `ClaimStatus` map to the same three fields above. `PaperID` identifies the source. Each `TracePassage.PassageID` identifies a candidate reference; parser name/version and `Offset.Start/End` map to `offsets` when complete. Join the original lock to recover the actual quote. | Trace passage text is the entire passage, not necessarily the quote. There is no content hash yet: leave it absent until recomputed. `AcceptedEvidence` is joined by paper ID, not proof of claim-specific support. Analysis rows, API records and PDF links remain trace-view details. All facets remain unchecked without separate check records. |
| Knowledge-graph [`report_claim` nodes](../internal/knowledge/graph.go) (`builder.addClaim`) | Node `claim:<ClaimID>` maps back to claim ID within its project; label maps to text, `status` property to workflow status. `claims_about` links identify papers; `supported_by` edges identify candidate evidence to resolve back to a passage. | Those edges currently select paper-wide accepted evidence. An edge is neither an exact quote match nor semantic support. Graph nodes carry no checker/time/hash; none can be manufactured from an edge. Preserve v0 claim IDs when projecting back into the graph. |

For legacy opaque `PaperID`, use `{scheme: "local", value: PaperID}` unless the
source library record establishes the identifier scheme. Preserve missing data as
missing; do not invent a check time from import time. An accepted legacy claim can
therefore legitimately have five unchecked facets.

## Deterministic checks

`rforge claim check --project <path> --id <id> [--json]` loads the latest claim,
`data/library.json` and `parsed/*.json` offline. It appends a new claim snapshot
and returns the five separate facets plus ordered per-reference check details.
A completed check exits successfully even when a facet fails; consumers must
inspect the facet states. Read/parse/write errors fail the command.

Source identifiers resolve only within the supplied library, including `local`
identifiers matching `PaperRecord.RecordID`. At least one comparable expected or
parsed title/year is required to pass identity; any disagreement fails it.
Content integrity recomputes SHA-256 from the complete stored passage bytes and
compares both the reference and stored passage hashes. Missing hashes or
ambiguous/unavailable passages are inconclusive, not success.

[Passage matching](../internal/claims/passage_match.go) first selects the first
exact quote occurrence. Failing that, it uses Unicode 15.0 canonical NFD
normalization and collapsed/trimmed Unicode whitespace, without case folding,
compatibility folding or accent removal. Generated Unicode tables keep this
offline and dependency-free. A match cannot split an original character's
canonical decomposition. Results include half-open original passage UTF-8 byte
ranges and, when parser metadata/ranges are available, absolute document quote
`offsets`. These **returned quote offsets** differ from the reference's **input
passage offsets**. Supplied passage offsets must match the stored parser/range.

Each deterministic facet passes only if all references pass; failure dominates
inconclusive. Empty evidence is inconclusive. Semantic support and human approval
are preserved without inference. The Go check/scoring services require an explicit
check timestamp; the CLI supplies the current time.

`CitationLockedSuggestion.CheckCitationLocks` compares each `ExactText` to its
stored passage (plain passage ID or `paperId:passageId`), and
`BuildCitationEvidenceTraceView` exposes these ordered results as
`citationMatches`. Existing passage links and review status remain navigation and
workflow data, not proof of quote matching or semantic support.

## Ask a question of local papers

```bash
rforge --project ./study --json claim evidence --question 'Does shade reduce evaporation?' --id c1
```

Use `claim list` to find the current ID. Omit `--id` to match claims by
shared question words (case-insensitive, excluding common English function
words). The question also searches parsed passages with literal terms joined
by OR in an in-memory SQLite index. No network requests, persisted index,
ledger append, library migration or reviewer decisions are involved.

`data.supports`, `contradicts` and `context` contain only ledger-labelled
excerpts that passed all three mechanical checks and have verifiable document
hashes and offsets. Linked references need not rank in the search results.
Other hits are `unlabelled`; English negation cues such as “not”, “never”
and “without” put a hit in `possibleConflicts` with a `reason` for review,
not a semantic verdict. Each group shows up to four excerpts, preferring
one per paper before repeats. Search considers up to 20 hits per document.

Resolve `paperId` and `passageId` in `parsed/*.json`. `documentHash` is the
parser text stream's `ContentHash`, not a PDF checksum; `contentHash` hashes
the complete passage. Slice the stream at `offsets.start:offsets.end` in UTF-8
bytes to recover `exactText`, including original whitespace even for a
normalized match. These local excerpts do not grant permission to publish.

`coverage` lists all selected references, including gaps, in current ledger
and reference order. `claims.ProjectCoverage(project)` returns the same rows
for **all** current claims, without question or excerpt limits. `claimDigest`
is SHA-256 (`sha256:` plus lowercase hex) of Go's compact JSON encoding of
`{text, evidence}` in that order. `exactMatch` means a literal passage match;
inspect `sourceIdentity`, `contentIntegrity`, `passageMatch.state` and
`gapReason` separately. Optional `semanticSupport` and `humanApproval` are
stored claim-wide states only. An uncovered claim has `no_evidence`.
Resolve `ambiguous_identifier` in the library, restore the matching parsed
version for `missing_document` or `hash_mismatch`, and check the passage ID
and quote for `missing_passage` or `quote_not_found`. Rerun after repair.
A top-level `gapReason` of `no_passage` means no excerpt was available.

## Strict report export

Declare one span per claim. For a file containing `Ice melts.` followed by a
newline, a reviewer could supply this `spans.json`:

```json
[{"claimId":"ice","start":0,"end":10}]
```

`[start,end)` counts UTF-8 bytes from zero in the original Markdown, not the
parser stream. The selected bytes must equal the latest ledger text. The
manifest contains `reportDigest` (SHA-256 of **all** input bytes, including
line endings, in `sha256:<lowercase hex>` form) and a nonempty `claims` array
of those spans, each extended with the ledger `claimDigest` defined above.
It includes neither report text nor source passages. There is no assertion
about unmarked prose or unrelated ledger entries.

With a matching accepted queue, evidence and analysis in the local project:

```sh
rforge --project review report claim-manifest --in report.md --spans spans.json --out manifest.json
rforge --project review report trace --claims queue.json --analysis run.json --out trace.json
rforge --project review report claim-panel --trace trace.json --out panel.json
rforge --project review inbox
rforge --project review claim show --id ice
# Only after human reassessment of the evidence and current events:
rforge --project review claim approve --id ice --reviewer Lee
rforge --project review report final-export --strict --manifest manifest.json --in report.md --panel panel.json --out final.md
```

Approval appends a snapshot. `review` binds the human facet's `reviewer` and
`timestamp` to `claimId`, `claimDigest` and the sorted unique `events` pairs
(`eventId`, `evidenceDigest` from each current impact's `currentEvidenceDigest`).
A standalone approval or accepted workflow status does not suffice. Export
recomputes full-ledger coverage and local watch/notice impacts offline, without
an answer limit. A new relevant notice invalidates each affected binding;
inspect `inbox` and reassess each affected claim separately. Approval does not
change semantic support or excuse missing, failed or inconclusive evidence.

Strict export requires exactly one panel row per declared ID and no extras.
The panel’s accepted evidence must still match the project’s accepted items
for each cited paper. Regenerate traces lacking `claimDigest` and rebuild the panel. Each citation
must resolve against current library and parsed data, including hashes, quote
and offsets. The single-paper trace cannot represent mixed papers, context
or contradictions for one claim. Keep all references; such claims block
strict export. Keep trace and panel files private: they can contain passages.

Success reports ready/declared (for example `2/2`) and atomically copies the
input bytes. `report_final_export_blocked` leaves the old output in place.
For `hash_mismatch`, restore the cited version or revise the evidence and
reassess. Review spans again and regenerate the manifest after edits; rebuild
stale traces and panels. Without `--strict` the existing panel guard applies;
legacy reports and package checks require no migration.

## Research-quality benchmark contract

Citation artifacts use `[]claims.Claim` directly (including `EvidenceReference`,
`VerificationFacets`, `Assessment`, `SemanticSupport` and `HumanApproval`), not
benchmark-specific copies of their JSON shape. The benchmark envelope may add
question/set IDs, set checksum, engine version and metric counts. It must not
rename facets, inject fake engine assessments or replace missing assessments with
passing values.

[`benchmarks.ScoreCitations`](../internal/benchmarks/citation_correctness.go)
consumes these records and the caller's locked evidence corpus, recomputing the
three deterministic facets for **every citation occurrence**, including duplicate
citations and missing/uncheckable references. Supplied facet states are not trusted.
The numerator counts occurrences passing all three mechanical checks; the
explicit denominator includes every occurrence. Per-facet passed/failed/inconclusive
counts and the subset missing required reference fields are reported separately,
with each checked occurrence retained in a private audit. `citation_status` is
`measured` for nonempty citations, or `no_citations` with 0/0 and a null value.
Semantic support and human approval remain separate and are never inferred.
The old [`cross_tool.go`](../internal/benchmarks/cross_tool.go) demo is unchanged;
this service is the citation-scoring seam for the research-quality harness, not
synthetic evidence or a new improvement claim.

The claim store appends the same records at `data/claims.jsonl` without renaming
fields or migrating benchmark evidence. Store sequence/run linkage can be
additive; there is no automatic legacy conversion.

## Validation and update triggers

Run `go test ./internal/claims` for populated/unassessed JSON round trips and
constructor/JSON checker-policy tests. These tests are offline with fixed times.
Update this page when V-D1 fixes the parser/hash representation, V-D2 adds the
store, V-D3 adds real facet checks/scoring, or any legacy model mapping changes.

## Literature synthesis

```sh
rforge lit --research-dir research --project review --questions questions.json
```

Both additions are optional. Without a project or ledger claims, `LIT.md` marks
claim evidence unassessed. With a project, each claim ID and digest groups the
recorded `supports`, `contradicts` and `context` references. Counts are distinct
cited papers per relation, not votes or independent studies. Repeated topics
and passages do not add papers. Only unambiguous normalized DOI or versionless
arXiv matches in the corpus with no mechanical coverage gap count. Missing,
stale, ambiguous and out-of-corpus citations remain visible as gaps. The
`claim_coverage` receipt rows retain source, relation, document hash, passage,
match and gap information without copying quotations. A match does not establish
semantic support, approval or inclusion.

For each matched passage, exactly one accepted `data/evidence.items.json` item
must have the same `PaperID` and `Support` of kind `passage` with `Ref` equal to
the passage ID. Only explicit `Values` keys `population`, `method` and `outcome`
are compared. Missing or ambiguous data is unknown, not disagreement. Different
recorded values and opposing relations are unresolved; neither explains the other.

`--questions` takes a JSON array, for example:

```json
[{"claim_id":"shade","reviewer":"Ada","question":"Which seasons were sampled?"}]
```

Only attributed, nonblank questions for known claims appear. Missing abstracts,
failed searches and other **Coverage gaps** are not questions. **Recurring Terms**
uses only corpus titles and abstracts. If a selected results, screening or claim
ledger JSONL line is damaged, repair the reported line and rerun; the previous
report and receipt are not replaced.

## Explain a claim

```sh
rforge --project review claim explain --id shade
rforge --project review --json claim explain --id shade --research-dir research
```

The first command prints the same trail as the second command's `data` object,
but without searching for discovery records. Neither command fetches papers,
writes a snapshot or grants approval. Use `claim list` to find a missing ID.

- `references` follows the latest claim's evidence order, including conflicting
  and context references. It uses full ledger coverage, not a ranked answer.
  Compare `citedHash` with `actualHash` and check `gapReason` before relying on a
  location. `passageMatch.start` and `end` are half-open UTF-8 byte offsets in
  the passage; `passageMatch.offsets` locates the match in the parser stream.
  No passage text is reproduced. For a mismatch, check the parsed document
  against the cited version before revising the reference.
- `storedFacets` and `review` show recorded assessments and attribution, not a
  new judgment. `impacts` lists current inbox events for this claim digest,
  including notice reasons and evidence digests. `reviewCurrent` checks the
  reviewer's binding to this claim and event set, not whether every passage
  passes. A later correction can leave an old approval visible but not current.
- Only an explicit `--research-dir` selects a local batch directory or its
  immediate topic directories. Each `candidates` entry links a normalized ID
  to a completed source/query pair and the first matching one-based `result`
  in its committed `results.jsonl` range. Sensitive queries are redacted;
  raw filenames can contain query fragments, so the trail uses a checksum.
  Even one match is **not proof of original discovery or import**.
- `engine_verified` concerns the search artifacts only: the batch receipt,
  engine event, checkpoint, results and raw output must validate together.
  For `unverified`, restore the matching receipt and files before relying on
  that hop. `discoveryGap` marks a missing match; `discoveryGaps` reports
  unreadable or inconsistent batches. Uncommitted results are never matched.
