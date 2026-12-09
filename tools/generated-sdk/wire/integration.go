//nolint:funlen,gocognit,goconst,lll,nestif,perfsprint // Integration plans intentionally expose literal evidence.
package wire

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"reflect"
	"slices"
	"sort"
	"strings"
)

type specDocument struct {
	OpenAPI    string                                `json:"openapi"`
	Info       json.RawMessage                       `json:"info"`
	Security   json.RawMessage                       `json:"security"`
	Servers    json.RawMessage                       `json:"servers"`
	Tags       json.RawMessage                       `json:"tags"`
	Readme     json.RawMessage                       `json:"x-readme"`
	Paths      map[string]map[string]json.RawMessage `json:"paths"`
	Components specComponents                        `json:"components"`
}

type specComponents struct {
	Examples        json.RawMessage            `json:"examples"`
	Headers         json.RawMessage            `json:"headers"`
	Parameters      json.RawMessage            `json:"parameters"`
	Responses       json.RawMessage            `json:"responses"`
	Schemas         map[string]json.RawMessage `json:"schemas"`
	SecuritySchemes json.RawMessage            `json:"securitySchemes"`
}

type integrationPlan struct {
	API             string
	Operation       operation
	Direction       string
	MediaType       string
	Status          int
	Envelope        interface{}
	TargetJSONName  string
	TargetValue     interface{}
	SpecOperationID string
	SpecSchemaPath  string
}

type reachabilityChannel struct {
	Kind           string `json:"kind"`
	Location       string `json:"location,omitempty"`
	Name           string `json:"name,omitempty"`
	Direction      string `json:"direction"`
	Status         string `json:"status,omitempty"`
	MediaType      string `json:"media_type,omitempty"`
	Schema         string `json:"schema"`
	SourceEvidence string `json:"source_evidence"`
}

type operationReachability struct {
	OperationID        string                `json:"operation_id"`
	Method             string                `json:"method"`
	Path               string                `json:"path"`
	Source             string                `json:"source"`
	ConsideredChannels []reachabilityChannel `json:"considered_channels"`
	MatchingChannels   []reachabilityChannel `json:"matching_channels"`
}

type adr6ReachabilityProof struct {
	DeltaID                   string                  `json:"delta_id"`
	SchemaIdentity            string                  `json:"schema_identity"`
	ConsideredSpec            []operationReachability `json:"considered_spec_operations"`
	ConsideredMapping         []operationReachability `json:"considered_mapping_operations"`
	SpecReachable             []string                `json:"spec_reachable_operations"`
	MappingReachable          []string                `json:"mapping_reachable_operations"`
	SpecReachableChannels     []string                `json:"spec_reachable_channels"`
	MappingReachableChannels  []string                `json:"mapping_reachable_channels"`
	ReachableChannelSetsEqual bool                    `json:"reachable_channel_sets_equal"`
	ReviewedSSEOperation      []string                `json:"reviewed_sse_operations"`
	SpecSource                string                  `json:"spec_source"`
	MappingSource             string                  `json:"mapping_source"`
}

func loadSpecDocuments(repo string) (map[string]specDocument, error) {
	result := map[string]specDocument{}
	for api, path := range map[string]string{"trading": tradingSpecPath, "market_data": marketSpecPath} {
		data, err := os.ReadFile(repo + "/" + path)
		if err != nil {
			return nil, err
		}
		var document specDocument
		if err := strictDecodeBytes("openapi-"+api, data, &document); err != nil {
			return nil, err
		}
		result[api] = document
	}
	return result, nil
}

func (r *runner) runDeltaIntegrations() error {
	deltas := make([]delta, 0, len(r.deltas))
	for _, d := range r.deltas {
		deltas = append(deltas, d)
	}
	sort.Slice(deltas, func(i, j int) bool { return deltas[i].ID < deltas[j].ID })
	for _, d := range deltas {
		record, err := r.runDeltaIntegration(d)
		if err != nil {
			return fmt.Errorf("%s operation integration: %w", d.ID, err)
		}
		r.cases = append(r.cases, record)
	}
	return nil
}

