# Generated SDK release qualification

This repository owns generated SDK implementation and reproducibility. Cross-version and release qualification belong to an external qualification project supplied explicitly by the release operator.

## SDK-local checks

Run these offline checks when changing generated implementation, registries, wire validation, or generator inputs:

```bash
make generated-sdk-tooling-check
make generated-sdk-generator-trust-check
make generated-sdk-template-check
make generated-sdk-spec-check
make generated-sdk-generation-check
make generated-sdk-registry-check
make generated-sdk-command-check
make generated-sdk-wire-check
make generated-sdk-source-manifest-check
```

These checks validate the SDK-owned generated artifacts offline without running cross-version, paper, or release gates.

## External release checks

The SDK capability contract is [`qualification-contract.json`](qualification-contract.json). Release-gate definitions, required counts, source identities, evidence schemas, and acceptance policy belong exclusively to the external qualification project.

The external project consumes SDK-owned inputs including the generated conformance command, source manifest, pinned specifications, and canonical and embedded generated-operation registries at `inventory/spec-to-generated.json` and `cmd/alpaca-generated-client-conformance/internal/registry/spec-to-generated.json`. It must receive checkout paths explicitly, preserve immutable run identities, use the process boundary for SDK `internal` packages, and avoid writing into this repository.

## Qualification boundary

The SDK publishes only its capability contract and durable process inputs. The external qualification project owns source identities, gate policy, evidence acceptance, and beta or release decisions. Qualification checkouts and output locations are caller-supplied, and passing SDK-local checks does not by itself constitute beta or release approval.
