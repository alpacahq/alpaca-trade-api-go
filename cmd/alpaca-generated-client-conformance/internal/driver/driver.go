package driver

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"regexp"
	"strings"

	"github.com/alpacahq/alpaca-trade-api-go/v3/cmd/alpaca-generated-client-conformance/internal/protocol"
	"github.com/alpacahq/alpaca-trade-api-go/v3/cmd/alpaca-generated-client-conformance/internal/registry"
	"github.com/alpacahq/alpaca-trade-api-go/v3/cmd/alpaca-generated-client-conformance/internal/safety"
	md "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/marketdata"
	tr "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
)

var pathParameter = regexp.MustCompile(`\{([^{}]+)\}`)

const (
	nonproductionAPIKey = "stage2-nonproduction-key"    // #nosec G101 -- Fixed nonproduction contract-test identity.
	nonproductionSecret = "stage2-nonproduction-secret" // #nosec G101 -- Fixed nonproduction contract-test identity.
	locationPath        = "path"
	locationQuery       = "query"
	locationHeader      = "header"
)

type InvalidInputError struct {
	Message string
}

func (e *InvalidInputError) Error() string { return e.Message }

type InfrastructureError struct {
	Err error
}

func (e *InfrastructureError) Error() string { return e.Err.Error() }
func (e *InfrastructureError) Unwrap() error { return e.Err }

type execution struct {
	api       protocol.API
	endpoint  safety.Endpoint
	op        registry.Operation
	caseInput protocol.CaseInput
}

func Execute(
	ctx context.Context,
	api protocol.API,
	endpoint safety.Endpoint,
	op registry.Operation,
	c protocol.CaseInput,
) (protocol.ExecutionResult, error) {
	exec := execution{
		api:       api,
		endpoint:  endpoint,
		op:        op,
		caseInput: c,
	}
	result := exec.baseResult()
	if !op.Applicable {
		result.NotApplicable = &protocol.NotApplicable{DecisionID: op.DecisionID, Reason: op.Reason}
		return result, nil
	}
	if err := exec.validate(); err != nil {
		return result, &InvalidInputError{Message: err.Error()}
	}

	ctx, cancel := context.WithTimeout(ctx, safety.ExecutionTimeout)
	defer cancel()

	var invocationErr error
	func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				invocationErr = &InfrastructureError{
					Err: fmt.Errorf("generated invocation panic: %v", recovered),
				}
			}
		}()
		invocationErr = exec.invoke(ctx, &result)
	}()
	return result, invocationErr
}

func (e execution) invoke(ctx context.Context, result *protocol.ExecutionResult) error {
	client, authenticatedContext, clientErr := e.generatedClient(ctx)
	if clientErr != nil {
		return clientErr
	}
	request, requestErr := e.buildRequest(authenticatedContext, client)
	if requestErr != nil {
		return requestErr
	}
	execute := request.MethodByName("Execute")
	if !execute.IsValid() {
		return &InfrastructureError{
			Err: errors.New("generated request has no Execute method"),
		}
	}
	result.Invoked = true
	values := execute.Call(nil)
	classified, err := classify(values, e.op.BinaryResponse, *result)
	*result = classified
	return err
}

func (e execution) generatedClient(ctx context.Context) (reflect.Value, context.Context, error) {
	switch e.api {
	case protocol.APITrading:
		cfg := tr.NewConfiguration()
		cfg.HTTPClient = e.endpoint.Client
		cfg.Servers = tr.ServerConfigurations{
			{URL: e.endpoint.URL, Description: "generated conformance loopback"},
		}
		cfg.OperationServers = map[string]tr.ServerConfigurations{
			e.op.Service + "." + e.op.BuilderMethod: cfg.Servers,
		}
		auth := map[string]tr.APIKey{
			"API_Key":    {Key: nonproductionAPIKey},
			"API_Secret": {Key: nonproductionSecret},
			"apiKey":     {Key: nonproductionAPIKey},
			"apiSecret":  {Key: nonproductionSecret},
		}
		return reflect.ValueOf(tr.NewAPIClient(cfg)),
			context.WithValue(ctx, tr.ContextAPIKeys, auth), nil
	case protocol.APIData:
		return e.marketDataClient(ctx)
	default:
		return reflect.Value{}, ctx,
			&InfrastructureError{Err: fmt.Errorf("unsupported API %q", e.api)}
	}
}