func (r *runner) runDeltaIntegration(d delta) (CaseRecord, error) {
	if strings.HasPrefix(d.SchemaIdentity, "inline:") {
		op, parameter, err := r.inlineOperation(d)
		if err != nil {
			return CaseRecord{}, err
		}
		fixture, err := rawInterface(d.UnknownSentinel)
		if err != nil {
			return CaseRecord{}, err
		}
		responseBody := []byte(`{"wire":"inline-error"}`)
		c, rawHeaders, results, err := executeOperation(op, parameter, fixture, responseFixture{
			Status: http.StatusBadRequest, ContentType: "application/problem+json", Body: responseBody,
		})
		if err != nil {
			return CaseRecord{}, err
		}
		if err := r.assertSpecLiteral(op, c); err != nil {
			return CaseRecord{}, err
		}
		if err := assertCapturedParameter(op.Path, c, rawHeaders, parameter, fixture); err != nil {
			return CaseRecord{}, err
		}
		response := findHTTPResponse(results)
		generic := findError(results)
		if response == nil || generic == nil {
			return CaseRecord{}, fmt.Errorf("operation did not return response and generated error")
		}
		defer response.Body.Close()
		body, ok := genericBody(generic)
		if !ok || !bytes.Equal(body, responseBody) {
			return CaseRecord{}, fmt.Errorf("generated error body = %q, want %q", body, responseBody)
		}
		return CaseRecord{
			ID:   "WIRE-INTEGRATION-" + strings.TrimPrefix(d.ID, "WIRE-DELTA-"),
			Kind: "delta-operation-integration", Family: d.Family, Behavior: "request-parameter",
			DeltaID: d.ID, API: d.API, OperationID: op.OperationID,
			SchemaIdentity: d.SchemaIdentity, GeneratedMethod: op.Service + "." + op.BuilderMethod,
			GeneratedType: d.GeneratedType, GeneratedField: d.EvidencePaths[0][0].GoField,
			Fixture: map[string]interface{}{
				"source": "independent pinned specification plus exact generated parameter path",
				"value":  fixture, "value_sha256": digest(mustJSON(fixture)),
				"response_status": 400, "response_body": string(responseBody),
				"response_body_sha256": digest(responseBody),
			},
			Assertions: []string{
				"actual generated operation executed", "independent spec method/path matched",
				"exact request parameter wire value matched", "returned response retained",
				"generated error type returned", "generated error raw body matched",
			},
			Status: "pass", Observation: map[string]interface{}{
				"capture": c, "error_type": errorTypeName(generic), "error_body": string(responseBody),
			},
		}, nil
	}

	plan, err := r.buildIntegrationPlan(d)
	if err != nil {
		proof, applicable, proofErr := r.qualifyADR6Reachability(d)
		if proofErr != nil {
			return CaseRecord{}, proofErr
		}
		if applicable {
			operationID := proof.SpecReachable[0]
			return CaseRecord{
				ID:   "WIRE-ADR6-" + strings.TrimPrefix(d.ID, "WIRE-DELTA-"),
				Kind: "adr6-not-applicable", Family: d.Family, Behavior: "sse-not-executed",
				DeltaID: d.ID, API: d.API, OperationID: operationID,
				SchemaIdentity: d.SchemaIdentity, GeneratedType: d.GeneratedType,
				GeneratedField: d.EvidencePaths[0][len(d.EvidencePaths[0])-1].GoField,
				Fixture: map[string]interface{}{
					"source": "independent pinned specification text/event-stream response path",
					"adr":    "ADR6", "executed_transport_calls": 0, "reachability_proof": proof,
				},
				Assertions: []string{
					"independent spec path reaches target only through text/event-stream",
					"ADR6 marks generated SSE execution not applicable", "no scripted transport call executed",
				},
				Status: "not-applicable", Observation: map[string]interface{}{
					"executed": false, "blocking_actual_operation_integration": true,
					"complete_reachability_proof": proof,
				},
			}, nil
		}
		return CaseRecord{}, err
	}
	if plan.Direction == "response" {
		return r.executeResponseIntegration(d, plan)
	}
	if plan.Direction == "error-response" {
		return r.executeErrorResponseIntegration(d, plan)
	}
	return r.executeRequestBodyIntegration(d, plan)
}

func (r *runner) qualifyADR6Reachability(d delta) (adr6ReachabilityProof, bool, error) {
	if !strings.HasPrefix(d.SchemaIdentity, "#/components/schemas/") {
		return adr6ReachabilityProof{}, false, nil
	}
	proof, err := buildADR6ReachabilityProof(d, r.specDocuments[d.API], r.operations)
	if err != nil {
		return adr6ReachabilityProof{}, false, err
	}
	if len(proof.SpecReachableChannels) == 0 && len(proof.MappingReachableChannels) == 0 {
		return proof, false, nil
	}
	if err := assertADR6UniqueReachability(proof); err != nil {
		return adr6ReachabilityProof{}, false, err
	}
	r.adr6Proofs[d.ID] = proof
	return proof, true, nil
}

type specSchemaCarrier struct {
	Ref    string          `json:"$ref"`
	Name   string          `json:"name"`
	In     string          `json:"in"`
	Schema json.RawMessage `json:"schema"`
}

type specResponseCarrier struct {
	Ref     string `json:"$ref"`
	Content map[string]struct {
		Schema json.RawMessage `json:"schema"`
	} `json:"content"`
	Headers map[string]json.RawMessage `json:"headers"`
}

type specOperationCarriers struct {
	OperationID string            `json:"operationId"`
	Parameters  []json.RawMessage `json:"parameters"`
	RequestBody struct {
		Content map[string]struct {
			Schema json.RawMessage `json:"schema"`
		} `json:"content"`
	} `json:"requestBody"`
	Responses map[string]json.RawMessage `json:"responses"`
}

