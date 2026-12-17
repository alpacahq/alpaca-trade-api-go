// Package wire qualifies the installed generated clients without modifying them.
//
//nolint:cyclop,exhaustive,funlen,gocognit,goconst,gocyclo,lll,nestif,unconvert // Reflection is isolated to the generated-client registry.
package wire

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync/atomic"

	marketdata "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/marketdata"
	trading "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
)

const (
	requirementsPath = "tools/generated-sdk/inventory/wire-semantic-requirements.json"
	deltasPath       = "tools/generated-sdk/inventory/generated-semantic-deltas.json"
	mappingPath      = "tools/generated-sdk/inventory/spec-to-generated.json"
	tradingSpecPath  = "tools/generated-sdk/specs/trading.openapi.json"
	marketSpecPath   = "tools/generated-sdk/specs/market-data.openapi.json"
)

type requirementFile struct {
	SchemaVersion    int           `json:"schema_version"`
	Source           string        `json:"source"`
	DeltaCount       int           `json:"delta_count"`
	RequirementCount int           `json:"requirement_count"`
	Requirements     []requirement `json:"requirements"`
	ClosurePolicy    []string      `json:"closure_policy"`
}

type requirement struct {
	ID             string          `json:"id"`
	DeltaID        string          `json:"delta_id"`
	SchemaIdentity string          `json:"schema_identity"`
	Family         string          `json:"family"`
	CaseKind       string          `json:"case_kind"`
	Input          json.RawMessage `json:"input"`
	Expected       string          `json:"expected"`
	FailureAction  string          `json:"failure_action"`
}

type deltaFile struct {
	SchemaVersion int            `json:"schema_version"`
	EntryCount    int            `json:"entry_count"`
	FamilyCounts  map[string]int `json:"family_counts"`
	Entries       []delta        `json:"entries"`
}

type delta struct {
	ID                 string            `json:"id"`
	API                string            `json:"api"`
	SchemaIdentity     string            `json:"schema_identity"`
	SchemaDigest       string            `json:"schema_digest"`
	Family             string            `json:"family"`
	GeneratedType      string            `json:"generated_type"`
	SpecEnumWireValues []json.RawMessage `json:"spec_enum_wire_values"`
	GeneratedConstants []json.RawMessage `json:"generated_enum_constants"`
	UnknownSentinel    json.RawMessage   `json:"unknown_sentinel"`
	EvidencePaths      [][]evidence      `json:"evidence_paths"`
	SpecShape          json.RawMessage   `json:"spec_shape"`
	ExpectedBehavior   string            `json:"expected_static_behavior"`
	RuntimeRisk        string            `json:"runtime_risk"`
	RequirementIDs     []string          `json:"requirement_ids"`
}

type sourceLocation struct {
	File string `json:"file"`
	Line int    `json:"line"`
}

type evidence struct {
	Kind       string         `json:"kind"`
	GoType     string         `json:"go_type"`
	GoField    string         `json:"go_field"`
	JSONName   string         `json:"json_name"`
	SchemaPath string         `json:"schema_path"`
	Detail     string         `json:"detail"`
	TypeID     string         `json:"type_identity"`
	Location   sourceLocation `json:"location"`
}

type mappingFile struct {
	SchemaVersion            int               `json:"schema_version"`
	GenerationManifestSHA256 string            `json:"generation_manifest_sha256"`
	SpecificationSHA256      map[string]string `json:"specification_sha256"`
	Operations               []operation       `json:"operations"`
	Schemas                  []schemaMapping   `json:"schemas"`
	Counts                   mappingCounts     `json:"counts"`
}

type operation struct {
	API            string            `json:"api"`
	OperationID    string            `json:"operation_id"`
	Method         string            `json:"method"`
	Path           string            `json:"path"`
	Service        string            `json:"service"`
	BuilderMethod  string            `json:"builder_method"`
	RequestType    string            `json:"request_type"`
	ExecuteMethod  string            `json:"execute_method"`
	MethodEvidence sourceLocation    `json:"method_evidence"`
	PathEvidence   sourceLocation    `json:"path_evidence"`
	Parameters     []parameter       `json:"parameters"`
	Bodies         []body            `json:"bodies"`
	ResultType     string            `json:"result_type"`
	ReturnTypes    []string          `json:"return_types"`
	ErrorType      string            `json:"error_type"`
	Responses      []responseMapping `json:"responses"`
}

type parameter struct {
	Name                      string          `json:"name"`
	In                        string          `json:"in"`
	Style                     string          `json:"style"`
	Explode                   bool            `json:"explode"`
	Required                  bool            `json:"required"`
	Schema                    string          `json:"schema"`
	RequestField              string          `json:"request_field"`
	GoType                    string          `json:"go_type"`
	PublicBinding             string          `json:"public_binding"`
	BindingType               string          `json:"binding_type"`
	GeneratedStyle            string          `json:"generated_style"`
	GeneratedCollectionFormat string          `json:"generated_collection_format"`
	SerializationEvidence     sourceLocation  `json:"serialization_evidence"`
	RequiredGuardEvidence     *sourceLocation `json:"required_guard_evidence,omitempty"`
}

type body struct {
	Required              bool            `json:"required"`
	MediaType             string          `json:"media_type"`
	Schema                string          `json:"schema"`
	RequestField          string          `json:"request_field"`
	GoType                string          `json:"go_type"`
	PublicBinding         string          `json:"public_binding"`
	BindingEvidence       sourceLocation  `json:"binding_evidence"`
	RequiredGuardEvidence *sourceLocation `json:"required_guard_evidence,omitempty"`
}

type mediaMapping struct {
	MediaType  string `json:"media_type"`
	Schema     string `json:"schema"`
	Handling   string `json:"handling"`
	ResultType string `json:"result_type,omitempty"`
}

type headerMapping struct {
	Name     string         `json:"name"`
	Required bool           `json:"required"`
	Schema   string         `json:"schema"`
	Handling string         `json:"handling"`
	GoType   string         `json:"go_type"`
	Source   string         `json:"source"`
	Evidence sourceLocation `json:"evidence"`
}

type responseMapping struct {
	Status     string          `json:"status"`
	Handling   string          `json:"handling"`
	ResultType string          `json:"result_type,omitempty"`
	Media      []mediaMapping  `json:"media"`
	Headers    []headerMapping `json:"headers"`
	Evidence   sourceLocation  `json:"evidence"`
}

