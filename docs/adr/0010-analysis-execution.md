# Require statistical execution for analysis runs

status: accepted (2026-12-17)

At `bb6f595`, the [CLI](../../internal/cli/cli.go) uses `FakeRunner` for both the main run and its sensitivity analysis.
Changing one effect from 1 to 100 left I², τ² and Q at zero in an offline check.
The output records the fake engine versions, but the command reports success.

**Decision.** A successful `rforge analysis run` requires R/metafor to calculate results from the supplied inputs.
This also applies to the sensitivity analysis required by [ADR 0007](0007-variance-floor-for-scientific-benchmarking-meta-analysis.md).
Reserve simulated results for tests and explicit demonstrations.

## Considered options

- Require execution through the existing [Rscript runner](../../internal/analysis/core/runner.go). This makes command success meaningful to researchers and automation.
- Allow a labeled simulation as a fallback. A caller that checks only the exit status could accept fixed values as calculated results.

## Consequences

WHEN R/metafor is unavailable, THEN the command must exit with an error that explains how to enable the engine.
Normal tests can still use deterministic fixtures offline.
Successful execution alone says nothing about whether the model is appropriate for the evidence.
