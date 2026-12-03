//nolint:goconst,lll // Qualification fixtures intentionally keep complete JSON objects inline.
package wire

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/wire/publication"
)

const (
	decoderReportPath         = "tools/generated-sdk/evidence/checks/decoder-qualification.json"
	publisherReportPath       = "tools/generated-sdk/evidence/checks/publisher-qualification.json"
	publisherProofPlaceholder = "publisher-report-fixed-point-placeholder"
)

type registryDocument struct {
	SchemaVersion        int             `json:"schema_version"`
	EntryCount           int             `json:"entry_count"`
	RegistrySourceSHA256 string          `json:"registry_source_sha256"`
	Entries              []registryEntry `json:"entries"`
}

type registryEntry struct {
	DeltaID            string `json:"delta_id"`
	API                string `json:"api"`
	SchemaIdentity     string `json:"schema_identity"`
	GeneratedType      string `json:"generated_type"`
	GeneratedField     string `json:"generated_field"`
	RegistryType       string `json:"registry_type,omitempty"`
	ReflectPackage     string `json:"reflect_package_path,omitempty"`
	ReflectType        string `json:"reflect_type_name,omitempty"`
	ReflectFieldPath   string `json:"reflect_field_path,omitempty"`
	ReflectJSONPath    string `json:"reflect_json_path,omitempty"`
	GeneratedOperation string `json:"generated_operation,omitempty"`
}

type caseManifestDocument struct {
	SchemaVersion              int                  `json:"schema_version"`
	Status                     string               `json:"status"`
	MandatoryCaseCount         int                  `json:"mandatory_case_count"`
	DeltaOperationIntegrations int                  `json:"delta_operation_integrations"`
	ADR6DeltaNotApplicable     int                  `json:"adr6_delta_not_applicable"`
	ADR6TotalNotApplicable     int                  `json:"adr6_total_not_applicable"`
	TotalCaseCount             int                  `json:"total_case_count"`
	RegistrySHA256             string               `json:"registry_sha256"`
	Cases                      []caseRecordDocument `json:"cases"`
}

type caseRecordDocument struct {
	ID              string          `json:"id"`
	Kind            string          `json:"kind"`
	Family          string          `json:"family,omitempty"`
	Behavior        string          `json:"behavior,omitempty"`
	RequirementID   string          `json:"requirement_id,omitempty"`
	DeltaID         string          `json:"delta_id,omitempty"`
	API             string          `json:"api,omitempty"`
	OperationID     string          `json:"operation_id,omitempty"`
	SchemaIdentity  string          `json:"schema_identity,omitempty"`
	GeneratedMethod string          `json:"generated_method,omitempty"`
	GeneratedType   string          `json:"generated_type,omitempty"`
	GeneratedField  string          `json:"generated_field,omitempty"`
	Fixture         json.RawMessage `json:"fixture"`
	Assertions      []string        `json:"assertions"`
	Status          string          `json:"status"`
	Observation     json.RawMessage `json:"observation,omitempty"`
}

type resultDocument struct {
	SchemaVersion         int                    `json:"schema_version"`
	Status                string                 `json:"status"`
	BlockingReasons       []string               `json:"blocking_reasons"`
	Mandatory             resultCounts           `json:"mandatory"`
	OperationIntegrations integrationCounts      `json:"operation_integrations"`
	ADR6Reachability      adr6ReachabilityCounts `json:"adr6_reachability"`
	Total                 totalCounts            `json:"total"`
	ByKind                map[string]int         `json:"by_kind"`
	ByFamily              map[string]int         `json:"by_family"`
	ByBehavior            map[string]int         `json:"by_behavior"`
	ByService             map[string]int         `json:"by_service"`
	ByAPI                 map[string]int         `json:"by_api"`
	CaseManifestSHA256    string                 `json:"case_manifest_sha256"`
	DecoderReportSHA256   string                 `json:"decoder_qualification_sha256"`
	PublisherReportSHA256 string                 `json:"publisher_qualification_sha256"`
}

type resultCounts struct {
	Executed int `json:"executed"`
	Passed   int `json:"passed"`
	Failed   int `json:"failed"`
}

type integrationCounts struct {
	Required          int `json:"required"`
	Executed          int `json:"executed"`
	ADR6NotApplicable int `json:"adr6_not_applicable"`
	Accepted          int `json:"accepted"`
	Missing           int `json:"missing"`
}