func (e execution) marketDataClient(ctx context.Context) (reflect.Value, context.Context, error) {
	cfg := md.NewConfiguration()
	cfg.HTTPClient = e.endpoint.Client
	cfg.Servers = md.ServerConfigurations{
		{URL: e.endpoint.URL, Description: "generated conformance loopback"},
	}
	cfg.OperationServers = map[string]md.ServerConfigurations{
		e.op.Service + "." + e.op.BuilderMethod: cfg.Servers,
	}
	if e.caseInput.AuthAlternative == "" || e.caseInput.AuthAlternative == "api-key" {
		auth := map[string]md.APIKey{
			"API_Key":    {Key: nonproductionAPIKey},
			"API_Secret": {Key: nonproductionSecret},
			"apiKey":     {Key: nonproductionAPIKey},
			"apiSecret":  {Key: nonproductionSecret},
		}
		ctx = context.WithValue(ctx, md.ContextAPIKeys, auth)
	} else {
		ctx = context.WithValue(ctx, md.ContextBasicAuth, md.BasicAuth{
			UserName: nonproductionAPIKey,
			Password: nonproductionSecret,
		})
	}
	return reflect.ValueOf(md.NewAPIClient(cfg)), ctx, nil
}

func (e execution) buildRequest(ctx context.Context, client reflect.Value) (reflect.Value, error) {
	serviceField := strings.TrimSuffix(e.op.Service, "Service")
	service := client.Elem().FieldByName(serviceField)
	if !service.IsValid() || service.IsNil() {
		return reflect.Value{}, &InfrastructureError{
			Err: fmt.Errorf("generated service field %s is unavailable", serviceField),
		}
	}
	builder := service.MethodByName(e.op.BuilderMethod)
	if !builder.IsValid() {
		return reflect.Value{}, &InfrastructureError{
			Err: fmt.Errorf(
				"generated builder %s.%s is unavailable",
				e.op.Service,
				e.op.BuilderMethod,
			),
		}
	}
	builderArgs := []reflect.Value{reflect.ValueOf(ctx)}
	for i, name := range builderParameterNames(e.op) {
		raw := e.caseInput.Input.Path[name]
		if raw == nil {
			return reflect.Value{}, &InvalidInputError{
				Message: fmt.Sprintf("required path input %q is missing", name),
			}
		}
		target := builder.Type().In(i + 1)
		value, conversionErr := convertParameter(raw, target)
		if conversionErr != nil {
			return reflect.Value{}, &InvalidInputError{
				Message: fmt.Sprintf("path input %q: %v", name, conversionErr),
			}
		}
		builderArgs = append(builderArgs, value)
	}
	built := builder.Call(builderArgs)
	if len(built) != 1 {
		return reflect.Value{}, &InfrastructureError{
			Err: fmt.Errorf("builder returned %d values, want 1", len(built)),
		}
	}
	request := built[0]
	for _, parameter := range e.op.Parameters {
		if parameter.BindingType != "setter" {
			continue
		}
		values := inputLocation(e.caseInput.Input, parameter.In)
		raw, ok := values[parameter.Name]
		if !ok {
			continue
		}
		var setterErr error
		request, setterErr = callSetter(request, parameter.PublicBinding, raw)
		if setterErr != nil {
			return reflect.Value{}, &InvalidInputError{
				Message: fmt.Sprintf(
					"%s input %q: %v",
					parameter.In,
					parameter.Name,
					setterErr,
				),
			}
		}
	}
	if e.op.Body != nil && len(e.caseInput.Input.Body) != 0 {
		var bodyErr error
		request, bodyErr = callBodySetter(request, e.op.Body.PublicBinding, e.caseInput.Input.Body)
		if bodyErr != nil {
			return reflect.Value{}, &InvalidInputError{
				Message: fmt.Sprintf("body: %v", bodyErr),
			}
		}
	}
	return request, nil
}

