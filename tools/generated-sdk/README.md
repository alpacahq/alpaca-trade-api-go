# Generated SDK generator platform

This directory contains pinned inputs, canonical generation evidence, and standalone tooling for reproducible Trading and Market Data client generation. It maintains the generated internal packages under `internal/generated/trading` and `internal/generated/marketdata` for transitioning the internal Trading and Market Data REST implementations behind the existing v3 public facade.

These assets are SDK-owned because stock OpenAPI Generator output against raw public specs cannot be used directly in Go without breaking v3 behavior: stock Go templates reject unknown future enum values, misdecode Alpaca union payloads, lose float64 precision, and log authentication headers in debug mode, while published documentation specs evolve without Go-level semver guarantees. Keeping the templates, compatibility overlays, and verification tooling in this repository makes generator changes reviewable beside the public contract they preserve.

The public `alpaca` and `marketdata` packages are not yet routed through `internal/generated` and continue to use their hand-written implementations until follow-up facade cutover changes land.

## Contents

- `specs/`: canonical pinned OpenAPI documents, acquisition provenance, and the reviewed feature policy
- `generator/`: generator trust root, configurations, templates, overlays, template deltas, fixture locks, and the pinned wrapper script
- `inventory/`: canonical `spec-to-generated.json` operation registry plus derived `generated-semantic-deltas.json` and `wire-semantic-requirements.json` inventories
- `go.mod` and `wire/`: a local-only Go submodule (`replace => ../..`) that fences `wire/` and retained artifacts out of the published root Go module while running generated-client wire-fidelity, strict-decoder, publication, and mutation checks against `internal/generated/{trading,marketdata}`
- `evidence/`: canonical `generation.json` and `generated-source-manifest.json` attesting that `internal/generated` matches the pinned inputs, plus `evidence/wire/` and `evidence/checks/` wire and mutation verification artifacts
- `source-manifest.json`, `source_manifest.py`, and `registry_sync.py`: content-addressed manifest of `cmd/alpaca-generated-client-conformance` and `internal/generated/{trading,marketdata}` plus synchronization between the canonical and embedded operation registries
- `QUALIFICATION.md` and `qualification-contract.json`: SDK capability contract and process-boundary discovery for external qualification
- `tooling/go.mod` and `tooling/`: a separate zero-dependency Go module for trust, specification, template, deterministic generation, installation, operation-inventory, and reviewed specification-adoption checks

At the repository root, `cmd/alpaca-generated-client-conformance` provides a loopback-only process boundary over `internal/generated/trading` and `internal/generated/marketdata` with an embedded byte-identical copy of `inventory/spec-to-generated.json`. Server-sent event (SSE) streaming operations in the pinned OpenAPI specifications are recorded as not applicable to unary REST generated-client execution under decision identifier `ADR6`.

The trust root binds OpenAPI Generator 7.27.0, the generator JAR digest, digest-pinned Eclipse Temurin generator images and official Go behavior-test images for `linux/amd64` and `linux/arm64/v8`, Go toolchains, configurations, specifications, policy files, templates, fixture locks, overlays, and the pinned wrapper script. Unsupported host architectures and requested platforms fail closed.

## Prerequisites and support

This maintainer-only platform is available from a repository checkout and is intentionally excluded from the published root Go module. It is not a separately published module.

Maintenance commands support Linux and macOS hosts on amd64 or arm64. They require Bash, Make, Go with toolchain selection enabled, Python 3 (3.9+) for registry synchronization and source-manifest checks, Docker with a local Linux-container daemon, and sufficient cache space for both pinned Go toolchains, the generator JAR, and the selected generator and behavior-test images. Host Java is neither required nor executed.

Pinned OpenAPI inputs are canonical JSON. YAML specifications are intentionally unsupported.

Run `make generated-sdk-help` from the repository root to list the advanced specification proposal and adoption commands without adding them to the default Make help.

## Bootstrap

Bootstrap operations may access the network and populate local Go, JAR, and container caches:

```bash
make generated-sdk-dependency-bootstrap
make generated-sdk-generator-bootstrap
make generated-sdk-generator-image-bootstrap
```

Set `GENERATED_SDK_PLATFORM` explicitly when bootstrapping for a platform other than the supported native platform.

## Offline validation

For a quick check on any clean checkout without Docker or the downloaded generator JAR cache:

```bash
make generated-sdk-tooling-check
make generated-sdk-tooling-lint
```