type totalCounts struct {
	Executed      int `json:"executed"`
	Passed        int `json:"passed"`
	NotApplicable int `json:"not_applicable"`
}

type adr6ReachabilityCounts struct {
	DeltaCount                  int            `json:"delta_count"`
	SpecOperationsConsidered    int            `json:"spec_operations_considered"`
	MappingOperationsConsidered int            `json:"mapping_operations_considered"`
	SpecChannelsConsidered      int            `json:"spec_channels_considered"`
	MappingChannelsConsidered   int            `json:"mapping_channels_considered"`
	SpecMatchingChannels        int            `json:"spec_matching_channels"`
	MappingMatchingChannels     int            `json:"mapping_matching_channels"`
	EqualChannelSets            int            `json:"equal_channel_sets"`
	ReachableByOperation        map[string]int `json:"reachable_by_operation"`
}

type deltaObservationDocument struct {
	SchemaVersion int                     `json:"schema_version"`
	Status        string                  `json:"status"`
	EntryCount    int                     `json:"entry_count"`
	Entries       []deltaObservationEntry `json:"entries"`
}

type deltaObservationEntry struct {
	DeltaID                    string            `json:"delta_id"`
	Family                     string            `json:"family"`
	RuntimeStatus              string            `json:"runtime_status"`
	RequirementIDs             []string          `json:"requirement_ids"`
	OperationIntegrationCaseID string            `json:"operation_integration_case_id"`
	OperationIntegrationStatus string            `json:"operation_integration_status"`
	OperationIntegrationProof  json.RawMessage   `json:"operation_integration_proof"`
	ObservedBehavior           []json.RawMessage `json:"observed_behavior"`
}

type mutationDocument struct {
	SchemaVersion   int              `json:"schema_version"`
	Status          string           `json:"status"`
	MutantCount     int              `json:"mutant_count"`
	ProducerMutants int              `json:"producer_mutants"`
	OracleMutants   int              `json:"oracle_mutants"`
	ADR6Mutants     int              `json:"adr6_oracle_mutants"`
	Killed          int              `json:"killed"`
	Survived        int              `json:"survived"`
	Invalid         int              `json:"invalid"`
	Mutants         []mutationResult `json:"mutants"`
}

type decoderQualificationReport struct {
	SchemaVersion     int                          `json:"schema_version"`
	Status            string                       `json:"status"`
	StrictObjectCount int                          `json:"strict_object_count"`
	UnknownMutations  int                          `json:"unknown_field_mutations"`
	TrailingMutations int                          `json:"trailing_json_mutations"`
	Unqualified       int                          `json:"unqualified_mutations"`
	Qualifications    []decoderQualificationResult `json:"qualifications"`
}

type decoderQualificationResult struct {
	DocumentFamily string `json:"document_family"`
	ObjectFamily   string `json:"object_family"`
	Mutation       string `json:"mutation"`
	MutationSHA256 string `json:"mutation_sha256"`
	Detector       string `json:"detector"`
	Result         string `json:"result"`
}

type publisherQualificationReport struct {
	SchemaVersion          int                               `json:"schema_version"`
	Status                 string                            `json:"status"`
	CoreOutputCount        int                               `json:"core_output_count"`
	CoreTransitionCount    int                               `json:"core_transition_count"`
	CoreInjectedFailures   int                               `json:"core_injected_failures"`
	CoreRecoveryOutcomes   int                               `json:"core_recovery_outcomes"`
	CoreRecordsSHA256      string                            `json:"core_records_sha256"`
	OutputCount            int                               `json:"output_count"`
	TransitionCount        int                               `json:"transition_count"`
	InjectedFailures       int                               `json:"injected_failures"`
	RecoveryOutcomes       int                               `json:"recovery_outcomes"`
	UnqualifiedTransitions int                               `json:"unqualified_transitions"`
	RecordsSHA256          string                            `json:"records_sha256"`
	Records                []publication.QualificationRecord `json:"records"`
}

type PublicationJournal = publication.Journal

type requestFixtureDocument struct {
	Requests             []fixtureRequest `json:"requests"`
	ResponseBodiesClosed []bool           `json:"response_bodies_closed"`
	Result               json.RawMessage  `json:"result"`
	Error                json.RawMessage  `json:"error"`
}