type schemaMapping struct {
	API             string            `json:"api"`
	Identity        string            `json:"identity"`
	Digest          string            `json:"digest"`
	Representation  string            `json:"representation"`
	GoType          string            `json:"go_type"`
	EvidencePaths   [][]evidence      `json:"evidence_paths"`
	EnumValues      []json.RawMessage `json:"enum_values,omitempty"`
	Methods         []methodProof     `json:"methods,omitempty"`
	Notes           []string          `json:"notes,omitempty"`
	Complete        bool              `json:"complete"`
	Issues          []string          `json:"issues,omitempty"`
	SemanticStatus  string            `json:"semantic_status"`
	SemanticDeltaID string            `json:"semantic_delta_id,omitempty"`
	Parent          string            `json:"parent,omitempty"`
}

type methodProof struct {
	Type     string         `json:"type"`
	Method   string         `json:"method"`
	Location sourceLocation `json:"location"`
}

type mappingCounts struct {
	Operations        int `json:"operations"`
	Parameters        int `json:"parameters"`
	Bodies            int `json:"bodies"`
	BodyMedia         int `json:"body_media"`
	Responses         int `json:"responses"`
	ResponseHeaders   int `json:"response_headers"`
	ResponseMedia     int `json:"response_media"`
	ReachableSchemas  int `json:"reachable_schemas"`
	CompleteSchemas   int `json:"complete_schemas"`
	IncompleteSchemas int `json:"incomplete_schemas"`
}

type caseRecord[T any] struct {
	ID              string   `json:"id"`
	Kind            string   `json:"kind"`
	Family          string   `json:"family,omitempty"`
	Behavior        string   `json:"behavior,omitempty"`
	RequirementID   string   `json:"requirement_id,omitempty"`
	DeltaID         string   `json:"delta_id,omitempty"`
	API             string   `json:"api,omitempty"`
	OperationID     string   `json:"operation_id,omitempty"`
	SchemaIdentity  string   `json:"schema_identity,omitempty"`
	GeneratedMethod string   `json:"generated_method,omitempty"`
	GeneratedType   string   `json:"generated_type,omitempty"`
	GeneratedField  string   `json:"generated_field,omitempty"`
	Fixture         T        `json:"fixture"`
	Assertions      []string `json:"assertions"`
	Status          string   `json:"status"`
	Observation     T        `json:"observation,omitempty"`
}

type (
	CaseRecord         = caseRecord[any]
	caseRecordDocument = caseRecord[json.RawMessage]
)

type Artifact struct {
	Path string
	Data []byte
}

type capture struct {
	Method         string   `json:"method"`
	URL            string   `json:"url"`
	Path           string   `json:"path"`
	RawQuery       string   `json:"raw_query"`
	PresentHeaders []string `json:"present_headers,omitempty"`
	Body           []byte   `json:"body,omitempty"`
	ReplayBody     []byte   `json:"replay_body,omitempty"`
}

type requestCaptureExpectation struct {
	Method     string
	Path       string
	RawQuery   string
	Body       []byte
	ReplayBody []byte
	Headers    http.Header
}

func assertRequestCaptureEqual(actual capture, actualHeaders http.Header, expected requestCaptureExpectation) error {
	if expected.Method != "" && actual.Method != expected.Method {
		return fmt.Errorf("request capture mismatch: method=%s want=%s", actual.Method, expected.Method)
	}
	if expected.Path != "" && actual.Path != expected.Path {
		return fmt.Errorf("request capture mismatch: path=%s want=%s", actual.Path, expected.Path)
	}
	if actual.RawQuery != expected.RawQuery {
		return fmt.Errorf("request capture mismatch: query=%s want=%s", actual.RawQuery, expected.RawQuery)
	}
	if expected.Body != nil && !bytes.Equal(actual.Body, expected.Body) {
		return fmt.Errorf("request capture mismatch: body_sha256=%s want=%s", digest(actual.Body), digest(expected.Body))
	}
	if expected.ReplayBody != nil && !bytes.Equal(actual.ReplayBody, expected.ReplayBody) {
		return fmt.Errorf("request capture mismatch: replay_sha256=%s want=%s",
			digest(actual.ReplayBody), digest(expected.ReplayBody))
	}
	for name, values := range expected.Headers {
		if !reflect.DeepEqual(actualHeaders.Values(name), values) {
			return fmt.Errorf("request capture mismatch: header=%s got=%v want=%v",
				name, actualHeaders.Values(name), values)
		}
	}
	return nil
}

func assertResponseStatus(response *http.Response, expected int) error {
	if response == nil || response.StatusCode != expected {
		actual := 0
		if response != nil {
			actual = response.StatusCode
		}
		return fmt.Errorf("response status mismatch: got=%d want=%d", actual, expected)
	}
	return nil
}

func assertResponseMedia(response *http.Response, expected string) error {
	actual := ""
	if response != nil {
		actual = response.Header.Get("Content-Type")
	}
	if !strings.HasPrefix(strings.ToLower(actual), strings.ToLower(expected)) {
		return fmt.Errorf("response media mismatch: got=%q want=%q", actual, expected)
	}
	return nil
}

func assertResponseBody(actual, expected []byte) error {
	if !bytes.Equal(actual, expected) {
		return fmt.Errorf("response body mismatch: got_len=%d want_sha256=%s", len(actual), digest(expected))
	}
	return nil
}

func errorTypeName(err error) string {
	if err == nil {
		return "<nil>"
	}
	var tradingErr *trading.GenericOpenAPIError
	if errors.As(err, &tradingErr) {
		return "*trading.GenericOpenAPIError"
	}
	var marketErr *marketdata.GenericOpenAPIError
	if errors.As(err, &marketErr) {
		return "*marketdata.GenericOpenAPIError"
	}
	return "unexpected-error-type"
}

func assertExactStringSet(label string, actual, expected []string) error {
	if !sameStringSet(actual, expected) {
		return fmt.Errorf("%s set mismatch: got=%v want=%v", label, actual, expected)
	}
	return nil
}

type responseFixture struct {
	Status      int
	ContentType string
	Body        []byte
	Headers     http.Header
}

type scriptedTransport struct {
	fixture      responseFixture
	capture      *capture
	rawHeaders   http.Header
	closeTracker *responseCloseTracker
}

type responseCloseTracker struct {
	closed atomic.Bool
}

type trackedBody struct {
	io.Reader
	tracker *responseCloseTracker
}

func (b *trackedBody) Close() error {
	b.tracker.closed.Store(true)
	return nil
}

var trackedCaptureHeaders = []string{
	"APCA-API-KEY-ID",
	"APCA-API-SECRET-KEY",
	"Accept",
	"Authorization",
	"Content-Type",
	"User-Agent",
}