`make generated-sdk-tooling-check` runs the standalone tooling tests, `go vet`, tracked trust-root and template-artifact verification (`generatortrust -mode check-tracked`), pinned specification verification, and tracked `internal/generated` and `tools/generated-sdk/evidence` consistency verification (`generate -mode check-tracked`) offline.

After bootstrap, these full checks run with module downloads disabled. Containerized generation also runs with networking disabled:

```bash
make generated-sdk-generator-trust-check
make generated-sdk-template-check
make generated-sdk-spec-check
make generated-sdk-generation-check
make generated-sdk-registry-check
make generated-sdk-command-check
make generated-sdk-wire-check
make generated-sdk-source-manifest-check
```

`make generated-sdk-generation-check` runs generator trust, pinned specification, and template policy preflights internally. It copies the verified generator inputs into an immutable temporary snapshot, mounts only that snapshot into the generator container, generates two complete temporary candidates, rejects symlinks and non-regular output entries, applies the reviewed post-processing and pinned Go 1.27.3 `gofmt` independently to both, and requires byte-identical raw and final trees. Host validation compiles (and never executes) both the candidate and the installed `./internal/generated/...` packages with both supported Go toolchains. Runtime policy tests execute only as an unprivileged user in the digest-pinned Go container with no network, a read-only filesystem, dropped capabilities, no-new-privileges, resource limits, a minimal environment, and only the temporary candidate mounted read-only. Finally, the check requires exact byte equality between the regenerated candidate and `internal/generated`, `tools/generated-sdk/evidence/generation.json`, and `tools/generated-sdk/evidence/generated-source-manifest.json`. Temporary workspaces are removed on success, failure, and graceful interruption.

To verify the installed packages across both pinned container platforms when local Docker supports both:

```bash
make generated-sdk-generation-check-all
```

To run the isolated candidate build without reading or modifying `internal/generated` or `tools/generated-sdk/evidence`:

```bash
make generated-sdk-generation-candidate-check
```

## Updating installed generated packages

Never edit files under `internal/generated` or `tools/generated-sdk/evidence` by hand. After reviewing changes to pinned inputs, templates, or post-processing, regenerate and install them locally:

```bash
make generated-sdk-generation-update
```

`make generated-sdk-generation-update` refuses to run when `CI` is set. It performs the full deterministic generation, host dual-toolchain candidate compilation, and containerized behavior tests first, then stages `internal/generated`, `tools/generated-sdk/evidence/generation.json`, and `tools/generated-sdk/evidence/generated-source-manifest.json` under a journaled transaction in `tools/generated-sdk/.transactions`, swaps them into place, and verifies `./internal/generated/...` builds under both pinned Go toolchains before committing. Any ordinary failure rolls back automatically and restores the previous files (or removes newly created parent directories on first install).

If an update process is interrupted before completing, subsequent generation commands refuse to run until recovery:

```bash
make generated-sdk-generation-rollback
```

After updating `internal/generated`, pinned specifications, `cmd/alpaca-generated-client-conformance`, or wire checks, refresh the derived registries, wire evidence, and source manifest in dependency order (all update targets refuse to run when `CI` is set):

```bash
make generated-sdk-registry-update
make generated-sdk-wire-update
make generated-sdk-source-manifest-update
```

`make generated-sdk-registry-check` regenerates `inventory/spec-to-generated.json`, `inventory/generated-semantic-deltas.json`, and `inventory/wire-semantic-requirements.json` in memory and verifies byte equality with `cmd/alpaca-generated-client-conformance/internal/registry/spec-to-generated.json` and its recorded digests. `make generated-sdk-command-check` builds and tests `cmd/alpaca-generated-client-conformance` offline, `make generated-sdk-wire-check` runs the wire-fidelity, strict-decoder, publication, and overlay-mutation checks against `evidence/wire/` and `evidence/checks/`, and `make generated-sdk-source-manifest-check` verifies `source-manifest.json` against `cmd/alpaca-generated-client-conformance` and `internal/generated/{trading,marketdata}`.

## Public specification review

Run the networked drift check separately:

```bash
make generated-sdk-spec-drift-check
```

The check fetches both approved public URL forms, verifies their current byte equivalence, and reports raw or semantic differences from the pinned inputs without modifying repository files. Recorded raw digests and redirect equality in `specs/provenance.json` are acquisition attestations; canonical pinned digests, structure, versions, counts, and feature policy are validated offline.

Specification drift is a review signal, not an automatic update. Review upstream changes before replacing a pinned document or refreshing its provenance and feature policy.

## Reviewing and adopting newer specifications