type fixtureRequest struct {
	Method string              `json:"method"`
	URL    string              `json:"url"`
	Host   string              `json:"host"`
	Header map[string][]string `json:"header"`
	Body   string              `json:"body"`
}

func strictDecodeBytes(family string, data []byte, dst interface{}) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("strict decode %s: %w", family, err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return fmt.Errorf("strict decode %s: trailing JSON content", family)
	}
	return nil
}

func validateArtifactContract(path string, data []byte) error {
	var target interface{}
	switch path {
	case "tools/generated-sdk/evidence/wire/registry.json":
		target = &registryDocument{}
	case "tools/generated-sdk/evidence/wire/case-manifest.json":
		target = &caseManifestDocument{}
	case "tools/generated-sdk/evidence/wire/results.json":
		target = &resultDocument{}
	case "tools/generated-sdk/evidence/wire/delta-observations.json":
		target = &deltaObservationDocument{}
	case "tools/generated-sdk/evidence/checks/wire-mutations.json":
		target = &mutationDocument{}
	case decoderReportPath:
		target = &decoderQualificationReport{}
	case publisherReportPath:
		target = &publisherQualificationReport{}
	default:
		return nil
	}
	return strictDecodeBytes(path, data, target)
}

type qualificationCase struct {
	document string
	object   string
	json     string
	target   func() interface{}
}