func observedHeaderNames(header http.Header) []string {
	var present []string
	for _, name := range trackedCaptureHeaders {
		if headerValueFold(header, name) != "" {
			present = append(present, name)
		}
	}
	return present
}

func (s *scriptedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var body []byte
	var err error
	if req.Body != nil {
		body, err = io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
	}
	var replay []byte
	if req.GetBody != nil {
		r, getErr := req.GetBody()
		if getErr != nil {
			return nil, getErr
		}
		replay, err = io.ReadAll(r)
		_ = r.Close()
		if err != nil {
			return nil, err
		}
	}
	s.rawHeaders = req.Header.Clone()
	*s.capture = capture{
		Method:         req.Method,
		URL:            req.URL.String(),
		Path:           req.URL.EscapedPath(),
		RawQuery:       req.URL.RawQuery,
		PresentHeaders: observedHeaderNames(req.Header),
		Body:           append([]byte(nil), body...),
		ReplayBody:     append([]byte(nil), replay...),
	}
	headers := s.fixture.Headers.Clone()
	if headers == nil {
		headers = make(http.Header)
	}
	if s.fixture.ContentType != "" {
		headers.Set("Content-Type", s.fixture.ContentType)
	}
	status := s.fixture.Status
	if status == 0 {
		status = http.StatusBadRequest
	}
	tracker := s.closeTracker
	if tracker == nil {
		tracker = new(responseCloseTracker)
	}
	return &http.Response{
		StatusCode: status,
		Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Header:     headers,
		Body:       &trackedBody{Reader: bytes.NewReader(s.fixture.Body), tracker: tracker},
		Request:    req,
	}, nil
}

type runner struct {
	repo          string
	requirements  []requirement
	deltas        map[string]delta
	operations    []operation
	specLiterals  map[string]operationLiteral
	specDocuments map[string]specDocument
	adr6Proofs    map[string]adr6ReachabilityProof
	cases         []CaseRecord
}

type operationLiteral struct {
	Method string
	Path   string
	SSE    bool
}

// BuildArtifacts runs every Wire case and returns canonical artifacts.
func BuildArtifacts(repo string) ([]Artifact, error) {
	r, err := loadRunner(repo)
	if err != nil {
		return nil, err
	}
	if err := r.runRequirements(); err != nil {
		return nil, err
	}
	if err := r.runDeltaIntegrations(); err != nil {
		return nil, err
	}
	if err := r.runFocused(); err != nil {
		return nil, err
	}
	if err := r.runTransportCoverage(); err != nil {
		return nil, err
	}
	mutations, err := r.runMutations()
	if err != nil {
		return nil, err
	}
	return r.artifacts(mutations)
}

func loadRunner(repo string) (*runner, error) {
	var requirements requirementFile
	if err := readJSON(repo, requirementsPath, &requirements); err != nil {
		return nil, err
	}
	var deltas deltaFile
	if err := readJSON(repo, deltasPath, &deltas); err != nil {
		return nil, err
	}
	var mapping mappingFile
	if err := readJSON(repo, mappingPath, &mapping); err != nil {
		return nil, err
	}
	if len(requirements.Requirements) == 0 || len(deltas.Entries) == 0 ||
		len(requirements.Requirements) != requirements.RequirementCount ||
		len(deltas.Entries) != deltas.EntryCount ||
		requirements.DeltaCount != deltas.EntryCount {
		return nil, fmt.Errorf(
			"wire input cardinality inconsistent: requirements=%d (header=%d, delta_count=%d) deltas=%d (header=%d)",
			len(requirements.Requirements), requirements.RequirementCount, requirements.DeltaCount,
			len(deltas.Entries), deltas.EntryCount,
		)
	}
	deltaMap := make(map[string]delta, len(deltas.Entries))
	for _, d := range deltas.Entries {
		deltaMap[d.ID] = d
	}
	specLiterals, err := loadSpecLiterals(repo)
	if err != nil {
		return nil, err
	}
	if err := verifyMappingInputs(repo, mapping, specLiterals); err != nil {
		return nil, err
	}
	specDocuments, err := loadSpecDocuments(repo)
	if err != nil {
		return nil, err
	}
	result := &runner{
		repo: repo, requirements: requirements.Requirements, deltas: deltaMap,
		operations: mapping.Operations, specLiterals: specLiterals, specDocuments: specDocuments,
		adr6Proofs: map[string]adr6ReachabilityProof{},
	}
	if err := result.verifyRegistryTypes(); err != nil {
		return nil, err
	}
	return result, nil
}

func verifyMappingInputs(repo string, mapping mappingFile, specifications map[string]operationLiteral) error {
	generation, err := os.ReadFile(filepath.Join(repo, "tools/generated-sdk/evidence/generation.json"))
	if err != nil {
		return err
	}
	if got := digest(generation); got != mapping.GenerationManifestSHA256 {
		return fmt.Errorf("mapping generation manifest digest is %s, want %s", mapping.GenerationManifestSHA256, got)
	}
	for api, path := range map[string]string{"trading": tradingSpecPath, "market_data": marketSpecPath} {
		data, err := os.ReadFile(filepath.Join(repo, path))
		if err != nil {
			return err
		}
		if got := digest(data); mapping.SpecificationSHA256[api] != got {
			return fmt.Errorf("mapping %s specification digest is %s, want %s", api, mapping.SpecificationSHA256[api], got)
		}
	}
	seen := make(map[string]bool, len(mapping.Operations))
	for _, op := range mapping.Operations {
		key := op.API + "." + op.OperationID
		if seen[key] {
			return fmt.Errorf("duplicate mapping operation %s", key)
		}
		seen[key] = true
		literal, ok := specifications[key]
		if !ok {
			return fmt.Errorf("mapping operation %s is absent from pinned specifications", key)
		}
		if op.Method != literal.Method || op.Path != literal.Path {
			return fmt.Errorf("mapping operation %s method/path differs from pinned specification", key)
		}
	}
	if len(seen) != len(specifications) {
		var missing []string
		for key := range specifications {
			if !seen[key] {
				missing = append(missing, key)
			}
		}
		sort.Strings(missing)
		return fmt.Errorf("mapping is missing pinned specification operations: %v", missing)
	}
	var sse []string
	for key, literal := range specifications {
		if literal.SSE {
			sse = append(sse, key)
		}
	}
	sort.Strings(sse)
	wantSSE := []string{
		"market_data.SubscribeToCorporateActionsEventsSSE",
		"trading.subscribeToActivitiesSSE",
	}
	if !reflect.DeepEqual(sse, wantSSE) {
		return fmt.Errorf("pinned specification SSE set is %v, want %v", sse, wantSSE)
	}
	return verifyMappingSchemaCompleteness(mapping)
}