func buildADR6ReachabilityProof(
	d delta,
	document specDocument,
	mappingOperations []operation,
) (adr6ReachabilityProof, error) {
	targetRef, _, err := componentTarget(d.SchemaIdentity)
	if err != nil {
		return adr6ReachabilityProof{}, err
	}
	proof := adr6ReachabilityProof{
		DeltaID: d.ID, SchemaIdentity: d.SchemaIdentity,
		ReviewedSSEOperation: []string{"SubscribeToCorporateActionsEventsSSE", "subscribeToActivitiesSSE"},
		SpecSource:           map[string]string{"trading": tradingSpecPath, "market_data": marketSpecPath}[d.API],
		MappingSource:        mappingPath,
	}
	paths := slices.Sorted(maps.Keys(document.Paths))
	for _, path := range paths {
		pathItem := document.Paths[path]
		pathParameters, err := rawArray(pathItem["parameters"])
		if err != nil {
			return adr6ReachabilityProof{}, err
		}
		for _, method := range slices.Sorted(maps.Keys(pathItem)) {
			if !isHTTPMethod(method) {
				continue
			}
			var specOperation specOperationCarriers
			if err := json.Unmarshal(pathItem[method], &specOperation); err != nil {
				return adr6ReachabilityProof{}, err
			}
			considered := operationReachability{
				OperationID: specOperation.OperationID, Method: strings.ToUpper(method), Path: path,
				Source: proof.SpecSource,
			}
			for _, raw := range pathParameters {
				if err := addSpecParameterChannel(
					&considered, raw, "path-parameter", targetRef, document, proof.SpecSource,
				); err != nil {
					return adr6ReachabilityProof{}, err
				}
			}
			for _, raw := range specOperation.Parameters {
				if err := addSpecParameterChannel(
					&considered, raw, "operation-parameter", targetRef, document, proof.SpecSource,
				); err != nil {
					return adr6ReachabilityProof{}, err
				}
			}
			for _, mediaType := range slices.Sorted(maps.Keys(specOperation.RequestBody.Content)) {
				media := specOperation.RequestBody.Content[mediaType]
				addSpecChannel(&considered, reachabilityChannel{
					Kind: "request-body", Direction: "request", MediaType: mediaType,
					Schema: compactJSON(media.Schema), SourceEvidence: proof.SpecSource,
				}, media.Schema, targetRef, document)
			}
			for _, status := range slices.Sorted(maps.Keys(specOperation.Responses)) {
				response, err := resolveSpecResponse(specOperation.Responses[status], document)
				if err != nil {
					return adr6ReachabilityProof{}, err
				}
				for _, mediaType := range slices.Sorted(maps.Keys(response.Content)) {
					media := response.Content[mediaType]
					addSpecChannel(&considered, reachabilityChannel{
						Kind: "response-media", Direction: "response", Status: status, MediaType: mediaType,
						Schema: compactJSON(media.Schema), SourceEvidence: proof.SpecSource,
					}, media.Schema, targetRef, document)
				}
				for _, name := range slices.Sorted(maps.Keys(response.Headers)) {
					header, err := resolveSpecCarrier(response.Headers[name], "headers", document)
					if err != nil {
						return adr6ReachabilityProof{}, err
					}
					addSpecChannel(&considered, reachabilityChannel{
						Kind: "response-header", Direction: "response", Status: status, Name: name,
						Schema: compactJSON(header.Schema), SourceEvidence: proof.SpecSource,
					}, header.Schema, targetRef, document)
				}
			}
			sortReachabilityChannels(considered.ConsideredChannels)
			sortReachabilityChannels(considered.MatchingChannels)
			proof.ConsideredSpec = append(proof.ConsideredSpec, considered)
		}
	}
	operations := append([]operation(nil), mappingOperations...)
	sort.Slice(operations, func(i, j int) bool {
		return operations[i].API+operations[i].OperationID < operations[j].API+operations[j].OperationID
	})
	for _, op := range operations {
		if op.API != d.API {
			continue
		}
		considered := operationReachability{
			OperationID: op.OperationID, Method: op.Method, Path: op.Path, Source: mappingPath,
		}
		for _, parameter := range op.Parameters {
			channel := reachabilityChannel{
				Kind: "operation-parameter", Direction: "request", Location: parameter.In,
				Name: parameter.Name, Schema: parameter.Schema,
				SourceEvidence: formatSourceLocation(parameter.SerializationEvidence),
			}
			addMappingChannel(&considered, channel, targetRef, document, proof.ConsideredSpec)
		}
		for _, body := range op.Bodies {
			channel := reachabilityChannel{
				Kind: "request-body", Direction: "request", MediaType: body.MediaType, Schema: body.Schema,
				SourceEvidence: formatSourceLocation(body.BindingEvidence),
			}
			addMappingChannel(&considered, channel, targetRef, document, proof.ConsideredSpec)
		}
		for _, response := range op.Responses {
			for _, media := range response.Media {
				channel := reachabilityChannel{
					Kind: "response-media", Direction: "response", Status: response.Status,
					MediaType: media.MediaType, Schema: media.Schema,
					SourceEvidence: formatSourceLocation(response.Evidence),
				}
				addMappingChannel(&considered, channel, targetRef, document, proof.ConsideredSpec)
			}
			for _, header := range response.Headers {
				channel := reachabilityChannel{
					Kind: "response-header", Direction: "response", Status: response.Status,
					Name: header.Name, Schema: header.Schema,
					SourceEvidence: formatSourceLocation(header.Evidence),
				}
				addMappingChannel(&considered, channel, targetRef, document, proof.ConsideredSpec)
			}
		}
		sortReachabilityChannels(considered.ConsideredChannels)
		sortReachabilityChannels(considered.MatchingChannels)
		proof.ConsideredMapping = append(proof.ConsideredMapping, considered)
	}
	proof.SpecReachableChannels = reachableChannelSet(proof.ConsideredSpec)
	proof.MappingReachableChannels = reachableChannelSet(proof.ConsideredMapping)
	proof.SpecReachable = reachableOperationSet(proof.ConsideredSpec)
	proof.MappingReachable = reachableOperationSet(proof.ConsideredMapping)
	proof.ReachableChannelSetsEqual = sameStringSet(
		proof.SpecReachableChannels, proof.MappingReachableChannels,
	)
	return proof, nil
}