func buildDecoderQualification() ([]byte, error) {
	cases := []qualificationCase{
		{"requirements", "requirement-file", `{"schema_version":1,"source":"x","delta_count":0,"requirement_count":0,"requirements":[],"closure_policy":[]}`, func() interface{} { return &requirementFile{} }},
		{"requirements", "requirement", `{"id":"x","delta_id":"x","schema_identity":"x","family":"x","case_kind":"x","input":null,"expected":"x","failure_action":"x"}`, func() interface{} { return &requirement{} }},
		{"semantic-deltas", "delta-file", `{"schema_version":1,"entry_count":0,"family_counts":{},"entries":[]}`, func() interface{} { return &deltaFile{} }},
		{"semantic-deltas", "delta", `{"id":"x","api":"x","schema_identity":"x","schema_digest":"x","family":"x","generated_type":"x","spec_enum_wire_values":[],"generated_enum_constants":[],"unknown_sentinel":null,"evidence_paths":[],"spec_shape":{},"expected_static_behavior":"x","runtime_risk":"x","requirement_ids":[]}`, func() interface{} { return &delta{} }},
		{"semantic-deltas", "evidence", `{"kind":"x","go_type":"x","go_field":"x","json_name":"x","schema_path":"x","detail":"x","type_identity":"x","location":{"file":"x","line":1}}`, func() interface{} { return &evidence{} }},
		{"shared", "source-location", `{"file":"x","line":1}`, func() interface{} { return &sourceLocation{} }},
		{"spec-mapping", "mapping-file", `{"schema_version":1,"generation_manifest_sha256":"x","specification_sha256":{},"operations":[],"schemas":[],"counts":{}}`, func() interface{} { return &mappingFile{} }},
		{"spec-mapping", "operation", `{"api":"x","operation_id":"x","method":"GET","path":"/","service":"x","builder_method":"x","request_type":"x","execute_method":"x","method_evidence":{"file":"x","line":1},"path_evidence":{"file":"x","line":1},"parameters":[],"bodies":[],"result_type":"x","return_types":[],"error_type":"x","responses":[]}`, func() interface{} { return &operation{} }},
		{"spec-mapping", "parameter", `{"name":"x","in":"query","style":"form","explode":false,"required":false,"schema":"x","request_field":"x","go_type":"x","public_binding":"x","binding_type":"x","generated_style":"x","generated_collection_format":"x","serialization_evidence":{"file":"x","line":1}}`, func() interface{} { return &parameter{} }},
		{"spec-mapping", "body", `{"required":false,"media_type":"application/json","schema":"x","request_field":"x","go_type":"x","public_binding":"x","binding_evidence":{"file":"x","line":1}}`, func() interface{} { return &body{} }},
		{"spec-mapping", "media", `{"media_type":"application/json","schema":"x","handling":"x"}`, func() interface{} { return &mediaMapping{} }},
		{"spec-mapping", "header", `{"name":"x","required":false,"schema":"x","handling":"x","go_type":"x","source":"x","evidence":{"file":"x","line":1}}`, func() interface{} { return &headerMapping{} }},
		{"spec-mapping", "response", `{"status":"200","handling":"x","media":[],"headers":[],"evidence":{"file":"x","line":1}}`, func() interface{} { return &responseMapping{} }},
		{"spec-mapping", "schema", `{"api":"x","identity":"x","digest":"x","representation":"x","go_type":"x","evidence_paths":[],"complete":true,"semantic_status":"x"}`, func() interface{} { return &schemaMapping{} }},
		{"spec-mapping", "method-proof", `{"type":"x","method":"x","location":{"file":"x","line":1}}`, func() interface{} { return &methodProof{} }},
		{"spec-mapping", "mapping-counts", `{"operations":0,"parameters":0,"bodies":0,"body_media":0,"responses":0,"response_headers":0,"response_media":0,"reachable_schemas":0,"complete_schemas":0,"incomplete_schemas":0}`, func() interface{} { return &mappingCounts{} }},
		{"openapi", "spec-document", `{"openapi":"3.1.0","info":{},"security":[],"servers":[],"tags":[],"x-readme":{},"paths":{},"components":{"examples":{},"headers":{},"parameters":{},"responses":{},"schemas":{},"securitySchemes":{}}}`, func() interface{} { return &specDocument{} }},
		{"openapi", "spec-components", `{"examples":{},"headers":{},"parameters":{},"responses":{},"schemas":{},"securitySchemes":{}}`, func() interface{} { return &specComponents{} }},
		{"request-fixture", "fixture-document", `{"requests":[],"response_bodies_closed":[],"result":{},"error":null}`, func() interface{} { return &requestFixtureDocument{} }},
		{"request-fixture", "fixture-request", `{"method":"POST","url":"https://x","host":"x","header":{},"body":"{}"}`, func() interface{} { return &fixtureRequest{} }},
		{"wire-registry", "registry-document", `{"schema_version":1,"entry_count":0,"registry_source_sha256":"x","entries":[]}`, func() interface{} { return &registryDocument{} }},
		{"wire-registry", "registry-entry", `{"delta_id":"x","api":"x","schema_identity":"x","generated_type":"x","generated_field":"x"}`, func() interface{} { return &registryEntry{} }},
		{"wire-cases", "case-manifest", `{"schema_version":1,"status":"pass","mandatory_case_count":0,"delta_operation_integrations":0,"adr6_delta_not_applicable":0,"adr6_total_not_applicable":0,"total_case_count":0,"registry_sha256":"x","cases":[]}`, func() interface{} { return &caseManifestDocument{} }},
		{"wire-cases", "case-record", `{"id":"x","kind":"x","fixture":null,"assertions":[],"status":"pass"}`, func() interface{} { return &caseRecordDocument{} }},
		{"wire-results", "results-document", `{"schema_version":1,"status":"pass","blocking_reasons":[],"mandatory":{"executed":0,"passed":0,"failed":0},"operation_integrations":{"required":0,"executed":0,"adr6_not_applicable":0,"accepted":0,"missing":0},"adr6_reachability":{"delta_count":0,"spec_operations_considered":0,"mapping_operations_considered":0,"spec_channels_considered":0,"mapping_channels_considered":0,"spec_matching_channels":0,"mapping_matching_channels":0,"equal_channel_sets":0,"reachable_by_operation":{}},"total":{"executed":0,"passed":0,"not_applicable":0},"by_kind":{},"by_family":{},"by_behavior":{},"by_service":{},"by_api":{},"case_manifest_sha256":"x","decoder_qualification_sha256":"x","publisher_qualification_sha256":"x"}`, func() interface{} { return &resultDocument{} }},
		{"wire-results", "result-counts", `{"executed":0,"passed":0,"failed":0}`, func() interface{} { return &resultCounts{} }},
		{"wire-results", "integration-counts", `{"required":0,"executed":0,"adr6_not_applicable":0,"accepted":0,"missing":0}`, func() interface{} { return &integrationCounts{} }},
		{"wire-results", "total-counts", `{"executed":0,"passed":0,"not_applicable":0}`, func() interface{} { return &totalCounts{} }},
		{"wire-results", "adr6-reachability-counts", `{"delta_count":0,"spec_operations_considered":0,"mapping_operations_considered":0,"spec_channels_considered":0,"mapping_channels_considered":0,"spec_matching_channels":0,"mapping_matching_channels":0,"equal_channel_sets":0,"reachable_by_operation":{}}`, func() interface{} { return &adr6ReachabilityCounts{} }},
		{"wire-deltas", "delta-observation-document", `{"schema_version":1,"status":"pass","entry_count":0,"entries":[]}`, func() interface{} { return &deltaObservationDocument{} }},
		{"wire-deltas", "delta-observation-entry", `{"delta_id":"x","family":"x","runtime_status":"x","requirement_ids":[],"operation_integration_case_id":"x","operation_integration_status":"x","operation_integration_proof":null,"observed_behavior":[]}`, func() interface{} { return &deltaObservationEntry{} }},
		{"wire-mutations", "mutation-document", `{"schema_version":1,"status":"pass","mutant_count":0,"producer_mutants":0,"oracle_mutants":0,"adr6_oracle_mutants":0,"killed":0,"survived":0,"invalid":0,"mutants":[]}`, func() interface{} { return &mutationDocument{} }},
		{"wire-mutations", "mutation-result", `{"id":"x","kind":"x","status":"killed","reason":"x"}`, func() interface{} { return &mutationResult{} }},
		{"decoder-qualification", "decoder-report", `{"schema_version":1,"status":"pass","strict_object_count":0,"unknown_field_mutations":0,"trailing_json_mutations":0,"unqualified_mutations":0,"qualifications":[]}`, func() interface{} { return &decoderQualificationReport{} }},
		{"decoder-qualification", "decoder-result", `{"document_family":"x","object_family":"x","mutation":"x","mutation_sha256":"x","detector":"x","result":"rejected"}`, func() interface{} { return &decoderQualificationResult{} }},
		{"publisher-qualification", "publisher-report", `{"schema_version":1,"status":"pass","core_output_count":7,"core_transition_count":0,"core_injected_failures":0,"core_recovery_outcomes":0,"core_records_sha256":"x","output_count":7,"transition_count":0,"injected_failures":0,"recovery_outcomes":0,"unqualified_transitions":0,"records_sha256":"x","records":[]}`, func() interface{} { return &publisherQualificationReport{} }},
		{"publisher-qualification", "transition-record", `{"transition_id":"x","failure_observed":true,"immediate_outcome":"all-old","recovery_outcome":"all-new","input_proof_sha256":"x","outcome_proof_sha256":"x","result":"qualified"}`, func() interface{} { return &publication.QualificationRecord{} }},
		{"publication", "journal", `{"schema_version":1,"state":"prepared","published":[]}`, func() interface{} { return &PublicationJournal{} }},
	}
	report := decoderQualificationReport{SchemaVersion: 1, Status: "pass"}
	for _, candidate := range cases {
		mutated := strings.TrimSuffix(candidate.json, "}") + `,"wire_unknown_field":true}`
		err := strictDecodeBytes(candidate.document, []byte(mutated), candidate.target())
		if err == nil {
			return nil, fmt.Errorf("%s unknown-field mutation was not rejected", candidate.object)
		}
		if !strings.Contains(err.Error(), `unknown field "wire_unknown_field"`) {
			return nil, fmt.Errorf("%s unknown-field mutation used the wrong detector: %w", candidate.object, err)
		}
		report.Qualifications = append(report.Qualifications, decoderQualificationResult{
			DocumentFamily: candidate.document, ObjectFamily: candidate.object,
			Mutation: "unknown-field", MutationSHA256: digest([]byte(mutated)),
			Detector: `json.Decoder.DisallowUnknownFields: wire_unknown_field`, Result: "rejected",
		})
		report.UnknownMutations++
	}
	topFamilies := map[string]qualificationCase{}
	for _, candidate := range cases {
		if _, exists := topFamilies[candidate.document]; !exists {
			topFamilies[candidate.document] = candidate
		}
	}
	families := make([]string, 0, len(topFamilies))
	for family := range topFamilies {
		families = append(families, family)
	}
	sort.Strings(families)
	for _, family := range families {
		candidate := topFamilies[family]
		mutated := candidate.json + ` {}`
		err := strictDecodeBytes(candidate.document, []byte(mutated), candidate.target())
		if err == nil {
			return nil, fmt.Errorf("%s trailing mutation was not rejected", candidate.document)
		}
		if !strings.Contains(err.Error(), "trailing JSON content") {
			return nil, fmt.Errorf("%s trailing mutation used the wrong detector: %w", candidate.document, err)
		}
		report.Qualifications = append(report.Qualifications, decoderQualificationResult{
			DocumentFamily: candidate.document, ObjectFamily: "top-level",
			Mutation: "trailing-json", MutationSHA256: digest([]byte(mutated)),
			Detector: "strict EOF check", Result: "rejected",
		})
		report.TrailingMutations++
	}
	report.StrictObjectCount = len(cases)
	return canonicalJSON(report)
}