func verifyMappingSchemaCompleteness(mapping mappingFile) error {
	var incomplete []string
	for _, schema := range mapping.Schemas {
		if !schema.Complete {
			incomplete = append(incomplete, schema.API+"."+schema.Identity)
		}
	}
	if mapping.Counts.IncompleteSchemas != 0 || len(incomplete) != 0 {
		sort.Strings(incomplete)
		return fmt.Errorf(
			"mapping contains incomplete schema representations: count=%d schemas=%v",
			mapping.Counts.IncompleteSchemas,
			incomplete,
		)
	}
	if mapping.Counts.CompleteSchemas != len(mapping.Schemas) ||
		mapping.Counts.ReachableSchemas != len(mapping.Schemas) {
		return fmt.Errorf(
			"mapping schema counts inconsistent: reachable=%d complete=%d incomplete=%d total=%d",
			mapping.Counts.ReachableSchemas,
			mapping.Counts.CompleteSchemas,
			mapping.Counts.IncompleteSchemas,
			len(mapping.Schemas),
		)
	}
	return nil
}

func (r *runner) verifyRegistryTypes() error {
	const module = "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/"
	for _, d := range r.deltas {
		if strings.HasPrefix(d.SchemaIdentity, "inline:") {
			continue
		}
		path := d.EvidencePaths[0]
		root := path[0]
		leaf := path[len(path)-1]
		typeID := d.API + "." + root.GoType
		modelType, ok := modelTypes[typeID]
		if !ok {
			return fmt.Errorf("registry type %s missing", typeID)
		}
		packageName := strings.ReplaceAll(d.API, "_", "")
		if modelType.PkgPath() != module+packageName || modelType.Name() != root.GoType {
			return fmt.Errorf(
				"registry type %s identity mismatch: package=%s name=%s",
				typeID, modelType.PkgPath(), modelType.Name(),
			)
		}
		field, ok := modelType.FieldByName(leaf.GoField)
		if !ok {
			return fmt.Errorf("registry field %s.%s missing", typeID, leaf.GoField)
		}
		jsonName := strings.Split(field.Tag.Get("json"), ",")[0]
		if jsonName != leaf.JSONName {
			return fmt.Errorf("registry field %s.%s JSON path = %s, want %s", typeID, leaf.GoField, jsonName, leaf.JSONName)
		}
	}
	return nil
}

func loadSpecLiterals(repo string) (map[string]operationLiteral, error) {
	result := map[string]operationLiteral{}
	for api, path := range map[string]string{"trading": tradingSpecPath, "market_data": marketSpecPath} {
		data, err := os.ReadFile(repo + "/" + path)
		if err != nil {
			return nil, err
		}
		var document specDocument
		if err := strictDecodeBytes("openapi-"+api, data, &document); err != nil {
			return nil, err
		}
		for literalPath, pathItem := range document.Paths {
			for method, raw := range pathItem {
				switch strings.ToUpper(method) {
				case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
				default:
					continue
				}
				var specOperation struct {
					OperationID string `json:"operationId"`
				}
				if err := json.Unmarshal(raw, &specOperation); err != nil {
					return nil, err
				}
				if specOperation.OperationID == "" {
					return nil, fmt.Errorf("%s %s %s has no operationId", api, method, literalPath)
				}
				result[api+"."+specOperation.OperationID] = operationLiteral{
					Method: strings.ToUpper(method), Path: literalPath,
					SSE: bytes.Contains(raw, []byte(`"text/event-stream"`)),
				}
			}
		}
	}
	if len(result) == 0 {
		return nil, errors.New("independent specification operation count is 0")
	}
	return result, nil
}

func readJSON(repo, path string, dst interface{}) error {
	data, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(path)))
	if err != nil {
		return err
	}
	return strictDecodeBytes(path, data, dst)
}

func (r *runner) runRequirements() error {
	seen := make(map[string]bool, len(r.requirements))
	for _, req := range r.requirements {
		if seen[req.ID] {
			return fmt.Errorf("duplicate requirement %s", req.ID)
		}
		seen[req.ID] = true
		d, ok := r.deltas[req.DeltaID]
		if !ok {
			return fmt.Errorf("%s references missing delta %s", req.ID, req.DeltaID)
		}
		var record CaseRecord
		var err error
		if strings.HasPrefix(req.SchemaIdentity, "inline:") {
			record, err = r.runInlineRequirement(req, d)
		} else {
			record, err = r.runModelRequirement(req, d)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", req.ID, err)
		}
		r.cases = append(r.cases, record)
	}
	if len(seen) != len(r.requirements) {
		return fmt.Errorf("executed %d mandatory requirements, want %d", len(seen), len(r.requirements))
	}
	actualIDs := make([]string, 0, len(seen))
	for id := range seen {
		actualIDs = append(actualIDs, id)
	}
	expectedIDs := make([]string, 0, len(r.requirements))
	for _, requirement := range r.requirements {
		expectedIDs = append(expectedIDs, requirement.ID)
	}
	if err := assertExactStringSet("mandatory case ID", actualIDs, expectedIDs); err != nil {
		return err
	}
	return nil
}