func (e execution) baseResult() protocol.ExecutionResult {
	pkg := "trading"
	if e.api == protocol.APIData {
		pkg = "marketdata"
	}
	return protocol.ExecutionResult{
		ProtocolVersion: protocol.Version, Type: "execution-result", API: e.api,
		OperationID: e.caseInput.OperationID, SpecVersion: e.caseInput.SpecVersion,
		EndpointVersion: e.caseInput.EndpointVersion,
		SDKMethod:       pkg + "." + e.op.Service + "." + e.op.ExecuteMethod,
		Generated: protocol.GeneratedMethod{
			Package: pkg, Service: e.op.Service, Builder: e.op.BuilderMethod, Execute: e.op.ExecuteMethod,
		},
		Parsed: json.RawMessage("null"),
	}
}

func (e execution) validate() error {
	if err := e.validateParameters(); err != nil {
		return err
	}
	if err := e.validateBody(); err != nil {
		return err
	}
	return e.validateAuthAlternative()
}

func (e execution) validateParameters() error {
	input := e.caseInput.Input
	known := map[string]map[string]registry.Parameter{
		locationPath: {}, locationQuery: {}, locationHeader: {},
	}
	for _, parameter := range e.op.Parameters {
		known[parameter.In][parameter.Name] = parameter
		var values map[string]json.RawMessage
		switch parameter.In {
		case locationPath:
			values = input.Path
		case locationQuery:
			values = input.Query
		case locationHeader:
			values = input.Header
		default:
			return fmt.Errorf("registry parameter %q has unsupported location %q", parameter.Name, parameter.In)
		}
		if parameter.Required {
			if _, ok := values[parameter.Name]; !ok {
				return fmt.Errorf("required %s input %q is missing", parameter.In, parameter.Name)
			}
		}
	}
	for location, values := range map[string]map[string]json.RawMessage{
		locationPath: input.Path, locationQuery: input.Query, locationHeader: input.Header,
	} {
		for name := range values {
			if _, ok := known[location][name]; !ok {
				return fmt.Errorf("unknown %s input %q", location, name)
			}
		}
	}
	return nil
}

func (e execution) validateBody() error {
	rawBody := e.caseInput.Input.Body
	if e.op.Body != nil && e.op.Body.Required && len(rawBody) == 0 {
		return errors.New("required body input is missing")
	}
	if e.op.Body == nil && len(rawBody) != 0 {
		return errors.New("operation does not accept a body input")
	}
	if e.op.Body != nil && len(rawBody) != 0 {
		var body map[string]json.RawMessage
		if bytes.Equal(bytes.TrimSpace(rawBody), []byte("null")) {
			return errors.New("body input must be an object, not null")
		}
		if err := json.Unmarshal(rawBody, &body); err != nil || body == nil {
			return errors.New("body input must be a JSON object")
		}
	}
	return nil
}

func (e execution) validateAuthAlternative() error {
	alternative := e.caseInput.AuthAlternative
	if alternative == "" || alternative == "api-key" {
		return nil
	}
	if e.api == protocol.APIData && alternative == "basic" {
		return nil
	}
	return fmt.Errorf("auth_alternative %q is invalid for API %q", alternative, e.api)
}

func builderParameterNames(op registry.Operation) []string {
	matches := pathParameter.FindAllStringSubmatch(op.Path, -1)
	out := make([]string, 0, len(matches))
	for _, match := range matches {
		for _, parameter := range op.Parameters {
			if parameter.Name == match[1] && parameter.BindingType == "builder-parameter" {
				out = append(out, match[1])
				break
			}
		}
	}
	return out
}

func inputLocation(input protocol.Input, location string) map[string]json.RawMessage {
	switch location {
	case locationPath:
		return input.Path
	case locationQuery:
		return input.Query
	case locationHeader:
		return input.Header
	default:
		return nil
	}
}

