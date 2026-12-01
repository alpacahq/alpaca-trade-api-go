//nolint:cyclop,funlen,gocognit,goconst,gocyclo // Canonical metadata checks preserve explicit diagnostic errors.
package wire

import (
	"errors"
	"fmt"
)

// ArtifactsComplete reports whether the generated Wire result claims closure.
func ArtifactsComplete(artifacts []Artifact) bool {
	return ValidateArtifactsComplete(artifacts) == nil
}

// ValidateArtifactsComplete verifies structural and cross-artifact completeness for Wire outputs.
func ValidateArtifactsComplete(artifacts []Artifact) error {
	var (
		result        resultDocument
		manifest      caseManifestDocument
		mutations     mutationDocument
		decoderReport decoderQualificationReport
		publisherRep  publisherQualificationReport
		hasResult     bool
		hasManifest   bool
		hasMutations  bool
		hasDecoder    bool
		hasPublisher  bool
		decoderData   []byte
		publisherData []byte
		manifestData  []byte
	)
	seen := make(map[string]bool, len(artifacts))
	required := map[string]bool{
		"tools/generated-sdk/evidence/wire/registry.json":           true,
		"tools/generated-sdk/evidence/wire/case-manifest.json":      true,
		"tools/generated-sdk/evidence/wire/results.json":            true,
		"tools/generated-sdk/evidence/wire/delta-observations.json": true,
		"tools/generated-sdk/evidence/checks/wire-mutations.json":   true,
		decoderReportPath:   true,
		publisherReportPath: true,
	}
	for _, artifact := range artifacts {
		if seen[artifact.Path] {
			return fmt.Errorf("duplicate wire artifact %s", artifact.Path)
		}
		if !required[artifact.Path] {
			return fmt.Errorf("unexpected wire artifact %s", artifact.Path)
		}
		if err := validateArtifactContract(artifact.Path, artifact.Data); err != nil {
			return fmt.Errorf("wire artifact contract failed for %s: %w", artifact.Path, err)
		}
		seen[artifact.Path] = true
		switch artifact.Path {
		case "tools/generated-sdk/evidence/wire/results.json":
			if err := strictDecodeBytes("wire-results", artifact.Data, &result); err != nil {
				return err
			}
			hasResult = true
		case "tools/generated-sdk/evidence/wire/case-manifest.json":
			if err := strictDecodeBytes("wire-case-manifest", artifact.Data, &manifest); err != nil {
				return err
			}
			manifestData = artifact.Data
			hasManifest = true
		case "tools/generated-sdk/evidence/checks/wire-mutations.json":
			if err := strictDecodeBytes("wire-mutations", artifact.Data, &mutations); err != nil {
				return err
			}
			hasMutations = true
		case decoderReportPath:
			if err := strictDecodeBytes("wire-decoder-qualification", artifact.Data, &decoderReport); err != nil {
				return err
			}
			decoderData = artifact.Data
			hasDecoder = true
		case publisherReportPath:
			if err := strictDecodeBytes("wire-publisher-qualification", artifact.Data, &publisherRep); err != nil {
				return err
			}
			publisherData = artifact.Data
			hasPublisher = true
		}
	}
	if len(artifacts) != len(required) || len(seen) != len(required) {
		return fmt.Errorf("wire artifact count is %d (unique=%d), want %d", len(artifacts), len(seen), len(required))
	}
	if !hasResult || !hasManifest || !hasMutations || !hasDecoder || !hasPublisher {
		return errors.New("required wire artifacts are missing")
	}
	if result.Status != "pass" || manifest.Status != "pass" || mutations.Status != "pass" {
		return fmt.Errorf(
			"wire status not pass: results=%q manifest=%q mutations=%q",
			result.Status, manifest.Status, mutations.Status,
		)
	}
	if result.Mandatory.Executed <= 0 ||
		result.Mandatory.Executed != manifest.MandatoryCaseCount ||
		result.Mandatory.Passed != result.Mandatory.Executed ||
		result.Mandatory.Failed != 0 {
		return fmt.Errorf(
			"wire mandatory counts inconsistent: executed=%d passed=%d failed=%d manifest=%d",
			result.Mandatory.Executed, result.Mandatory.Passed, result.Mandatory.Failed, manifest.MandatoryCaseCount,
		)
	}
	integrations := result.OperationIntegrations
	if integrations.Required <= 0 ||
		integrations.Missing != 0 ||
		integrations.Accepted != integrations.Required ||
		integrations.Executed != manifest.DeltaOperationIntegrations ||
		integrations.ADR6NotApplicable != manifest.ADR6DeltaNotApplicable ||
		integrations.Executed+integrations.ADR6NotApplicable != integrations.Required {
		return fmt.Errorf(
			"wire integration counts inconsistent: required=%d executed=%d adr6=%d accepted=%d missing=%d manifest=(%d,%d)",
			integrations.Required, integrations.Executed,
			integrations.ADR6NotApplicable, integrations.Accepted,
			integrations.Missing, manifest.DeltaOperationIntegrations, manifest.ADR6DeltaNotApplicable,
		)
	}
	if result.ADR6Reachability.DeltaCount <= 0 ||
		result.ADR6Reachability.DeltaCount != manifest.ADR6DeltaNotApplicable ||
		result.ADR6Reachability.EqualChannelSets != result.ADR6Reachability.DeltaCount {
		return fmt.Errorf(
			"wire ADR6 reachability inconsistent: delta_count=%d equal=%d manifest_adr6=%d",
			result.ADR6Reachability.DeltaCount, result.ADR6Reachability.EqualChannelSets, manifest.ADR6DeltaNotApplicable,
		)
	}
	expectedProducers := len(sourceMutations())
	expectedKilled := mutations.ProducerMutants + mutations.OracleMutants + mutations.ADR6Mutants
	if mutations.ProducerMutants != expectedProducers ||
		mutations.OracleMutants <= 0 ||
		mutations.ADR6Mutants <= 0 ||
		mutations.Survived != 0 ||
		mutations.Invalid != 0 ||
		mutations.Killed != expectedKilled {
		return fmt.Errorf(
			"wire mutation counts inconsistent: producer=%d (want %d) oracle=%d adr6=%d killed=%d survived=%d invalid=%d",
			mutations.ProducerMutants, expectedProducers, mutations.OracleMutants,
			mutations.ADR6Mutants, mutations.Killed, mutations.Survived, mutations.Invalid,
		)
	}
	if decoderReport.Status != "pass" ||
		decoderReport.StrictObjectCount <= 0 ||
		decoderReport.UnknownMutations != decoderReport.StrictObjectCount ||
		decoderReport.Unqualified != 0 {
		return fmt.Errorf("wire decoder qualification incomplete: %+v", decoderReport)
	}
	if !publisherQualificationValid(publisherRep) {
		return fmt.Errorf(
			"wire publisher qualification invalid: status=%q transitions=%d",
			publisherRep.Status, publisherRep.TransitionCount,
		)
	}
	if result.CaseManifestSHA256 != digest(manifestData) {
		return fmt.Errorf(
			"wire results case_manifest_sha256 mismatch: got %s, want %s",
			result.CaseManifestSHA256, digest(manifestData),
		)
	}
	if result.DecoderReportSHA256 != digest(decoderData) {
		return fmt.Errorf(
			"wire results decoder_qualification_sha256 mismatch: got %s, want %s",
			result.DecoderReportSHA256, digest(decoderData),
		)
	}
	if result.PublisherReportSHA256 != digest(publisherData) {
		return fmt.Errorf(
			"wire results publisher_qualification_sha256 mismatch: got %s, want %s",
			result.PublisherReportSHA256, digest(publisherData),
		)
	}
	return nil
}