Specification adoption follows an acquire, review, finalize, and adopt lifecycle. It is modeled after the explicit additive and breaking adoption workflow used by Alpaca's Java SDK and the temporary deterministic generation used by Alpaca's Python SDK. Go retains digest-pinned generator artifacts, network-disabled generation, complete two-run determinism, and sandboxed generated-code behavior tests.

The specification adoption lifecycle itself updates only the pinned generator inputs and validates them via candidate generation. After adopting reviewed specification inputs, run `make generated-sdk-generation-update` to refresh `internal/generated` and `tools/generated-sdk/evidence`. Specification adoption does not stage or commit files, modify release policy, or approve a release.

### 1. Acquire and analyze

Choose an external directory and an explicit UTC retrieval date:

```bash
make generated-sdk-spec-update-dry-run \
  GENERATED_SDK_RETRIEVAL_DATE=2026-11-26 \
  GENERATED_SDK_SPEC_PROPOSAL_DIR=/tmp/alpaca-go-spec-proposal
```

The command fetches both approved URL forms for Trading and Market Data, requires byte equality, canonicalizes and validates both documents, classifies supported contract changes, and generates both the pinned and proposed candidates twice with identical trusted inputs. It compiles both candidates, runs sandboxed behavior tests, and writes a local generated-source comparison, canonical manifest, and public-neutral report to the external proposal directory.

Acquisition omits only pinned source-path and source-pattern compatibility assertions from the proposed review candidate so that an intentional contract removal can still produce a complete generated-source diff. Generator trust, input digests, overlay application, two-run determinism, compilation, and sandboxed behavior tests remain mandatory. Offline finalization restores every pinned compatibility assertion; a specification that requires generator-policy work cannot become adoptable until that work is reviewed separately.

If the existing overlays no longer apply, acquisition emits a non-adoptable review-required bundle before generation instead of discarding the fetched specifications or weakening overlay checks. Supply an explicitly reviewed overlay during finalization; full candidate generation and validation must then pass before the bundle can become adoptable.

Classification is deliberately bounded by the reviewed feature policy. Results are `no-change`, `provenance-only`, `documentation-only`, `additive`, `breaking`, or `manual-review`. Unknown OpenAPI shapes and generator-sensitive changes fail closed as `manual-review`; an `additive` result describes specification shape only and is not a claim of Go source compatibility or release approval. Review the generated declaration summary and `generated-source.diff` in addition to the OpenAPI classification.

Additive adoption also refuses removed generated files and changed or removed public Go declarations. Those outcomes require the breaking target even when the specification-shape classifier is additive.

The acquired bundle is never directly adoptable. Copy its proposed `feature-allowlist.json` into a separate review directory only after reviewing the complete policy. If the existing overlay is stale, place an explicitly reviewed `overlays.json` in the same directory. The tooling never synthesizes or silently approves policy or overlay changes.

### 2. Finalize reviewed inputs

Use the acquisition plan digest printed by the dry run:

```bash
make generated-sdk-spec-update-finalize \
  GENERATED_SDK_SPEC_PROPOSAL_DIR=/tmp/alpaca-go-spec-proposal \
  GENERATED_SDK_SPEC_REVIEWED_DIR=/tmp/alpaca-go-spec-reviewed \
  GENERATED_SDK_SPEC_FINAL_DIR=/tmp/alpaca-go-spec-final \
  GENERATED_SDK_SPEC_PLAN_DIGEST=<acquisition-plan-digest>
```

Finalization is offline. It binds the reviewed feature policy and optional overlay to the exact fetched bytes, reruns pinned-versus-proposed deterministic generation, compilation, and behavior tests, and emits a new immutable adoptable bundle and digest. Proposal manifests and reports contain repository-relative public paths only. Generated trees and diffs remain local external review material and must not be copied into the repository.

### 3. Adopt explicitly

For a proposal containing only `no-change`, `provenance-only`, `documentation-only`, or `additive` classifications:

```bash
make generated-sdk-spec-update-adopt-additive \
  GENERATED_SDK_SPEC_FINAL_DIR=/tmp/alpaca-go-spec-final \
  GENERATED_SDK_SPEC_PLAN_DIGEST=<final-plan-digest>
```

Breaking or manually reviewed changes require the distinct target and the exact finalized digest:

```bash
make generated-sdk-spec-update-adopt-breaking \
  GENERATED_SDK_SPEC_FINAL_DIR=/tmp/alpaca-go-spec-final \
  GENERATED_SDK_SPEC_PLAN_DIGEST=<final-plan-digest>
```