func (r *runner) runModelRequirement(req requirement, d delta) (CaseRecord, error) {
	path := d.EvidencePaths[0]
	root := path[0]
	leaf := path[len(path)-1]
	typeID := d.API + "." + root.GoType
	modelType, ok := modelTypes[typeID]
	if !ok {
		return CaseRecord{}, fmt.Errorf("no generated type registry entry for %s", typeID)
	}
	if req.CaseKind == "enum-round-trip" || req.CaseKind == "nullable-collection-roundtrip" {
		return runModelRoundTripRequirement(req, d, modelType, typeID, leaf)
	}
	fixture, expected, err := requirementFixture(req)
	if err != nil {
		return CaseRecord{}, err
	}
	input := map[string]interface{}{}
	if fixture != absentValue {
		input[leaf.JSONName] = fixture
	}
	data, err := json.Marshal(input)
	if err != nil {
		return CaseRecord{}, err
	}
	value := reflect.New(modelType)
	if err := json.Unmarshal(data, value.Interface()); err != nil {
		return CaseRecord{}, fmt.Errorf("decode exact generated model: %w", err)
	}
	field := value.Elem().FieldByName(leaf.GoField)
	if !field.IsValid() {
		return CaseRecord{}, fmt.Errorf("generated field %s missing from %s", leaf.GoField, typeID)
	}
	observed := observeValue(field)
	if err := assertModelState(req.CaseKind, observed, expected); err != nil {
		return CaseRecord{}, err
	}
	encoded, err := json.Marshal(value.Interface())
	if err != nil {
		return CaseRecord{}, fmt.Errorf("encode exact generated model: %w", err)
	}
	var encodedObject map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &encodedObject); err != nil {
		return CaseRecord{}, err
	}
	encodedRaw, present := encodedObject[leaf.JSONName]
	roundTrip := reflect.New(modelType)
	if err := json.Unmarshal(encoded, roundTrip.Interface()); err != nil {
		return CaseRecord{}, fmt.Errorf("round trip exact generated model: %w", err)
	}
	roundObserved := observeValue(roundTrip.Elem().FieldByName(leaf.GoField))
	switch req.Family {
	case "unconstrained-primitive-enum":
		if !present || !jsonEquivalent(encodedRaw, expected) {
			return CaseRecord{}, fmt.Errorf("enum wire value was not preserved: encoded=%s expected=%s", encodedRaw, expected)
		}
		if !reflect.DeepEqual(observed, roundObserved) {
			return CaseRecord{}, fmt.Errorf("enum round trip changed value: before=%v after=%v", observed, roundObserved)
		}
	case "nullable-collection-collapse":
		wantPresent := req.CaseKind == "nullable-collection-empty" ||
			req.CaseKind == "nullable-collection-populated"
		if present != wantPresent {
			return CaseRecord{}, fmt.Errorf(
				"nullable collection omission mismatch for %s: present=%t want=%t",
				req.CaseKind, present, wantPresent,
			)
		}
	}
	return CaseRecord{
		ID:             req.ID,
		Kind:           "mandatory-semantic",
		Family:         req.Family,
		Behavior:       req.CaseKind,
		RequirementID:  req.ID,
		DeltaID:        req.DeltaID,
		API:            d.API,
		SchemaIdentity: req.SchemaIdentity,
		GeneratedType:  typeID,
		GeneratedField: leaf.GoField,
		Fixture:        json.RawMessage(req.Input),
		Assertions:     []string{"exact generated declaration decoded", "field representation observed", "wire value encoded", "generated model round trip executed"},
		Status:         "pass",
		Observation: map[string]interface{}{
			"decoded":           observed,
			"encoded_present":   present,
			"encoded_value":     json.RawMessage(encodedRaw),
			"round_trip":        roundObserved,
			"encoded_full_json": string(encoded),
		},
	}, nil
}

func runModelRoundTripRequirement(
	req requirement,
	d delta,
	modelType reflect.Type,
	typeID string,
	leaf evidence,
) (CaseRecord, error) {
	fixtures := []struct {
		name    string
		present bool
		value   interface{}
	}{
		{name: "absent", present: false},
	}
	if req.CaseKind == "enum-round-trip" {
		var input struct {
			Known   []interface{} `json:"known_values"`
			Unknown interface{}   `json:"unknown_sentinel"`
		}
		if err := json.Unmarshal(req.Input, &input); err != nil {
			return CaseRecord{}, err
		}
		fixtures = fixtures[:0]
		for index, value := range input.Known {
			fixtures = append(fixtures, struct {
				name    string
				present bool
				value   interface{}
			}{name: fmt.Sprintf("known-%03d", index+1), present: true, value: value})
		}
		fixtures = append(fixtures, struct {
			name    string
			present bool
			value   interface{}
		}{name: "unknown", present: true, value: input.Unknown})
	} else {
		fixtures = append(fixtures,
			struct {
				name    string
				present bool
				value   interface{}
			}{name: "null", present: true, value: nil},
			struct {
				name    string
				present bool
				value   interface{}
			}{name: "empty", present: true, value: []interface{}{}},
			struct {
				name    string
				present bool
				value   interface{}
			}{name: "populated", present: true, value: []interface{}{map[string]interface{}{"sentinel": "value"}}},
		)
	}
	observations := make([]map[string]interface{}, 0, len(fixtures))
	for _, fixture := range fixtures {
		object := map[string]interface{}{}
		if fixture.present {
			object[leaf.JSONName] = fixture.value
		}
		data, err := json.Marshal(object)
		if err != nil {
			return CaseRecord{}, err
		}
		value := reflect.New(modelType)
		if err := json.Unmarshal(data, value.Interface()); err != nil {
			return CaseRecord{}, err
		}
		before := observeValue(value.Elem().FieldByName(leaf.GoField))
		encoded, err := json.Marshal(value.Interface())
		if err != nil {
			return CaseRecord{}, err
		}
		roundTrip := reflect.New(modelType)
		if err := json.Unmarshal(encoded, roundTrip.Interface()); err != nil {
			return CaseRecord{}, err
		}
		after := observeValue(roundTrip.Elem().FieldByName(leaf.GoField))
		if !reflect.DeepEqual(before, after) {
			return CaseRecord{}, fmt.Errorf("%s round trip changed %s: before=%v after=%v", req.ID, fixture.name, before, after)
		}
		var encodedObject map[string]json.RawMessage
		if err := json.Unmarshal(encoded, &encodedObject); err != nil {
			return CaseRecord{}, err
		}
		if req.CaseKind == "enum-round-trip" && !jsonEquivalent(encodedObject[leaf.JSONName], mustJSON(fixture.value)) {
			return CaseRecord{}, fmt.Errorf("%s enum round trip changed %s", req.ID, fixture.name)
		}
		observations = append(observations, map[string]interface{}{
			"state": fixture.name, "decoded": before, "encoded_full_json": string(encoded), "round_trip": after,
		})
	}
	return CaseRecord{
		ID: req.ID, Kind: "mandatory-semantic", Family: req.Family, Behavior: req.CaseKind,
		RequirementID: req.ID, DeltaID: req.DeltaID, API: d.API, SchemaIdentity: req.SchemaIdentity,
		GeneratedType: typeID, GeneratedField: leaf.GoField, Fixture: req.Input,
		Assertions: []string{"every declared round-trip state decoded", "every state encoded", "every state decoded again", "representation remained exact"},
		Status:     "pass", Observation: observations,
	}, nil
}

func mustJSON(value interface{}) []byte {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return data
}

var absentValue = &struct{}{}

