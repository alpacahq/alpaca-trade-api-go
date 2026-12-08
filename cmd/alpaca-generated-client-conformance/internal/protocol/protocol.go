// Package protocol defines the frozen generated-conformance wire protocol.
package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
)

// API identifies the Alpaca API targeted by CLI flags and wire-protocol
// envelopes. Valid values are APITrading ("trading") and APIData ("data").
type API string

// OperationID is an exact OpenAPI operationId from the pinned Trading or Market
// Data specification (for example, "getAccount" or "Logos").
type OperationID string

// AuthAlternative selects an authentication scheme in case inputs. Valid
// non-empty values are AuthAlternativeAPIKey ("api-key") and
// AuthAlternativeBasic ("basic"); an omitted field defaults to API-key auth.
type AuthAlternative string

const (
	Version                               = "stage2.generated-conformance.v1"
	APITrading            API             = "trading"
	APIData               API             = "data"
	AuthAlternativeAPIKey AuthAlternative = "api-key"
	AuthAlternativeBasic  AuthAlternative = "basic"
	ExitSuccess                           = 0
	ExitInvalid                           = 2
	ExitUnknown                           = 3
	ExitInfra                             = 4
	MaxInputSize                          = 1 << 20
)

var (
	validAPIs             = []API{APITrading, APIData}
	validAuthAlternatives = []AuthAlternative{AuthAlternativeAPIKey, AuthAlternativeBasic}
)

// IsValid reports whether a is a recognized wire-protocol API identifier.
func (a API) IsValid() bool {
	return slices.Contains(validAPIs, a)
}

// GeneratedPackage returns the generated Go package name corresponding to a.
func (a API) GeneratedPackage() string {
	switch a {
	case APITrading:
		return "trading"
	case APIData:
		return "marketdata"
	default:
		return ""
	}
}

// IsValid reports whether a is a recognized non-empty auth_alternative value.
func (a AuthAlternative) IsValid() bool {
	return slices.Contains(validAuthAlternatives, a)
}

type caseMetadata struct {
	OperationID     OperationID `json:"operationId"`
	SpecVersion     string      `json:"spec_version,omitempty"`
	EndpointVersion string      `json:"endpoint_version,omitempty"`
	Method          string      `json:"method,omitempty"`
	Path            string      `json:"path,omitempty"`
}

type casePayload struct {
	Input           Input           `json:"input"`
	ExpectRequest   json.RawMessage `json:"expect_request,omitempty"`
	MockResponse    json.RawMessage `json:"mock_response,omitempty"`
	ExpectParsed    json.RawMessage `json:"expect_parsed,omitempty"`
	AuthAlternative AuthAlternative `json:"auth_alternative,omitempty"`
}

type CaseInput struct {
	caseMetadata
	casePayload
}

type Manifest struct {
	caseMetadata
	Cases                []ManifestCase `json:"cases"`
	ResponseContentTypes []string       `json:"response_content_types,omitempty"`
}

type ManifestCase struct {
	ID   string `json:"id,omitempty"`
	Kind string `json:"kind,omitempty"`
	casePayload
}

type Input struct {
	Path   map[string]json.RawMessage `json:"path,omitempty"`
	Query  map[string]json.RawMessage `json:"query,omitempty"`
	Header map[string]json.RawMessage `json:"header,omitempty"`
	Body   json.RawMessage            `json:"body,omitempty"`
}

type GeneratedMethod struct {
	Package string `json:"package"`
	Service string `json:"service"`
	Builder string `json:"builder"`
	Execute string `json:"execute"`
}

type OperationRecord struct {
	OperationID OperationID     `json:"operationId"`
	Applicable  bool            `json:"applicable"`
	Generated   GeneratedMethod `json:"generated_method"`
	SDKMethod   string          `json:"sdk_method"`
	Reason      string          `json:"reason,omitempty"`
	DecisionID  string          `json:"decision_id,omitempty"`
}

type OperationList struct {
	ProtocolVersion string            `json:"protocol_version"`
	Type            string            `json:"type"`
	API             API               `json:"api"`
	RegistrySHA256  string            `json:"registry_sha256"`
	InventorySHA256 string            `json:"inventory_sha256"`
	Operations      []OperationRecord `json:"operations"`
}

type GeneratedError struct {
	Kind        string          `json:"kind"`
	Message     string          `json:"message"`
	StatusCode  int             `json:"status_code,omitempty"`
	Status      string          `json:"status,omitempty"`
	ContentType string          `json:"content_type,omitempty"`
	Body        json.RawMessage `json:"body,omitempty"`
	BodyText    string          `json:"body_text,omitempty"`
	Model       json.RawMessage `json:"model,omitempty"`
}

type NotApplicable struct {
	DecisionID string `json:"decision_id"`
	Reason     string `json:"reason"`
}