func assertADR6UniqueReachability(proof adr6ReachabilityProof) error {
	if !proof.ReachableChannelSetsEqual ||
		!sameStringSet(proof.SpecReachableChannels, proof.MappingReachableChannels) {
		return fmt.Errorf("ADR6 spec/mapping reachable channel set mismatch: spec=%v mapping=%v",
			proof.SpecReachableChannels, proof.MappingReachableChannels)
	}
	for _, operation := range proof.ConsideredSpec {
		for _, channel := range operation.MatchingChannels {
			if channel.Kind != "response-media" || channel.MediaType != "text/event-stream" {
				return fmt.Errorf("ADR6 non-SSE channel reachability detected: %s %s",
					operation.OperationID, reachabilityChannelKey(operation.OperationID, channel))
			}
		}
	}
	if len(proof.SpecReachable) != 1 {
		return fmt.Errorf("ADR6 multiple operation reachability detected: %v", proof.SpecReachable)
	}
	if !sameStringSet(proof.SpecReachable, proof.MappingReachable) {
		return fmt.Errorf("ADR6 spec/mapping reachable set mismatch: spec=%v mapping=%v",
			proof.SpecReachable, proof.MappingReachable)
	}
	if !slices.Contains(proof.ReviewedSSEOperation, proof.SpecReachable[0]) {
		return fmt.Errorf("ADR6 unreviewed SSE operation: %s", proof.SpecReachable[0])
	}
	return nil
}

func addSpecParameterChannel(
	operation *operationReachability,
	raw json.RawMessage,
	kind, targetRef string,
	document specDocument,
	source string,
) error {
	parameter, err := resolveSpecCarrier(raw, "parameters", document)
	if err != nil {
		return err
	}
	addSpecChannel(operation, reachabilityChannel{
		Kind: kind, Direction: "request", Location: parameter.In, Name: parameter.Name,
		Schema: compactJSON(parameter.Schema), SourceEvidence: source,
	}, parameter.Schema, targetRef, document)
	return nil
}

func addSpecChannel(
	operation *operationReachability,
	channel reachabilityChannel,
	rawSchema json.RawMessage,
	targetRef string,
	document specDocument,
) {
	operation.ConsideredChannels = append(operation.ConsideredChannels, channel)
	if schemaCarriesTarget(rawSchema, targetRef, document) {
		operation.MatchingChannels = append(operation.MatchingChannels, channel)
	}
}

func addMappingChannel(
	operation *operationReachability,
	channel reachabilityChannel,
	targetRef string,
	document specDocument,
	specOperations []operationReachability,
) {
	operation.ConsideredChannels = append(operation.ConsideredChannels, channel)
	if mappingSchemaCarriesTarget(channel.Schema, targetRef, document) ||
		slices.Contains(reachableChannelSet(specOperations),
			reachabilityChannelKey(operation.OperationID, channel)) {
		operation.MatchingChannels = append(operation.MatchingChannels, channel)
	}
}

func mappingSchemaCarriesTarget(identity, targetRef string, document specDocument) bool {
	if identity == targetRef {
		return true
	}
	const prefix = "#/components/schemas/"
	if !strings.HasPrefix(identity, prefix) {
		return false
	}
	raw, ok := document.Components.Schemas[strings.TrimPrefix(identity, prefix)]
	return ok && schemaCarriesTarget(raw, targetRef, document)
}

func resolveSpecCarrier(
	raw json.RawMessage,
	component string,
	document specDocument,
) (specSchemaCarrier, error) {
	var carrier specSchemaCarrier
	if err := json.Unmarshal(raw, &carrier); err != nil {
		return carrier, err
	}
	if carrier.Ref == "" {
		return carrier, nil
	}
	components := map[string]json.RawMessage{}
	switch component {
	case "parameters":
		if err := json.Unmarshal(document.Components.Parameters, &components); err != nil {
			return carrier, err
		}
	case "headers":
		if err := json.Unmarshal(document.Components.Headers, &components); err != nil {
			return carrier, err
		}
	default:
		return carrier, fmt.Errorf("unsupported component carrier %s", component)
	}
	name := strings.TrimPrefix(carrier.Ref, "#/components/"+component+"/")
	resolved, ok := components[name]
	if !ok {
		return carrier, fmt.Errorf("unresolved %s reference %s", component, carrier.Ref)
	}
	return resolveSpecCarrier(resolved, component, document)
}

func resolveSpecResponse(raw json.RawMessage, document specDocument) (specResponseCarrier, error) {
	var response specResponseCarrier
	if err := json.Unmarshal(raw, &response); err != nil {
		return response, err
	}
	if response.Ref == "" {
		return response, nil
	}
	components := map[string]json.RawMessage{}
	if err := json.Unmarshal(document.Components.Responses, &components); err != nil {
		return response, err
	}
	name := strings.TrimPrefix(response.Ref, "#/components/responses/")
	resolved, ok := components[name]
	if !ok {
		return response, fmt.Errorf("unresolved response reference %s", response.Ref)
	}
	return resolveSpecResponse(resolved, document)
}

