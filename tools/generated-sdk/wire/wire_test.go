package wire

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/alpacahq/alpaca-trade-api-go/v3/tools/generated-sdk/wire/publication"
)

func TestCaptureOmitsCredentialHeaderValues(t *testing.T) {
	captured := capture{}
	transport := &scriptedTransport{
		fixture: responseFixture{Status: http.StatusOK, ContentType: "application/json", Body: []byte(`{}`)},
		capture: &captured,
	}
	req, err := http.NewRequest(http.MethodGet, "https://wire.invalid/v2/account", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("APCA-API-KEY-ID", "synthetic-key-value")
	req.Header.Set("APCA-API-SECRET-KEY", "synthetic-secret-value")
	req.Header.Set("Accept", "application/json")

	resp, err := transport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()

	if got := headerValueFold(transport.rawHeaders, "APCA-API-SECRET-KEY"); got != "synthetic-secret-value" {
		t.Fatalf("rawHeaders lost secret header value: got %q", got)
	}
	wantPresent := []string{"APCA-API-KEY-ID", "APCA-API-SECRET-KEY", "Accept"}
	if !reflect.DeepEqual(captured.PresentHeaders, wantPresent) {
		t.Fatalf("PresentHeaders = %v, want %v", captured.PresentHeaders, wantPresent)
	}
	encoded, err := json.Marshal(captured)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"synthetic-key-value", "synthetic-secret-value"} {
		if bytes.Contains(encoded, []byte(forbidden)) {
			t.Fatalf("serialized capture leaked header value %q: %s", forbidden, encoded)
		}
	}
}