func requirementFixture(req requirement) (interface{}, json.RawMessage, error) {
	switch req.CaseKind {
	case "nullable-collection-absent":
		return absentValue, json.RawMessage("null"), nil
	case "nullable-collection-roundtrip":
		return nil, json.RawMessage("null"), nil
	case "enum-round-trip":
		var input struct {
			Known   []json.RawMessage `json:"known_values"`
			Unknown json.RawMessage   `json:"unknown_sentinel"`
		}
		if err := json.Unmarshal(req.Input, &input); err != nil {
			return nil, nil, err
		}
		if len(input.Known) == 0 {
			return nil, nil, errors.New("round-trip requirement has no known values")
		}
		var fixture interface{}
		if err := json.Unmarshal(input.Unknown, &fixture); err != nil {
			return nil, nil, err
		}
		return fixture, input.Unknown, nil
	default:
		var fixture interface{}
		if err := json.Unmarshal(req.Input, &fixture); err != nil {
			return nil, nil, err
		}
		return fixture, req.Input, nil
	}
}

func observeValue(v reflect.Value) interface{} {
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return map[string]interface{}{"nil": true}
		}
		return map[string]interface{}{"nil": false, "value": observeValue(v.Elem())}
	}
	if v.Kind() == reflect.Slice {
		return map[string]interface{}{"nil": v.IsNil(), "length": v.Len()}
	}
	return v.Interface()
}

func assertModelState(kind string, observed interface{}, expected json.RawMessage) error {
	switch kind {
	case "nullable-collection-absent", "nullable-collection-null", "nullable-collection-roundtrip":
		if !reflect.DeepEqual(observed, map[string]interface{}{"nil": true, "length": 0}) {
			return fmt.Errorf("expected nil collection, observed %v", observed)
		}
	case "nullable-collection-empty":
		if !reflect.DeepEqual(observed, map[string]interface{}{"nil": false, "length": 0}) {
			return fmt.Errorf("expected non-nil empty collection, observed %v", observed)
		}
	case "nullable-collection-populated":
		m, ok := observed.(map[string]interface{})
		if !ok || m["nil"] != false || m["length"] != 1 {
			return fmt.Errorf("expected populated collection, observed %v", observed)
		}
	default:
		actual, err := json.Marshal(unwrapObserved(observed))
		if err != nil {
			return err
		}
		if !jsonEquivalent(actual, expected) {
			return fmt.Errorf("decoded value mismatch: got %s want %s", actual, expected)
		}
	}
	return nil
}

func unwrapObserved(v interface{}) interface{} {
	if m, ok := v.(map[string]interface{}); ok {
		if nilValue, exists := m["nil"]; exists && nilValue == false {
			return unwrapObserved(m["value"])
		}
	}
	return v
}

func jsonEquivalent(left, right []byte) bool {
	var a, b interface{}
	return json.Unmarshal(left, &a) == nil && json.Unmarshal(right, &b) == nil && reflect.DeepEqual(a, b)
}

func (r *runner) runInlineRequirement(req requirement, d delta) (CaseRecord, error) {
	op, param, err := r.inlineOperation(d)
	if err != nil {
		return CaseRecord{}, err
	}
	fixtures := []interface{}{}
	if req.CaseKind == "enum-round-trip" {
		var input struct {
			Known   []interface{} `json:"known_values"`
			Unknown interface{}   `json:"unknown_sentinel"`
		}
		if err := json.Unmarshal(req.Input, &input); err != nil {
			return CaseRecord{}, err
		}
		fixtures = append(fixtures, input.Known...)
		fixtures = append(fixtures, input.Unknown)
	} else {
		var fixture interface{}
		if err := json.Unmarshal(req.Input, &fixture); err != nil {
			return CaseRecord{}, err
		}
		fixtures = append(fixtures, fixture)
	}
	observations := make([]capture, 0, len(fixtures))
	for _, fixture := range fixtures {
		c, rawHeaders, _, err := executeOperation(op, param, fixture, responseFixture{
			Status:      http.StatusBadRequest,
			ContentType: "application/json",
			Body:        []byte(`{"code":"wire_fixture"}`),
		})
		if err != nil {
			return CaseRecord{}, err
		}
		if err := r.assertSpecLiteral(op, c); err != nil {
			return CaseRecord{}, err
		}
		if err := assertCapturedParameter(op.Path, c, rawHeaders, param, fixture); err != nil {
			return CaseRecord{}, err
		}
		observations = append(observations, c)
	}
	return CaseRecord{
		ID:              req.ID,
		Kind:            "mandatory-semantic",
		Family:          req.Family,
		Behavior:        req.CaseKind,
		RequirementID:   req.ID,
		DeltaID:         req.DeltaID,
		API:             d.API,
		OperationID:     op.OperationID,
		SchemaIdentity:  req.SchemaIdentity,
		GeneratedMethod: op.Service + "." + op.BuilderMethod,
		GeneratedType:   d.GeneratedType,
		GeneratedField:  d.EvidencePaths[0][0].GoField,
		Fixture:         json.RawMessage(req.Input),
		Assertions:      []string{"actual generated request builder executed", "literal method and path captured", "parameter wire value preserved", "error response body replayed"},
		Status:          "pass",
		Observation:     observations,
	}, nil
}

func (r *runner) assertSpecLiteral(op operation, c capture) error {
	literal, ok := r.specLiterals[op.API+"."+op.OperationID]
	if !ok {
		return fmt.Errorf("independent specification literal missing for %s.%s", op.API, op.OperationID)
	}
	if c.Method != literal.Method || literal.Path != literalPathShape(literal.Path, c.Path) {
		return fmt.Errorf(
			"independent specification mismatch for %s: got %s %s want %s %s",
			op.OperationID, c.Method, c.Path, literal.Method, literal.Path,
		)
	}
	return nil
}

func (r *runner) inlineOperation(d delta) (operation, parameter, error) {
	detail := d.EvidencePaths[0][0].Detail
	for _, op := range r.operations {
		if op.API != d.API || op.OperationID != detail {
			continue
		}
		for _, p := range op.Parameters {
			if p.Schema == d.SchemaIdentity || strings.TrimSuffix(d.SchemaIdentity, "/items") == p.Schema {
				return op, p, nil
			}
		}
	}
	return operation{}, parameter{}, fmt.Errorf("no generated operation parameter mapping for %s", d.SchemaIdentity)
}

func executeOperation(op operation, target parameter, fixture interface{}, response responseFixture) (capture, http.Header, []reflect.Value, error) {
	return executeOperationInternal(op, target, fixture, nil, response)
}

func executeOperationWithBody(op operation, bodyJSON []byte, response responseFixture) (capture, []reflect.Value, error) {
	c, _, results, err := executeOperationInternal(op, parameter{}, nil, bodyJSON, response)
	return c, results, err
}