func callSetter(request reflect.Value, name string, raw json.RawMessage) (reflect.Value, error) {
	setter := request.MethodByName(name)
	if !setter.IsValid() {
		return request, fmt.Errorf("generated setter %s is unavailable", name)
	}
	if setter.Type().NumIn() != 1 || setter.Type().NumOut() != 1 {
		return request, fmt.Errorf("generated setter %s has unexpected signature", name)
	}
	value, err := convertParameter(raw, setter.Type().In(0))
	if err != nil {
		return request, err
	}
	return setter.Call([]reflect.Value{value})[0], nil
}

func callBodySetter(request reflect.Value, name string, raw json.RawMessage) (reflect.Value, error) {
	setter := request.MethodByName(name)
	if !setter.IsValid() {
		return request, fmt.Errorf("generated body setter %s is unavailable", name)
	}
	if setter.Type().NumIn() != 1 || setter.Type().NumOut() != 1 {
		return request, fmt.Errorf("generated body setter %s has unexpected signature", name)
	}
	value, err := convertBody(raw, setter.Type().In(0))
	if err != nil {
		return request, err
	}
	return setter.Call([]reflect.Value{value})[0], nil
}

func convertParameter(raw json.RawMessage, target reflect.Type) (reflect.Value, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var document any
	if err := decoder.Decode(&document); err != nil {
		return reflect.Value{}, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return reflect.Value{}, errors.New("trailing JSON value")
		}
		return reflect.Value{}, err
	}
	if err := validateParameterValue(document, target); err != nil {
		return reflect.Value{}, err
	}
	holder := reflect.New(target)
	if err := json.Unmarshal(raw, holder.Interface()); err != nil {
		return reflect.Value{}, err
	}
	return holder.Elem(), nil
}

func convertBody(raw json.RawMessage, target reflect.Type) (reflect.Value, error) {
	if !json.Valid(raw) {
		return reflect.Value{}, errors.New("body is not valid JSON")
	}
	holder := reflect.New(target)
	if err := json.Unmarshal(raw, holder.Interface()); err != nil {
		return reflect.Value{}, err
	}
	return holder.Elem(), nil
}

func validateParameterValue(value any, target reflect.Type) error {
	if target.Kind() == reflect.Pointer {
		if value == nil {
			return nil
		}
		return validateParameterValue(value, target.Elem())
	}
	if value == nil {
		return fmt.Errorf("JSON null is not valid for nonnullable %s", target)
	}
	switch target.Kind() {
	case reflect.Invalid:
		return fmt.Errorf("invalid generated parameter type %s", target)
	case reflect.String:
		return requireParameterType[string](value, "string", target)
	case reflect.Bool:
		return requireParameterType[bool](value, "boolean", target)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64:
		return requireParameterType[json.Number](value, "number", target)
	case reflect.Complex64, reflect.Complex128:
		return fmt.Errorf("complex generated parameter type %s is unsupported", target)
	case reflect.Slice, reflect.Array:
		return validateParameterItems(value, target)
	case reflect.Map:
		return validateParameterMap(value, target)
	case reflect.Struct:
		if target.PkgPath() != "time" || target.Name() != "Time" {
			return fmt.Errorf("unsupported generated parameter struct %s", target)
		}
		return requireParameterType[string](value, "RFC3339 string", target)
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Pointer, reflect.UnsafePointer:
		return fmt.Errorf("unsupported generated parameter kind %s for %s", target.Kind(), target)
	default:
		// Fail closed if a future Go release adds a reflect.Kind.
		return fmt.Errorf("unrecognized generated parameter kind %s for %s", target.Kind(), target)
	}
}

func requireParameterType[T any](value any, jsonType string, target reflect.Type) error {
	if _, ok := value.(T); !ok {
		return fmt.Errorf("expected JSON %s for %s", jsonType, target)
	}
	return nil
}

func validateParameterItems(value any, target reflect.Type) error {
	items, ok := value.([]any)
	if !ok {
		return fmt.Errorf("expected JSON array for %s", target)
	}
	for index, item := range items {
		if err := validateParameterValue(item, target.Elem()); err != nil {
			return fmt.Errorf("element %d: %w", index, err)
		}
	}
	return nil
}