func TestCurrentGoExecutablePrefersGOROOT(t *testing.T) {
	goRoot := t.TempDir()
	binDir := filepath.Join(goRoot, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(binDir, goExecutableName())
	if err := os.WriteFile(want, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOROOT", goRoot)
	if got := currentGoExecutable(); got != want {
		t.Fatalf("currentGoExecutable() = %q, want %q", got, want)
	}

	t.Setenv("GOROOT", t.TempDir())
	if got := currentGoExecutable(); got != goExecutableName() {
		t.Fatalf("currentGoExecutable() missing binary = %q, want %q", got, goExecutableName())
	}

	t.Setenv("GOROOT", "")
	if got := currentGoExecutable(); got != goExecutableName() {
		t.Fatalf("currentGoExecutable() empty GOROOT = %q, want %q", got, goExecutableName())
	}
}

func TestReadJSONRejectsTrailingContent(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "input.json"), []byte(`{"requirements":[]} {}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var target requirementFile
	if err := readJSON(root, "input.json", &target); err == nil {
		t.Fatal("trailing JSON was accepted")
	}
}

func TestReadJSONRejectsUnknownFields(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "input.json")
	if err := os.WriteFile(path, []byte(`{"requirements":[],"unknown":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var target requirementFile
	if err := readJSON(root, "input.json", &target); err == nil {
		t.Fatal("unknown field was accepted")
	}
}

func TestDecoderQualificationCoversEveryFixedObjectAndTopLevelFamily(t *testing.T) {
	data, err := buildDecoderQualification()
	if err != nil {
		t.Fatal(err)
	}
	var report decoderQualificationReport
	if err := strictDecodeBytes("decoder-report", data, &report); err != nil {
		t.Fatal(err)
	}
	if report.Status != "pass" || report.StrictObjectCount != report.UnknownMutations ||
		report.TrailingMutations == 0 || report.Unqualified != 0 {
		t.Fatalf("decoder report = %+v", report)
	}
}

func TestPublisherQualificationEnumeratesEveryTransition(t *testing.T) {
	resultsFixture := `{"schema_version":1,"status":"pass","blocking_reasons":[],` +
		`"mandatory":{"executed":0,"passed":0,"failed":0},` +
		`"operation_integrations":{"required":0,"executed":0,"adr6_not_applicable":0,"accepted":0,"missing":0},` +
		`"adr6_reachability":{"delta_count":0,"spec_operations_considered":0,"mapping_operations_considered":0,` +
		`"spec_channels_considered":0,"mapping_channels_considered":0,"spec_matching_channels":0,` +
		`"mapping_matching_channels":0,"equal_channel_sets":0,"reachable_by_operation":{}},` +
		`"total":{"executed":0,"passed":0,"not_applicable":0},` +
		`"by_kind":{},"by_family":{},"by_behavior":{},"by_service":{},"by_api":{},` +
		`"case_manifest_sha256":"x","decoder_qualification_sha256":"x","publisher_qualification_sha256":"x"}`
	artifacts := []Artifact{
		{"tools/generated-sdk/evidence/wire/registry.json", []byte(`{"registry":true}`)},
		{"tools/generated-sdk/evidence/wire/case-manifest.json", []byte(`{"manifest":true}`)},
		{"tools/generated-sdk/evidence/wire/results.json", []byte(resultsFixture)},
		{"tools/generated-sdk/evidence/wire/delta-observations.json", []byte(`{"deltas":true}`)},
		{"tools/generated-sdk/evidence/checks/wire-mutations.json", []byte(`{"mutations":true}`)},
		{decoderReportPath, []byte(`{"decoder":true}`)},
		{publisherReportPath, []byte(publisherProofPlaceholder)},
	}
	data, err := buildPublisherQualification(artifacts)
	if err != nil {
		t.Fatal(err)
	}
	var report publisherQualificationReport
	if err := strictDecodeBytes("publisher-report", data, &report); err != nil {
		t.Fatal(err)
	}
	want := publication.TransitionNames(7)
	if report.Status != "pass" || report.TransitionCount != len(want) ||
		report.CoreOutputCount != 7 || report.CoreTransitionCount != len(want) ||
		report.CoreInjectedFailures != len(want) || report.CoreRecoveryOutcomes != len(want) ||
		report.InjectedFailures != len(want) || report.RecoveryOutcomes != len(want) ||
		report.UnqualifiedTransitions != 0 || len(report.Records) != len(want) ||
		report.RecordsSHA256 == "" || report.CoreRecordsSHA256 == "" ||
		!publisherQualificationValid(report) {
		t.Fatalf("publisher report = %+v", report)
	}
}

func TestAuditedArtifactsAreComplete(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repo := filepath.Clean(filepath.Join(filepath.Dir(file), "../../.."))
	artifacts, err := BuildArtifacts(repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateArtifactsComplete(artifacts); err != nil {
		t.Fatalf("Wire artifacts must be complete after both qualifications pass: %v", err)
	}
	for _, artifact := range artifacts {
		if artifact.Path != "tools/generated-sdk/evidence/wire/results.json" {
			continue
		}
		var result resultDocument
		if err := strictDecodeBytes("wire-results", artifact.Data, &result); err != nil {
			t.Fatal(err)
		}
		if result.Status != "pass" {
			t.Fatalf("status = %q, want pass", result.Status)
		}
		return
	}
	t.Fatal("results artifact missing")
}

func TestMutationProbe(t *testing.T) {
	if os.Getenv("WIRE_MUTATION_PROBE") != "1" {
		t.Skip("source-overlay probe only")
	}
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repo := filepath.Clean(filepath.Join(filepath.Dir(file), "../../.."))
	_, err := BuildArtifacts(repo)
	detector := os.Getenv("WIRE_MUTATION_DETECTOR")
	if !detectorMatches(err, detector) {
		t.Fatalf("WIRE-MUTATION-UNRELATED:%s: detector=%q error=%v", os.Getenv("WIRE_MUTATION_ID"), detector, err)
	}
	t.Fatalf("WIRE-MUTATION-KILLED:%s:%s", os.Getenv("WIRE_MUTATION_ID"), detector)
}

func TestInputsExist(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repo := filepath.Clean(filepath.Join(filepath.Dir(file), "../../.."))
	for _, path := range []string{requirementsPath, deltasPath, mappingPath} {
		if _, err := os.Stat(filepath.Join(repo, path)); err != nil {
			t.Errorf("%s: %v", path, err)
		}
	}
}

func TestPlaceOrderDeltaRejectsChangedMissingAndExtraFields(t *testing.T) {
	expected := []byte(
		`{"symbol":"AAPL","qty":"2.5","extended_hours":false,` +
			`"client_order_id":"","legs":null,"position_intent":"buy_to_open"}`,
	)
	allowed := []byte(
		`{"symbol":"AAPL","qty":"2.5","extended_hours":false,` +
			`"client_order_id":"","position_intent":"buy_to_open"}`,
	)
	delta, err := compareJSONBodies(expected, allowed)
	if err != nil {
		t.Fatal(err)
	}
	if err := validatePlaceOrderDelta("POPULATED", delta); err != nil {
		t.Fatalf("allowed place-order delta failed: %v", err)
	}

	for name, generated := range map[string][]byte{
		"changed-qty": []byte(
			`{"symbol":"AAPL","qty":"9.9","extended_hours":false,` +
				`"client_order_id":"","position_intent":"buy_to_open"}`,
		),
		"changed-extended-hours": []byte(
			`{"symbol":"AAPL","qty":"2.5","extended_hours":true,` +
				`"client_order_id":"","position_intent":"buy_to_open"}`,
		),
		"missing-position-intent": []byte(
			`{"symbol":"AAPL","qty":"2.5","extended_hours":false,"client_order_id":""}`,
		),
		"unexpected-extra-field": []byte(
			`{"symbol":"AAPL","qty":"2.5","extended_hours":false,` +
				`"client_order_id":"","position_intent":"buy_to_open","extra":1}`,
		),
	} {
		t.Run(name, func(t *testing.T) {
			badDelta, err := compareJSONBodies(expected, generated)
			if err != nil {
				t.Fatal(err)
			}
			if err := validatePlaceOrderDelta("POPULATED", badDelta); err == nil {
				t.Fatalf("expected place-order delta error for %s, got nil", name)
			}
		})
	}
}

func TestVerifyMappingSchemaCompletenessRejectsIncompleteMappings(t *testing.T) {
	complete := mappingFile{
		Schemas: []schemaMapping{{API: "trading", Identity: "#/components/schemas/Order", Complete: true}},
		Counts:  mappingCounts{ReachableSchemas: 1, CompleteSchemas: 1, IncompleteSchemas: 0},
	}
	if err := verifyMappingSchemaCompleteness(complete); err != nil {
		t.Fatalf("complete mapping rejected: %v", err)
	}

	incompleteSchema := mappingFile{
		Schemas: []schemaMapping{{API: "trading", Identity: "#/components/schemas/Order", Complete: false}},
		Counts:  mappingCounts{ReachableSchemas: 1, CompleteSchemas: 0, IncompleteSchemas: 1},
	}
	if err := verifyMappingSchemaCompleteness(incompleteSchema); err == nil {
		t.Fatal("incomplete schema mapping was accepted")
	}

	inconsistentCount := mappingFile{
		Schemas: []schemaMapping{{API: "trading", Identity: "#/components/schemas/Order", Complete: true}},
		Counts:  mappingCounts{ReachableSchemas: 1, CompleteSchemas: 1, IncompleteSchemas: 1},
	}
	if err := verifyMappingSchemaCompleteness(inconsistentCount); err == nil {
		t.Fatal("non-zero incomplete_schemas count was accepted")
	}
}