type BinaryResult struct {
	Encoding string `json:"encoding"`
	Data     string `json:"data"`
}

type ExecutionResult struct {
	ProtocolVersion  string            `json:"protocol_version"`
	Type             string            `json:"type"`
	API              API               `json:"api"`
	OperationID      OperationID       `json:"operationId"`
	SpecVersion      string            `json:"spec_version,omitempty"`
	EndpointVersion  string            `json:"endpoint_version,omitempty"`
	Invoked          bool              `json:"invoked"`
	SDKMethod        string            `json:"sdk_method"`
	Generated        GeneratedMethod   `json:"generated_method"`
	Parsed           json.RawMessage   `json:"parsed"`
	Error            *string           `json:"error"`
	GeneratedError   *GeneratedError   `json:"generated_error,omitempty"`
	NotApplicable    *NotApplicable    `json:"not_applicable,omitempty"`
	ResponseMetadata *ResponseMetadata `json:"response_metadata,omitempty"`
}

type ResponseMetadata struct {
	StatusCode int                 `json:"status_code"`
	Status     string              `json:"status"`
	Headers    map[string][]string `json:"headers"`
}

type Diagnostic struct {
	ProtocolVersion string      `json:"protocol_version"`
	Type            string      `json:"type"`
	API             API         `json:"api,omitempty"`
	OperationID     OperationID `json:"operationId,omitempty"`
	Code            string      `json:"code"`
	Message         string      `json:"message"`
	ExitCode        int         `json:"exit_code"`
}

func DecodeCase(r io.Reader) (CaseInput, error) {
	raw, err := io.ReadAll(io.LimitReader(r, MaxInputSize+1))
	if err != nil {
		return CaseInput{}, fmt.Errorf("read case JSON: %w", err)
	}
	if len(raw) > MaxInputSize {
		return CaseInput{}, fmt.Errorf("case JSON exceeds %d bytes", MaxInputSize)
	}
	if err := validateCaseSchema(raw); err != nil {
		return CaseInput{}, fmt.Errorf("contract-input JSON Schema: %w", err)
	}

	var probe map[string]json.RawMessage
	if err := decodeStrict(raw, &probe); err != nil {
		return CaseInput{}, fmt.Errorf("decode case probe: %w", err)
	}
	if _, ok := probe["cases"]; !ok {
		var direct CaseInput
		if err := decodeStrict(raw, &direct); err != nil {
			return CaseInput{}, fmt.Errorf("decode case: %w", err)
		}
		if direct.OperationID == "" {
			return CaseInput{}, errors.New("operationId is required")
		}
		return direct, nil
	}

	var manifest Manifest
	if err := decodeStrict(raw, &manifest); err != nil {
		return CaseInput{}, fmt.Errorf("decode manifest: %w", err)
	}
	if manifest.OperationID == "" {
		return CaseInput{}, errors.New("operationId is required")
	}
	if len(manifest.Cases) != 1 {
		return CaseInput{}, fmt.Errorf("manifest must contain exactly one case, got %d", len(manifest.Cases))
	}
	return CaseInput{
		caseMetadata: manifest.caseMetadata,
		casePayload:  manifest.Cases[0].casePayload,
	}, nil
}

func validateCaseSchema(raw []byte) error {
	if err := rejectDuplicateObjectKeys(raw); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var document any
	if err := decoder.Decode(&document); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("trailing JSON value")
		}
		return err
	}
	object, ok := document.(map[string]any)
	if !ok {
		return errors.New("case input must be an object")
	}
	if _, manifest := object["cases"]; manifest {
		return validateManifestObject(object)
	}
	return validateDirectCaseObject(object)
}

func validateDirectCaseObject(object map[string]any) error {
	if err := rejectUnknown(
		object,
		"case",
		"operationId", "spec_version", "endpoint_version", "method", "path",
		"input", "expect_request", "mock_response", "expect_parsed",
		"auth_alternative",
	); err != nil {
		return err
	}
	if err := validateHeaderFields(object); err != nil {
		return err
	}
	return validatePayloadFields(object, "input")
}

func validateManifestObject(object map[string]any) error {
	if err := rejectUnknown(
		object,
		"manifest",
		"operationId", "spec_version", "endpoint_version", "method", "path",
		"cases", "response_content_types",
	); err != nil {
		return err
	}
	if err := validateHeaderFields(object); err != nil {
		return err
	}
	cases, casesOK := object["cases"].([]any)
	if !casesOK {
		return errors.New("cases must be an array")
	}
	if len(cases) != 1 {
		return fmt.Errorf("cases must contain exactly one item, got %d", len(cases))
	}
	body, bodyOK := cases[0].(map[string]any)
	if !bodyOK {
		return errors.New("cases[0] must be an object")
	}
	if err := validateManifestCase(body); err != nil {
		return err
	}
	return validateResponseContentTypes(object)
}