func validateParameterMap(value any, target reflect.Type) error {
	entries, ok := value.(map[string]any)
	if !ok {
		return fmt.Errorf("expected JSON object for %s", target)
	}
	for key, item := range entries {
		if err := validateParameterValue(item, target.Elem()); err != nil {
			return fmt.Errorf("map value %q: %w", key, err)
		}
	}
	return nil
}

func classify(
	values []reflect.Value,
	binaryResponse bool,
	result protocol.ExecutionResult,
) (protocol.ExecutionResult, error) {
	if len(values) < 2 {
		return result, &InfrastructureError{Err: fmt.Errorf("Execute returned %d values, want at least 2", len(values))}
	}
	errorValue := values[len(values)-1]
	responseValue := values[len(values)-2]
	var response *http.Response
	if !responseValue.IsNil() {
		var ok bool
		response, ok = responseValue.Interface().(*http.Response)
		if !ok {
			return result, &InfrastructureError{Err: errors.New("Execute did not return *http.Response before error")}
		}
	}
	if response != nil {
		result.ResponseMetadata = &protocol.ResponseMetadata{
			StatusCode: response.StatusCode,
			Status:     response.Status,
			Headers:    map[string][]string(response.Header),
		}
	}
	if !errorValue.IsNil() {
		generatedErr, ok := errorValue.Interface().(error)
		if !ok {
			return result, &InfrastructureError{Err: errors.New("Execute error result does not implement error")}
		}
		if errors.Is(generatedErr, safety.ErrRedirectForbidden) || errors.Is(generatedErr, safety.ErrBodyLimit) {
			return result, &InfrastructureError{Err: fmt.Errorf("generated transport failure: %w", generatedErr)}
		}
		if response == nil || !isGeneratedError(generatedErr) {
			return result, &InfrastructureError{Err: fmt.Errorf("generated transport failure: %w", generatedErr)}
		}
		message := generatedErr.Error()
		result.Error = &message
		result.GeneratedError = errorDetails(generatedErr, response)
		return result, nil
	}
	if len(values) == 3 {
		raw, err := marshalResultValue(values[0].Interface(), binaryResponse)
		if err != nil {
			return result, &InfrastructureError{Err: fmt.Errorf("marshal generated result: %w", err)}
		}
		result.Parsed = raw
	}
	return result, nil
}

func isGeneratedError(err error) bool {
	type bodyError interface {
		error
		Body() []byte
	}
	var withBody bodyError
	return errors.As(err, &withBody)
}

func marshalResultValue(value any, binaryResponse bool) ([]byte, error) {
	if !binaryResponse {
		return json.Marshal(value)
	}
	var rawBytes []byte
	switch typed := value.(type) {
	case string:
		rawBytes = []byte(typed)
	case []byte:
		rawBytes = typed
	default:
		return nil, fmt.Errorf("unsupported binary result type %T", value)
	}
	return json.Marshal(protocol.BinaryResult{
		Encoding: "base64",
		Data:     base64.StdEncoding.EncodeToString(rawBytes),
	})
}

func errorDetails(err error, response *http.Response) *protocol.GeneratedError {
	details := &protocol.GeneratedError{
		Kind: "api", Message: err.Error(), StatusCode: response.StatusCode,
		Status: response.Status, ContentType: response.Header.Get("Content-Type"),
	}
	if response.StatusCode < 300 {
		details.Kind = "decode"
	}
	type bodyError interface{ Body() []byte }
	if withBody, ok := err.(bodyError); ok {
		body := withBody.Body()
		if json.Valid(body) {
			details.Body = append(json.RawMessage(nil), body...)
		} else if len(body) != 0 {
			details.BodyText = string(body)
		}
	}
	type modelError interface{ Model() interface{} }
	if withModel, ok := err.(modelError); ok && withModel.Model() != nil {
		if model, marshalErr := json.Marshal(withModel.Model()); marshalErr == nil {
			details.Model = model
		}
	}
	return details
}