Adoption never refetches upstream content. It may replace only the two pinned specifications, provenance, feature policy, trust root, and explicitly reviewed overlay. Baseline and bundle digests must match exactly. A versioned journal, same-filesystem staged files, synchronized backups, and recorded rename phases make the update recoverable rather than claiming unsupported cross-file atomicity. Post-write trust, specification, template, and candidate checks run offline, and the resulting candidate attestation must match the finalized proposal exactly. Any ordinary failure restores the original bytes.

If a process is interrupted, new adoption attempts refuse to proceed until recovery:

```bash
make generated-sdk-spec-update-rollback
```

The adoption command updates only the pinned generator inputs and does not run Git commands. Run `make generated-sdk-generation-update` and `make generated-sdk-generation-check` next to refresh and verify `internal/generated` and `tools/generated-sdk/evidence`, then inspect and stage the resulting changes separately.

## Other reviewed input updates

Two read-only proposal commands print canonical review inputs to standard output:

```bash
make generated-sdk-spec-allowlist-proposal > /tmp/generated-sdk-feature-allowlist.json
make generated-sdk-generator-digest-proposal > /tmp/generated-sdk-digests.json
```

Review these proposals before copying any value into a tracked file. For template changes, extract each pinned stock template to a temporary location and inspect its complete diff against the custom template:

```bash
unzip -p tools/generated-sdk/.cache/openapi-generator-cli-7.27.0.jar \
  go/model_oneof.mustache > /tmp/model_oneof.stock.mustache
git diff --no-index -- /tmp/model_oneof.stock.mustache \
  tools/generated-sdk/generator/templates/go/model_oneof.mustache
```

Updates must be separate reviewed changes:

1. Use the specification adoption workflow above for public specification changes.
2. For generator upgrades, review the JAR and container identities, stock templates, custom template deltas, fixture dependency graph, configurations, and post-processing matches together.
3. Keep generator, container, toolchain, configuration, template, fixture, wrapper, path, and schema policy anchored in code. Only specification, provenance, feature-policy, and explicitly reviewed overlay digests rotate through the adoption workflow.
4. Bootstrap the reviewed dependencies, run `make generated-sdk-generation-update` when generated output changes, and verify every offline check including `make generated-sdk-generation-check` leaves the repository worktree clean.

The custom templates deliberately preserve unknown enum values and exact union JSON while applying required-field and discriminator policies. `generator/template-deltas.json` records each reviewed deviation from the pinned stock templates. Exact source post-processing fails closed when an upstream generator change no longer matches. Containerized generated-code tests exercise credential and body redaction, float64 formatting, unknown non-FILL activity fallback, and the template response-decoding policies.

`generator/fixtures/template-fixture.mod` and `.sum` are inactive locks for the exact module files emitted by the pinned generator during focused template tests. They are not SDK runtime dependencies, are not discovered by root-module dependency automation, and must be reviewed manually with generator upgrades. Their nonstandard filenames prevent the fixture from becoming an active nested module in the checkout.

Repository CI lints the root module, `tools/generated-sdk/tooling`, and `tools/generated-sdk` (`./wire/...`) in the lint job, tests the root module and `./wire/...` under both Go `1.26.10` and `1.27.3` in the test job, and runs the native `linux/amd64` and `linux/arm64/v8` `generated-sdk` verification matrix (`make generated-sdk-tooling-check`, `make generated-sdk-generator-trust-check`, `make generated-sdk-template-check`, `make generated-sdk-spec-check`, `make generated-sdk-generation-check`, `make generated-sdk-registry-check`, `make generated-sdk-command-check`, `make generated-sdk-wire-check`, and `make generated-sdk-source-manifest-check`) with zero dirty worktree changes permitted. Ordinary `make lint`, root tests, and root builds validate the root Go module (including `cmd/alpaca-generated-client-conformance`) independently of `tools/generated-sdk/go.mod` (`wire/`) and `tools/generated-sdk/tooling/go.mod` (`tooling/`). Root `go.mod` and `go.sum` updates (including Dependabot updates) do not invalidate `tools/generated-sdk/source-manifest.json` because `internal/generated` and `cmd/alpaca-generated-client-conformance` use only the Go standard library; when changing `cmd/alpaca-generated-client-conformance`, `internal/generated`, or pinned specification and inventory inputs, refresh `tools/generated-sdk/source-manifest.json` with `make generated-sdk-source-manifest-update`. Cross-version compatibility, raw generated-client qualification, paper A/B probes, and release-gate policy belong to an external qualification project documented in [`QUALIFICATION.md`](QUALIFICATION.md) and [`qualification-contract.json`](qualification-contract.json).