func validateManifestCase(body map[string]any) error {
	if err := rejectUnknown(
		body,
		"case body",
		"id", "kind", "input", "expect_request", "mock_response", "expect_parsed",
		"auth_alternative",
	); err != nil {
		return err
	}
	for _, field := range []string{"id", "kind"} {
		if err := optionalString(body, field); err != nil {
			return err
		}
	}
	return validatePayloadFields(body, "cases[0].input")
}

func validateHeaderFields(object map[string]any) error {
	if err := requireOperationID(object); err != nil {
		return err
	}
	return validateIdentityStrings(object)
}

func validatePayloadFields(object map[string]any, inputLabel string) error {
	input, ok := object["input"]
	if !ok {
		return fmt.Errorf("%s is required", inputLabel)
	}
	if err := validateInputObject(input); err != nil {
		return fmt.Errorf("%s: %w", inputLabel, err)
	}
	return validateAuthAlternative(object)
}

func validateResponseContentTypes(object map[string]any) error {
	if value, present := object["response_content_types"]; present {
		items, itemsOK := value.([]any)
		if !itemsOK {
			return errors.New("response_content_types must be an array")
		}
		for index, item := range items {
			if _, stringOK := item.(string); !stringOK {
				return fmt.Errorf("response_content_types[%d] must be a string", index)
			}
		}
	}
	return nil
}

func requireOperationID(object map[string]any) error {
	value, ok := object["operationId"].(string)
	if !ok || value == "" {
		return errors.New("operationId must be a non-empty string")
	}
	return nil
}

func validateIdentityStrings(object map[string]any) error {
	for _, field := range []string{"spec_version", "endpoint_version", "method", "path"} {
		if err := optionalString(object, field); err != nil {
			return err
		}
	}
	return nil
}

func optionalString(object map[string]any, field string) error {
	if value, present := object[field]; present {
		if _, ok := value.(string); !ok {
			return fmt.Errorf("%s must be a string", field)
		}
	}
	return nil
}

func validateAuthAlternative(object map[string]any) error {
	value, present := object["auth_alternative"]
	if !present {
		return nil
	}
	alternative, ok := value.(string)
	if !ok || !AuthAlternative(alternative).IsValid() {
		return errors.New("auth_alternative must be api-key or basic")
	}
	return nil
}

func validateInputObject(value any) error {
	object, ok := value.(map[string]any)
	if !ok {
		return errors.New("must be an object")
	}
	if err := rejectUnknown(object, "input", "path", "query", "header", "body"); err != nil {
		return err
	}
	for _, field := range []string{"path", "query", "header"} {
		if fieldValue, present := object[field]; present {
			if _, objectOK := fieldValue.(map[string]any); !objectOK {
				return fmt.Errorf("%s must be an object", field)
			}
		}
	}
	return nil
}

func rejectDuplicateObjectKeys(raw []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := walkJSONValue(decoder); err != nil {
		return err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("trailing JSON value")
		}
		return err
	}
	return nil
}

func walkJSONValue(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delimiter, composite := token.(json.Delim)
	if !composite {
		return nil
	}
	switch delimiter {
	case '{':
		return walkJSONObject(decoder)
	case '[':
		return walkJSONArray(decoder)
	default:
		return fmt.Errorf("unexpected delimiter %q", delimiter)
	}
}

func walkJSONObject(decoder *json.Decoder) error {
	seen := map[string]struct{}{}
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			return err
		}
		key, ok := keyToken.(string)
		if !ok {
			return errors.New("object key must be a string")
		}
		if _, duplicate := seen[key]; duplicate {
			return fmt.Errorf("duplicate object key %q", key)
		}
		seen[key] = struct{}{}
		if err := walkJSONValue(decoder); err != nil {
			return err
		}
	}
	end, err := decoder.Token()
	if err != nil {
		return err
	}
	if end != json.Delim('}') {
		return errors.New("unterminated object")
	}
	return nil
}

func walkJSONArray(decoder *json.Decoder) error {
	for decoder.More() {
		if err := walkJSONValue(decoder); err != nil {
			return err
		}
	}
	end, err := decoder.Token()
	if err != nil {
		return err
	}
	if end != json.Delim(']') {
		return errors.New("unterminated array")
	}
	return nil
}

func rejectUnknown(object map[string]any, kind string, fields ...string) error {
	allowed := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		allowed[field] = struct{}{}
	}
	for field := range object {
		if _, ok := allowed[field]; !ok {
			return fmt.Errorf("%s contains unknown field %q", kind, field)
		}
	}
	return nil
}

func decodeStrict(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("trailing JSON value")
		}
		return err
	}
	return nil
}