func PublicationTransitionNames(outputCount int) []string {
	return publication.TransitionNames(outputCount)
}

func buildPublisherQualification(artifacts []Artifact) ([]byte, error) {
	inputs := make([]publication.Artifact, 0, len(artifacts))
	for _, artifact := range artifacts {
		proofData := artifact.Data
		switch artifact.Path {
		case publisherReportPath:
			proofData = []byte(publisherProofPlaceholder)
		case "tools/generated-sdk/evidence/wire/results.json":
			var result resultDocument
			if err := strictDecodeBytes("publisher-proof-results", artifact.Data, &result); err != nil {
				return nil, err
			}
			result.PublisherReportSHA256 = publisherProofPlaceholder
			var err error
			proofData, err = canonicalJSON(result)
			if err != nil {
				return nil, err
			}
		}
		inputs = append(inputs, publication.Artifact{
			Path: artifact.Path, Data: artifact.Data, ProofData: proofData,
		})
	}
	measured, err := publication.SelfQualifyArtifacts(inputs)
	if err != nil {
		return nil, fmt.Errorf("qualify %d-output publisher: %w", len(artifacts), err)
	}
	report := publisherQualificationReport{
		SchemaVersion: 1, Status: "pass",
		CoreOutputCount: measured.OutputCount, CoreTransitionCount: measured.TransitionCount,
		CoreInjectedFailures: measured.InjectedFailures, CoreRecoveryOutcomes: measured.RecoveryOutcomes,
		CoreRecordsSHA256: measured.RecordsSHA256,
		OutputCount:       measured.OutputCount, TransitionCount: measured.TransitionCount,
		InjectedFailures: measured.InjectedFailures, RecoveryOutcomes: measured.RecoveryOutcomes,
		UnqualifiedTransitions: measured.Unqualified, RecordsSHA256: measured.RecordsSHA256,
		Records: measured.Records,
	}
	return canonicalJSON(report)
}