func executeOperationInternal(
	op operation,
	target parameter,
	fixture interface{},
	bodyJSON []byte,
	response responseFixture,
) (capture, http.Header, []reflect.Value, error) {
	c := capture{}
	transport := &scriptedTransport{fixture: response, capture: &c}
	httpClient := &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("redirects disabled by Wire")
		},
	}
	var client reflect.Value
	var ctx context.Context
	if op.API == "trading" {
		cfg := trading.NewConfiguration()
		cfg.HTTPClient = httpClient
		cfg.Servers = trading.ServerConfigurations{{URL: "https://wire.invalid"}}
		client = reflect.ValueOf(trading.NewAPIClient(cfg))
		ctx = context.WithValue(context.Background(), trading.ContextAPIKeys, map[string]trading.APIKey{
			"API_Key":    {Key: "wire-nonproduction-key"},
			"API_Secret": {Key: "wire-nonproduction-secret"},
		})
	} else {
		cfg := marketdata.NewConfiguration()
		cfg.HTTPClient = httpClient
		cfg.Servers = marketdata.ServerConfigurations{{URL: "https://wire.invalid"}}
		for key := range cfg.OperationServers {
			cfg.OperationServers[key] = marketdata.ServerConfigurations{{URL: "https://wire.invalid"}}
		}
		client = reflect.ValueOf(marketdata.NewAPIClient(cfg))
		ctx = context.WithValue(context.Background(), marketdata.ContextAPIKeys, map[string]marketdata.APIKey{
			"apiKey":    {Key: "wire-nonproduction-key"},
			"apiSecret": {Key: "wire-nonproduction-secret"},
		})
	}
	serviceField := strings.TrimSuffix(op.Service, "Service")
	service := client.Elem().FieldByName(serviceField)
	if !service.IsValid() {
		return c, nil, nil, fmt.Errorf("generated service field %s missing", serviceField)
	}
	builder := service.MethodByName(op.BuilderMethod)
	if !builder.IsValid() {
		return c, nil, nil, fmt.Errorf("generated builder %s.%s missing", op.Service, op.BuilderMethod)
	}
	builderNames, err := builderParameterNames(op, builder.Type())
	if err != nil {
		return c, nil, nil, err
	}
	args := []reflect.Value{reflect.ValueOf(ctx)}
	matchedBuilderTarget := false
	for i, name := range builderNames {
		argType := builder.Type().In(i + 1)
		value := placeholderValue(argType)
		if target.BindingType == "builder-parameter" && name == target.Name {
			if !compatibleFixture(argType, fixture) {
				return c, nil, nil, fmt.Errorf("incompatible fixture %T for builder parameter %s (%s)", fixture, target.Name, argType)
			}
			value = fixtureValue(argType, fixture)
			matchedBuilderTarget = true
		}
		args = append(args, value)
	}
	if target.BindingType == "builder-parameter" && !matchedBuilderTarget {
		return c, nil, nil, fmt.Errorf("builder parameter %q missing on %s.%s", target.Name, op.Service, op.BuilderMethod)
	}
	requestValues := builder.Call(args)
	if len(requestValues) != 1 {
		return c, nil, nil, fmt.Errorf("builder returned %d values", len(requestValues))
	}
	request := requestValues[0]
	for _, required := range op.Parameters {
		if !required.Required || required.BindingType == "builder-parameter" || required.PublicBinding == "" {
			continue
		}
		setter := request.MethodByName(required.PublicBinding)
		if !setter.IsValid() || setter.Type().NumIn() != 1 {
			return c, nil, nil, fmt.Errorf("required setter %s missing on %s", required.PublicBinding, request.Type())
		}
		value := placeholderValue(setter.Type().In(0))
		if required.Name == target.Name {
			value = fixtureValue(setter.Type().In(0), fixture)
		}
		request = setter.Call([]reflect.Value{value})[0]
	}
	if target.BindingType != "builder-parameter" && target.PublicBinding != "" && !target.Required {
		setter := request.MethodByName(target.PublicBinding)
		if !setter.IsValid() {
			return c, nil, nil, fmt.Errorf("setter %s missing on %s", target.PublicBinding, request.Type())
		}
		if setter.Type().NumIn() != 1 {
			return c, nil, nil, fmt.Errorf("setter %s has %d inputs", target.PublicBinding, setter.Type().NumIn())
		}
		request = setter.Call([]reflect.Value{fixtureValue(setter.Type().In(0), fixture)})[0]
	}
	if bodyJSON == nil && len(op.Bodies) == 1 && op.Bodies[0].Required {
		setter := request.MethodByName(op.Bodies[0].PublicBinding)
		if !setter.IsValid() || setter.Type().NumIn() != 1 {
			return c, nil, nil, fmt.Errorf("required request body setter %s missing", op.Bodies[0].PublicBinding)
		}
		request = setter.Call([]reflect.Value{placeholderValue(setter.Type().In(0))})[0]
	}
	if bodyJSON != nil {
		if len(op.Bodies) != 1 || op.Bodies[0].PublicBinding == "" {
			return c, nil, nil, fmt.Errorf("operation %s has %d usable request bodies", op.OperationID, len(op.Bodies))
		}
		setter := request.MethodByName(op.Bodies[0].PublicBinding)
		if !setter.IsValid() || setter.Type().NumIn() != 1 {
			return c, nil, nil, fmt.Errorf("request body setter %s missing", op.Bodies[0].PublicBinding)
		}
		argumentType := setter.Type().In(0)
		var argument reflect.Value
		if argumentType.Kind() == reflect.Pointer {
			argument = reflect.New(argumentType.Elem())
			if err := json.Unmarshal(bodyJSON, argument.Interface()); err != nil {
				return c, nil, nil, err
			}
		} else {
			pointer := reflect.New(argumentType)
			if err := json.Unmarshal(bodyJSON, pointer.Interface()); err != nil {
				return c, nil, nil, err
			}
			argument = pointer.Elem()
		}
		request = setter.Call([]reflect.Value{argument})[0]
	}
	execute := request.MethodByName("Execute")
	if !execute.IsValid() {
		return c, nil, nil, fmt.Errorf("execute method missing on %s", request.Type())
	}
	results := execute.Call(nil)
	return c, transport.rawHeaders, results, nil
}

func genericBody(err error) ([]byte, bool) {
	type bodyError interface {
		Body() []byte
	}
	value, ok := err.(bodyError)
	if !ok {
		return nil, false
	}
	return value.Body(), true
}

func marshalGeneratedResult(results []reflect.Value) ([]byte, error) {
	responseType := reflect.TypeOf((*http.Response)(nil))
	errorType := reflect.TypeOf((*error)(nil)).Elem()
	for _, result := range results {
		if result.Type() == responseType || result.Type().Implements(errorType) {
			continue
		}
		return json.Marshal(result.Interface())
	}
	return nil, errors.New("generated operation returned no typed result")
}