func rawArray(raw json.RawMessage) ([]json.RawMessage, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var result []json.RawMessage
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func sortReachabilityChannels(channels []reachabilityChannel) {
	sort.Slice(channels, func(i, j int) bool {
		return reachabilityChannelKey("", channels[i]) < reachabilityChannelKey("", channels[j])
	})
}

func reachabilityChannelKey(operationID string, channel reachabilityChannel) string {
	kind := channel.Kind
	if kind == "path-parameter" || kind == "operation-parameter" {
		kind = "parameter"
	}
	return strings.Join([]string{
		operationID, kind, channel.Direction, channel.Location, channel.Name,
		channel.Status, channel.MediaType,
	}, "|")
}

func reachableChannelSet(operations []operationReachability) []string {
	var result []string
	for _, operation := range operations {
		for _, channel := range operation.MatchingChannels {
			result = append(result, reachabilityChannelKey(operation.OperationID, channel))
		}
	}
	return uniqueSorted(result)
}

func reachableOperationSet(operations []operationReachability) []string {
	var result []string
	for _, operation := range operations {
		if len(operation.MatchingChannels) > 0 {
			result = append(result, operation.OperationID)
		}
	}
	return uniqueSorted(result)
}

func formatSourceLocation(location sourceLocation) string {
	return fmt.Sprintf("%s:%d", location.File, location.Line)
}

func cloneSpecDocument(document specDocument) (specDocument, error) {
	data, err := json.Marshal(document)
	if err != nil {
		return specDocument{}, err
	}
	var clone specDocument
	if err := json.Unmarshal(data, &clone); err != nil {
		return specDocument{}, err
	}
	return clone, nil
}

func mutateSpecOperation(
	document *specDocument,
	operationID string,
	mutate func(map[string]interface{}) error,
) error {
	for path, pathItem := range document.Paths {
		for method, raw := range pathItem {
			if !isHTTPMethod(method) {
				continue
			}
			var operation map[string]interface{}
			if err := json.Unmarshal(raw, &operation); err != nil {
				return err
			}
			if operation["operationId"] != operationID {
				continue
			}
			if err := mutate(operation); err != nil {
				return err
			}
			data, err := json.Marshal(operation)
			if err != nil {
				return err
			}
			document.Paths[path][method] = data
			return nil
		}
	}
	return fmt.Errorf("spec operation %s not found", operationID)
}

func addSpecParameterMutation(document *specDocument, operationID, targetRef string) error {
	return mutateSpecOperation(document, operationID, func(operation map[string]interface{}) error {
		parameters, _ := operation["parameters"].([]interface{})
		operation["parameters"] = append(parameters, map[string]interface{}{
			"name": "wire_reachability_mutant", "in": "query",
			"schema": map[string]interface{}{"$ref": targetRef},
		})
		return nil
	})
}

func addSpecResponseChannelMutation(
	document *specDocument,
	operationID, targetRef, kind, mediaType string,
) error {
	return mutateSpecOperation(document, operationID, func(operation map[string]interface{}) error {
		responses, ok := operation["responses"].(map[string]interface{})
		if !ok || len(responses) == 0 {
			return fmt.Errorf("spec operation %s has no responses", operationID)
		}
		statuses := slices.Sorted(maps.Keys(responses))
		response, ok := responses[statuses[0]].(map[string]interface{})
		if !ok {
			return fmt.Errorf("spec operation %s response is not inline", operationID)
		}
		schema := map[string]interface{}{"$ref": targetRef}
		if kind == "response-header" {
			headers, _ := response["headers"].(map[string]interface{})
			if headers == nil {
				headers = map[string]interface{}{}
			}
			headers["X-WIRE-Reachability-Mutant"] = map[string]interface{}{"schema": schema}
			response["headers"] = headers
			return nil
		}
		content, _ := response["content"].(map[string]interface{})
		if content == nil {
			content = map[string]interface{}{}
		}
		content[mediaType] = map[string]interface{}{"schema": schema}
		response["content"] = content
		return nil
	})
}

func cloneOperations(operations []operation) ([]operation, error) {
	data, err := json.Marshal(operations)
	if err != nil {
		return nil, err
	}
	var clone []operation
	if err := json.Unmarshal(data, &clone); err != nil {
		return nil, err
	}
	return clone, nil
}

func addMappingParameterMutation(operations []operation, api, operationID, targetRef string) error {
	for index := range operations {
		if operations[index].API == api && operations[index].OperationID == operationID {
			operations[index].Parameters = append(operations[index].Parameters, parameter{
				Name: "wire_reachability_mutant", In: "query", Style: "form", Schema: targetRef,
			})
			return nil
		}
	}
	return fmt.Errorf("mapping operation %s.%s not found", api, operationID)
}

func addMappingResponseMutation(
	operations []operation,
	api, operationID, targetRef, kind, mediaType string,
) error {
	for index := range operations {
		if operations[index].API != api || operations[index].OperationID != operationID {
			continue
		}
		if len(operations[index].Responses) == 0 {
			return fmt.Errorf("mapping operation %s.%s has no responses", api, operationID)
		}
		if kind == "response-header" {
			operations[index].Responses[0].Headers = append(operations[index].Responses[0].Headers, headerMapping{
				Name: "X-WIRE-Reachability-Mutant", Schema: targetRef,
			})
		} else {
			operations[index].Responses[0].Media = append(operations[index].Responses[0].Media, mediaMapping{
				MediaType: mediaType, Schema: targetRef,
			})
		}
		return nil
	}
	return fmt.Errorf("mapping operation %s.%s not found", api, operationID)
}

func schemaCarriesTarget(raw json.RawMessage, targetRef string, document specDocument) bool {
	_, found := buildSchemaEnvelope(raw, targetRef, map[string]interface{}{}, document, map[string]bool{}, 0)
	return found
}

func compactJSON(raw json.RawMessage) string {
	var buffer bytes.Buffer
	if json.Compact(&buffer, raw) != nil {
		return string(raw)
	}
	return buffer.String()
}

func uniqueSorted(values []string) []string {
	set := make(map[string]bool, len(values))
	for _, value := range values {
		set[value] = true
	}
	result := make([]string, 0, len(set))
	for value := range set {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func (r *runner) buildIntegrationPlan(d delta) (integrationPlan, error) {
	document := r.specDocuments[d.API]
	targetRef, targetName, err := componentTarget(d.SchemaIdentity)
	if err != nil {
		return integrationPlan{}, err
	}
	leaf := d.EvidencePaths[0][len(d.EvidencePaths[0])-1]
	targetValue, err := deltaIntegrationValue(d)
	if err != nil {
		return integrationPlan{}, err
	}
	targetObject := map[string]interface{}{leaf.JSONName: targetValue}
	type candidate struct {
		operationID string
		direction   string
		mediaType   string
		status      int
		schema      json.RawMessage
	}
	var candidates []candidate
	for _, pathItem := range document.Paths {
		for method, rawOperation := range pathItem {
			if !isHTTPMethod(method) {
				continue
			}
			var specOperation struct {
				OperationID string `json:"operationId"`
				RequestBody struct {
					Content map[string]struct {
						Schema json.RawMessage `json:"schema"`
					} `json:"content"`
				} `json:"requestBody"`
				Responses map[string]struct {
					Content map[string]struct {
						Schema json.RawMessage `json:"schema"`
					} `json:"content"`
				} `json:"responses"`
			}
			if err := json.Unmarshal(rawOperation, &specOperation); err != nil {
				return integrationPlan{}, err
			}
			for status, response := range specOperation.Responses {
				code, direction, statusErr := parseResponseStatus(status)
				if statusErr != nil {
					return integrationPlan{}, fmt.Errorf("%s response %s: %w", specOperation.OperationID, status, statusErr)
				}
				for mediaType, media := range response.Content {
					if isJSONMedia(mediaType) {
						candidates = append(candidates, candidate{
							operationID: specOperation.OperationID, direction: direction,
							mediaType: mediaType, status: code, schema: media.Schema,
						})
					}
				}
			}
			for mediaType, media := range specOperation.RequestBody.Content {
				if isJSONMedia(mediaType) {
					candidates = append(candidates, candidate{
						operationID: specOperation.OperationID, direction: "request-body",
						mediaType: mediaType, status: http.StatusBadRequest, schema: media.Schema,
					})
				}
			}
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].direction != candidates[j].direction {
			rank := map[string]int{"response": 0, "request-body": 1, "error-response": 2}
			return rank[candidates[i].direction] < rank[candidates[j].direction]
		}
		leftOperation, _ := r.operationByID(d.API, candidates[i].operationID)
		rightOperation, _ := r.operationByID(d.API, candidates[j].operationID)
		leftScore := integrationResultScore(leftOperation.ResultType, targetName)
		rightScore := integrationResultScore(rightOperation.ResultType, targetName)
		if leftScore != rightScore {
			return leftScore < rightScore
		}
		if candidates[i].operationID != candidates[j].operationID {
			return candidates[i].operationID < candidates[j].operationID
		}
		if candidates[i].status != candidates[j].status {
			return candidates[i].status < candidates[j].status
		}
		return candidates[i].mediaType < candidates[j].mediaType
	})
	for _, candidate := range candidates {
		envelope, ok := buildSchemaEnvelope(candidate.schema, targetRef, targetObject, document, map[string]bool{}, 0)
		if !ok {
			continue
		}
		op, ok := r.operationByID(d.API, candidate.operationID)
		if !ok {
			continue
		}
		return integrationPlan{
			API: d.API, Operation: op, Direction: candidate.direction, MediaType: candidate.mediaType,
			Status: candidate.status, Envelope: envelope, TargetJSONName: leaf.JSONName,
			TargetValue: targetValue, SpecOperationID: candidate.operationID,
			SpecSchemaPath: targetName,
		}, nil
	}
	return integrationPlan{}, fmt.Errorf("no executable request/response path reaches %s", d.SchemaIdentity)
}

func integrationResultScore(resultType, targetName string) int {
	normalized := strings.TrimPrefix(strings.TrimPrefix(resultType, "*"), "[]")
	if normalized == targetName {
		return 0
	}
	if strings.Contains(resultType, targetName) {
		return 1
	}
	if strings.Contains(resultType, "OneOf") || strings.Contains(resultType, "PositionClosed") {
		return 10
	}
	return 2
}

func (r *runner) executeResponseIntegration(d delta, plan integrationPlan) (CaseRecord, error) {
	body, err := json.Marshal(plan.Envelope)
	if err != nil {
		return CaseRecord{}, err
	}
	c, results, err := executePlannedOperation(plan.Operation, responseFixture{
		Status: plan.Status, ContentType: plan.MediaType, Body: body,
	})
	if err != nil {
		return CaseRecord{}, err
	}
	if err := r.assertSpecLiteral(plan.Operation, c); err != nil {
		return CaseRecord{}, err
	}
	if generatedErr := findError(results); generatedErr != nil {
		return CaseRecord{}, fmt.Errorf("generated response decode failed: %w", generatedErr)
	}
	response := findHTTPResponse(results)
	if response == nil {
		return CaseRecord{}, fmt.Errorf("generated response missing")
	}
	defer response.Body.Close()
	resultJSON, err := marshalGeneratedResult(results)
	if err != nil {
		return CaseRecord{}, err
	}
	if !containsJSONFieldValue(resultJSON, plan.TargetJSONName, plan.TargetValue) {
		return CaseRecord{}, fmt.Errorf("parsed generated result lacks %s=%v: %s", plan.TargetJSONName, plan.TargetValue, resultJSON)
	}
	return CaseRecord{
		ID:   "WIRE-INTEGRATION-" + strings.TrimPrefix(d.ID, "WIRE-DELTA-"),
		Kind: "delta-operation-integration", Family: d.Family, Behavior: "response-model",
		DeltaID: d.ID, API: d.API, OperationID: plan.Operation.OperationID,
		SchemaIdentity: d.SchemaIdentity, GeneratedMethod: plan.Operation.Service + "." + plan.Operation.BuilderMethod,
		GeneratedType: d.GeneratedType, GeneratedField: d.EvidencePaths[0][len(d.EvidencePaths[0])-1].GoField,
		Fixture: map[string]interface{}{
			"source":     "independent pinned specification response schema path",
			"media_type": plan.MediaType, "status": plan.Status,
			"body": json.RawMessage(body), "body_sha256": digest(body),
		},
		Assertions: []string{
			"actual generated operation executed", "independent spec method/path matched",
			"success response decoded without generated error", "returned response retained",
			"parsed generated result contains exact target field value",
		},
		Status: "pass", Observation: map[string]interface{}{
			"capture": c, "parsed_result": json.RawMessage(resultJSON),
		},
	}, nil
}

func (r *runner) executeErrorResponseIntegration(d delta, plan integrationPlan) (CaseRecord, error) {
	body, err := json.Marshal(plan.Envelope)
	if err != nil {
		return CaseRecord{}, err
	}
	c, results, err := executePlannedOperation(plan.Operation, responseFixture{
		Status: plan.Status, ContentType: plan.MediaType, Body: body,
	})
	if err != nil {
		return CaseRecord{}, err
	}
	if err := r.assertSpecLiteral(plan.Operation, c); err != nil {
		return CaseRecord{}, err
	}
	response := findHTTPResponse(results)
	generatedErr := findError(results)
	if response == nil || generatedErr == nil {
		return CaseRecord{}, fmt.Errorf("error response integration did not return response and generated error")
	}
	defer response.Body.Close()
	rawBody, ok := genericBody(generatedErr)
	if !ok || !bytes.Equal(rawBody, body) {
		return CaseRecord{}, fmt.Errorf("generated error raw body mismatch: got %s want %s", rawBody, body)
	}
	if !containsJSONFieldValue(rawBody, plan.TargetJSONName, plan.TargetValue) {
		return CaseRecord{}, fmt.Errorf("generated error raw body lacks %s=%v", plan.TargetJSONName, plan.TargetValue)
	}
	return CaseRecord{
		ID:   "WIRE-INTEGRATION-" + strings.TrimPrefix(d.ID, "WIRE-DELTA-"),
		Kind: "delta-operation-integration", Family: d.Family, Behavior: "error-response-model",
		DeltaID: d.ID, API: d.API, OperationID: plan.Operation.OperationID,
		SchemaIdentity: d.SchemaIdentity, GeneratedMethod: plan.Operation.Service + "." + plan.Operation.BuilderMethod,
		GeneratedType: d.GeneratedType, GeneratedField: d.EvidencePaths[0][len(d.EvidencePaths[0])-1].GoField,
		Fixture: map[string]interface{}{
			"source":     "independent pinned specification error response schema path",
			"media_type": plan.MediaType, "status": plan.Status,
			"body": json.RawMessage(body), "body_sha256": digest(body),
		},
		Assertions: []string{
			"actual generated operation executed", "independent spec method/path matched",
			"generated error returned", "generated error raw body matched exact fixture",
			"raw error body contains exact target field value",
		},
		Status: "pass", Observation: map[string]interface{}{
			"capture": c, "error_type": errorTypeName(generatedErr), "error_body": json.RawMessage(body),
		},
	}, nil
}

func executePlannedOperation(op operation, response responseFixture) (capture, []reflect.Value, error) {
	if len(op.Bodies) > 0 {
		return executeOperationWithBody(op, []byte(`{}`), response)
	}
	c, _, results, err := executeOperation(op, parameter{}, nil, response)
	return c, results, err
}

func (r *runner) executeRequestBodyIntegration(d delta, plan integrationPlan) (CaseRecord, error) {
	body, err := json.Marshal(plan.Envelope)
	if err != nil {
		return CaseRecord{}, err
	}
	c, results, err := executeOperationWithBody(plan.Operation, body, responseFixture{
		Status: http.StatusBadRequest, ContentType: "application/problem+json", Body: []byte(`{"wire":"request-body"}`),
	})
	if err != nil {
		return CaseRecord{}, err
	}
	if err := r.assertSpecLiteral(plan.Operation, c); err != nil {
		return CaseRecord{}, err
	}
	if !containsJSONFieldValue(c.Body, plan.TargetJSONName, plan.TargetValue) {
		return CaseRecord{}, fmt.Errorf("captured generated request lacks target %s=%v: %s", plan.TargetJSONName, plan.TargetValue, c.Body)
	}
	response := findHTTPResponse(results)
	generatedErr := findError(results)
	if response == nil || generatedErr == nil {
		return CaseRecord{}, fmt.Errorf("request body integration did not return response and error")
	}
	defer response.Body.Close()
	return CaseRecord{
		ID:   "WIRE-INTEGRATION-" + strings.TrimPrefix(d.ID, "WIRE-DELTA-"),
		Kind: "delta-operation-integration", Family: d.Family, Behavior: "request-body",
		DeltaID: d.ID, API: d.API, OperationID: plan.Operation.OperationID,
		SchemaIdentity: d.SchemaIdentity, GeneratedMethod: plan.Operation.Service + "." + plan.Operation.BuilderMethod,
		GeneratedType: d.GeneratedType, GeneratedField: d.EvidencePaths[0][len(d.EvidencePaths[0])-1].GoField,
		Fixture: map[string]interface{}{
			"source":     "independent pinned specification request body schema path",
			"media_type": plan.MediaType, "body": json.RawMessage(body), "body_sha256": digest(body),
		},
		Assertions: []string{
			"actual generated operation executed", "independent spec method/path matched",
			"captured generated request body contains exact target field value",
			"returned response retained", "generated error returned",
		},
		Status: "pass", Observation: map[string]interface{}{
			"capture": c, "error_type": errorTypeName(generatedErr),
		},
	}, nil
}

func buildSchemaEnvelope(
	raw json.RawMessage,
	targetRef string,
	targetObject interface{},
	document specDocument,
	visited map[string]bool,
	depth int,
) (interface{}, bool) {
	if depth > 40 || len(raw) == 0 {
		return nil, false
	}
	var schema map[string]interface{}
	if err := json.Unmarshal(raw, &schema); err != nil {
		return nil, false
	}
	if reference, ok := schema["$ref"].(string); ok {
		if reference == targetRef {
			return targetObject, true
		}
		if visited[reference] {
			return nil, false
		}
		name := strings.TrimPrefix(reference, "#/components/schemas/")
		resolved, found := document.Components.Schemas[name]
		if !found {
			return nil, false
		}
		nextVisited := maps.Clone(visited)
		if nextVisited == nil {
			nextVisited = map[string]bool{}
		}
		nextVisited[reference] = true
		return buildSchemaEnvelope(resolved, targetRef, targetObject, document, nextVisited, depth+1)
	}
	if items, ok := schema["items"]; ok {
		itemRaw, err := json.Marshal(items)
		if err != nil {
			return nil, false
		}
		if child, found := buildSchemaEnvelope(itemRaw, targetRef, targetObject, document, visited, depth+1); found {
			return []interface{}{child}, true
		}
	}
	if properties, ok := schema["properties"].(map[string]interface{}); ok {
		for _, key := range slices.Sorted(maps.Keys(properties)) {
			propertyRaw, err := json.Marshal(properties[key])
			if err != nil {
				return nil, false
			}
			if child, found := buildSchemaEnvelope(propertyRaw, targetRef, targetObject, document, visited, depth+1); found {
				return map[string]interface{}{key: child}, true
			}
		}
	}
	for _, composition := range []string{"allOf", "anyOf", "oneOf"} {
		branches, _ := schema[composition].([]interface{})
		for _, branch := range branches {
			branchRaw, err := json.Marshal(branch)
			if err != nil {
				return nil, false
			}
			if child, found := buildSchemaEnvelope(branchRaw, targetRef, targetObject, document, visited, depth+1); found {
				return child, true
			}
		}
	}
	if additional, ok := schema["additionalProperties"].(map[string]interface{}); ok {
		additionalRaw, err := json.Marshal(additional)
		if err != nil {
			return nil, false
		}
		if child, found := buildSchemaEnvelope(additionalRaw, targetRef, targetObject, document, visited, depth+1); found {
			return map[string]interface{}{"Wire": child}, true
		}
	}
	return nil, false
}

func componentTarget(identity string) (string, string, error) {
	const prefix = "#/components/schemas/"
	if !strings.HasPrefix(identity, prefix) {
		return "", "", fmt.Errorf("not a component schema identity: %s", identity)
	}
	remainder := strings.TrimPrefix(identity, prefix)
	name := strings.SplitN(remainder, "/", 2)[0]
	if name == "" {
		return "", "", fmt.Errorf("component name missing from %s", identity)
	}
	return prefix + name, name, nil
}

func deltaIntegrationValue(d delta) (interface{}, error) {
	if d.Family == "nullable-collection-collapse" {
		return []interface{}{map[string]interface{}{"wire": "integration"}}, nil
	}
	return rawInterface(d.UnknownSentinel)
}

func rawInterface(raw json.RawMessage) (interface{}, error) {
	var value interface{}
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	return value, nil
}

func isHTTPMethod(method string) bool {
	switch strings.ToUpper(method) {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func isJSONMedia(mediaType string) bool {
	return mediaType == "application/json" || strings.HasSuffix(mediaType, "+json")
}

func parseResponseStatus(status string) (int, string, error) {
	if status == "default" {
		return http.StatusBadRequest, "error-response", nil
	}
	if len(status) != 3 {
		return 0, "", fmt.Errorf("unsupported response status %q", status)
	}
	for i := 0; i < 3; i++ {
		if status[i] < '0' || status[i] > '9' {
			return 0, "", fmt.Errorf("unsupported response status %q", status)
		}
	}
	code := int(status[0]-'0')*100 + int(status[1]-'0')*10 + int(status[2]-'0')
	switch {
	case code >= 200 && code < 300:
		return code, "response", nil
	case code >= 300 && code < 600:
		return code, "error-response", nil
	default:
		return 0, "", fmt.Errorf("unsupported response status %q", status)
	}
}

func (r *runner) operationByID(api, operationID string) (operation, bool) {
	for _, op := range r.operations {
		if op.API == api && op.OperationID == operationID {
			return op, true
		}
	}
	return operation{}, false
}

func containsJSONFieldValue(data []byte, field string, want interface{}) bool {
	var value interface{}
	if json.Unmarshal(data, &value) != nil {
		return false
	}
	return walkJSON(value, field, want)
}

func walkJSON(value interface{}, field string, want interface{}) bool {
	switch typed := value.(type) {
	case map[string]interface{}:
		for key, child := range typed {
			if key == field && jsonContains(child, want) {
				return true
			}
			if walkJSON(child, field, want) {
				return true
			}
		}
	case []interface{}:
		for _, child := range typed {
			if walkJSON(child, field, want) {
				return true
			}
		}
	}
	return false
}

func jsonContains(actual, want interface{}) bool {
	switch expected := want.(type) {
	case map[string]interface{}:
		observed, ok := actual.(map[string]interface{})
		if !ok {
			return false
		}
		for key, value := range expected {
			if !jsonContains(observed[key], value) {
				return false
			}
		}
		return true
	case []interface{}:
		observed, ok := actual.([]interface{})
		if !ok || len(observed) != len(expected) {
			return false
		}
		for index := range expected {
			if !jsonContains(observed[index], expected[index]) {
				return false
			}
		}
		return true
	default:
		return reflect.DeepEqual(actual, want)
	}
}