func publisherQualificationValid(report publisherQualificationReport) bool {
	wantTransitions := PublicationTransitionNames(report.OutputCount)
	if report.SchemaVersion != 1 || report.Status != "pass" ||
		report.OutputCount != 7 || report.TransitionCount != len(wantTransitions) ||
		len(report.Records) != len(wantTransitions) {
		return false
	}
	failures := 0
	recoveries := 0
	unqualified := 0
	for index, record := range report.Records {
		if record.TransitionID != wantTransitions[index] ||
			(record.ImmediateOutcome != "all-old" &&
				record.ImmediateOutcome != "mixed" &&
				record.ImmediateOutcome != "all-new") {
			return false
		}
		if record.FailureObserved {
			failures++
		}
		if record.RecoveryOutcome == "all-new" {
			recoveries++
		}
		if record.Result != "qualified" {
			unqualified++
		}
		if record.InputProofSHA256 == "" || record.OutcomeProofSHA256 == "" {
			return false
		}
	}
	recordsData, err := json.Marshal(report.Records)
	if err != nil {
		return false
	}
	recordsSHA256 := digest(recordsData)
	return report.InjectedFailures == failures &&
		report.RecoveryOutcomes == recoveries &&
		report.UnqualifiedTransitions == unqualified &&
		failures == len(report.Records) &&
		recoveries == len(report.Records) &&
		unqualified == 0 &&
		report.RecordsSHA256 == recordsSHA256 &&
		report.CoreOutputCount == report.OutputCount &&
		report.CoreTransitionCount == report.TransitionCount &&
		report.CoreInjectedFailures == report.InjectedFailures &&
		report.CoreRecoveryOutcomes == report.RecoveryOutcomes &&
		report.CoreRecordsSHA256 == report.RecordsSHA256
}