func compatibleFixture(t reflect.Type, fixture interface{}) bool {
	switch fixture.(type) {
	case string:
		return t.Kind() == reflect.String
	case float64:
		return t.Kind() >= reflect.Int && t.Kind() <= reflect.Int64
	case []interface{}:
		return t.Kind() == reflect.Slice
	}
	return false
}

func fixtureValue(t reflect.Type, fixture interface{}) reflect.Value {
	if t.Kind() == reflect.Slice {
		items, ok := fixture.([]interface{})
		if !ok {
			items = []interface{}{fixture}
		}
		value := reflect.MakeSlice(t, 0, len(items))
		for _, item := range items {
			value = reflect.Append(value, fixtureValue(t.Elem(), item))
		}
		return value
	}
	value := reflect.New(t).Elem()
	switch t.Kind() {
	case reflect.String:
		value.SetString(fmt.Sprint(fixture))
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		number, _ := fixture.(float64)
		value.SetInt(int64(number))
	default:
		return placeholderValue(t)
	}
	return value
}

func placeholderValue(t reflect.Type) reflect.Value {
	switch t.Kind() {
	case reflect.String:
		return reflect.ValueOf("wire-fixture").Convert(t)
	case reflect.Bool:
		return reflect.ValueOf(false).Convert(t)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v := reflect.New(t).Elem()
		v.SetInt(1)
		return v
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v := reflect.New(t).Elem()
		v.SetUint(1)
		return v
	case reflect.Pointer:
		v := reflect.New(t.Elem())
		v.Elem().Set(placeholderValue(t.Elem()))
		return v
	case reflect.Slice:
		return reflect.MakeSlice(t, 0, 0)
	default:
		return reflect.New(t).Elem()
	}
}

func builderParameterNames(op operation, builderType reflect.Type) ([]string, error) {
	if builderType.NumOut() != 1 || builderType.Out(0).Kind() != reflect.Struct {
		return nil, fmt.Errorf("builder %s.%s returned unexpected type %s", op.Service, op.BuilderMethod, builderType)
	}
	byField := map[string]string{}
	for _, p := range op.Parameters {
		if p.BindingType != "builder-parameter" {
			continue
		}
		if p.RequestField == "" {
			return nil, fmt.Errorf("builder parameter %q on %s.%s lacks request_field", p.Name, op.Service, op.BuilderMethod)
		}
		if _, exists := byField[p.RequestField]; exists {
			return nil, fmt.Errorf("duplicate builder parameter request_field %q on %s.%s", p.RequestField, op.Service, op.BuilderMethod)
		}
		byField[p.RequestField] = p.Name
	}
	reqType := builderType.Out(0)
	names := make([]string, 0, len(byField))
	for i := 0; i < reqType.NumField(); i++ {
		if name, ok := byField[reqType.Field(i).Name]; ok {
			names = append(names, name)
		}
	}
	if len(names) != len(byField) || 1+len(names) != builderType.NumIn() {
		return nil, fmt.Errorf(
			"builder %s.%s positional parameter mismatch: inputs=%d mapped=%d declared=%d",
			op.Service, op.BuilderMethod, builderType.NumIn(), len(names), len(byField),
		)
	}
	return names, nil
}

func assertCapturedParameter(specPath string, c capture, rawHeaders http.Header, p parameter, fixture interface{}) error {
	want := fixtureStrings(fixture)
	switch p.In {
	case "query":
		values, err := url.ParseQuery(c.RawQuery)
		if err != nil {
			return err
		}
		got := values[p.Name]
		if p.GeneratedCollectionFormat == "csv" && len(want) > 1 {
			want = []string{strings.Join(want, ",")}
		}
		if !reflect.DeepEqual(got, want) {
			return fmt.Errorf("query %s mismatch: got %v want %v in %s", p.Name, got, want, c.RawQuery)
		}
	case "header":
		if got := rawHeaders.Values(p.Name); !reflect.DeepEqual(got, want) {
			return fmt.Errorf("header %s mismatch: got %v want %v", p.Name, got, want)
		}
	case "path":
		if len(want) == 0 {
			return fmt.Errorf("path parameter %s has empty expected value", p.Name)
		}
		specParts := strings.Split(specPath, "/")
		actualParts := strings.Split(c.Path, "/")
		if len(specParts) != len(actualParts) {
			return fmt.Errorf("path %q segment count %d does not match spec %q (%d)", c.Path, len(actualParts), specPath, len(specParts))
		}
		segIdx := slices.Index(specParts, "{"+p.Name+"}")
		if segIdx < 0 {
			return fmt.Errorf("spec path %q does not contain placeholder {%s}", specPath, p.Name)
		}
		wantEscaped := url.PathEscape(strings.Join(want, ","))
		if actualParts[segIdx] != wantEscaped {
			return fmt.Errorf("path %s segment mismatch: got %q want %q in %q", p.Name, actualParts[segIdx], wantEscaped, c.Path)
		}
	default:
		return fmt.Errorf("unsupported parameter location %s", p.In)
	}
	return nil
}

func fixtureStrings(fixture interface{}) []string {
	if values, ok := fixture.([]interface{}); ok {
		result := make([]string, 0, len(values))
		for _, value := range values {
			result = append(result, fmt.Sprint(value))
		}
		return result
	}
	return []string{fmt.Sprint(fixture)}
}

func canonicalJSON(value interface{}) ([]byte, error) {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func sortedCounts(cases []CaseRecord, key func(CaseRecord) string) map[string]int {
	result := map[string]int{}
	for _, c := range cases {
		value := key(c)
		if value != "" {
			result[value]++
		}
	}
	return result
}

func findHTTPResponse(results []reflect.Value) *http.Response {
	responseType := reflect.TypeOf((*http.Response)(nil))
	for _, result := range results {
		if result.Type() == responseType && !result.IsNil() {
			response, _ := result.Interface().(*http.Response)
			return response
		}
	}
	return nil
}

func findError(results []reflect.Value) error {
	errorType := reflect.TypeOf((*error)(nil)).Elem()
	for _, result := range results {
		if result.Type().Implements(errorType) && !result.IsNil() {
			err, _ := result.Interface().(error)
			return err
		}
	}
	return nil
}

func sortedOperations(operations []operation) []operation {
	result := append([]operation(nil), operations...)
	sort.Slice(result, func(i, j int) bool {
		left := result[i].API + "\x00" + result[i].OperationID
		right := result[j].API + "\x00" + result[j].OperationID
		return left < right
	})
	return result
}
