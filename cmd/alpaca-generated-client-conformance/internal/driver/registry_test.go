package driver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/alpacahq/alpaca-trade-api-go/v3/cmd/alpaca-generated-client-conformance/internal/protocol"
	"github.com/alpacahq/alpaca-trade-api-go/v3/cmd/alpaca-generated-client-conformance/internal/registry"
	md "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/marketdata"
	tr "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
)

//nolint:gocognit // Keeping every reflection assertion local makes all 100 mappings auditable.
func TestEveryRegistryIdentityResolvesToGeneratedMethods(t *testing.T) {
	t.Parallel()
	reg, err := registry.Load()
	if err != nil {
		t.Fatal(err)
	}
	clients := map[registry.API]reflect.Value{
		registry.APITrading:    reflect.ValueOf(tr.NewAPIClient(tr.NewConfiguration())),
		registry.APIMarketData: reflect.ValueOf(md.NewAPIClient(md.NewConfiguration())),
	}
	for _, op := range reg.Operations {
		t.Run(string(op.API)+"/"+string(op.OperationID), func(t *testing.T) {
			t.Parallel()
			client := clients[op.API]
			serviceName := strings.TrimSuffix(op.Service, "Service")
			service := client.Elem().FieldByName(serviceName)
			if !service.IsValid() || service.IsNil() {
				t.Fatalf("service field %s is missing", serviceName)
			}
			builder := service.MethodByName(op.BuilderMethod)
			if !builder.IsValid() {
				t.Fatalf("builder %s is missing", op.BuilderMethod)
			}
			pathNames := builderParameterNames(op)
			if builder.Type().NumIn() != 1+len(pathNames) {
				t.Fatalf("builder inputs=%d, mapped inputs=%d", builder.Type().NumIn(), 1+len(pathNames))
			}
			args := []reflect.Value{reflect.ValueOf(context.Background())}
			for i := 1; i < builder.Type().NumIn(); i++ {
				args = append(args, reflect.Zero(builder.Type().In(i)))
			}
			request := builder.Call(args)[0]
			if !request.MethodByName("Execute").IsValid() {
				t.Fatal("request Execute method is missing")
			}
			if !service.MethodByName(op.ExecuteMethod).IsValid() {
				t.Fatalf("service execute method %s is missing", op.ExecuteMethod)
			}
			for _, parameter := range op.Parameters {
				if parameter.BindingType == "setter" && !request.MethodByName(parameter.PublicBinding).IsValid() {
					t.Fatalf("setter %s for %s is missing", parameter.PublicBinding, parameter.Name)
				}
			}
			if op.Body != nil && !request.MethodByName(op.Body.PublicBinding).IsValid() {
				t.Fatalf("body setter %s is missing", op.Body.PublicBinding)
			}
		})
	}
}

type syntheticModelError struct {
	body  []byte
	model any
}

func (e syntheticModelError) Error() string { return "synthetic api error" }
func (e syntheticModelError) Body() []byte  { return e.body }
func (e syntheticModelError) Model() any    { return e.model }

func TestClassifyReturnsInfrastructureErrorOnUnmarshalableErrorModel(t *testing.T) {
	t.Parallel()
	resp := &http.Response{
		StatusCode: http.StatusBadRequest,
		Status:     "400 Bad Request",
		Header:     http.Header{"Content-Type": []string{"application/json"}},
	}
	var generatedErr error = syntheticModelError{
		body:  []byte(`{"message":"bad"}`),
		model: make(chan int),
	}
	values := []reflect.Value{
		reflect.ValueOf(resp),
		reflect.ValueOf(&generatedErr).Elem(),
	}
	got, err := classify(values, false, protocol.ExecutionResult{})
	var infraErr *InfrastructureError
	if !errors.As(err, &infraErr) {
		t.Fatalf("classify error = %T (%v), want *InfrastructureError", err, err)
	}
	if !strings.Contains(err.Error(), "marshal generated error model") {
		t.Fatalf("classify error = %q, want marshal generated error model context", err.Error())
	}
	if got.Error != nil || got.GeneratedError != nil {
		t.Fatalf("classify mutated result on marshal failure: error=%v details=%v", got.Error, got.GeneratedError)
	}
}

func TestWrappedGeneratedErrorPreservesBodyAndModel(t *testing.T) {
	t.Parallel()
	resp := &http.Response{
		StatusCode: http.StatusBadRequest,
		Status:     "400 Bad Request",
		Header:     http.Header{"Content-Type": []string{"application/json"}},
	}
	wrapped := fmt.Errorf("wrapped: %w", syntheticModelError{
		body:  []byte(`{"code":40010001,"message":"invalid"}`),
		model: map[string]any{"code": 40010001},
	})
	if !isGeneratedError(wrapped) {
		t.Fatal("isGeneratedError returned false for wrapped generated error")
	}
	details, err := errorDetails(wrapped, resp)
	if err != nil {
		t.Fatalf("errorDetails returned error: %v", err)
	}
	if string(details.Body) != `{"code":40010001,"message":"invalid"}` {
		t.Fatalf("details.Body = %s, want JSON body", details.Body)
	}
	if string(details.Model) != `{"code":40010001}` {
		t.Fatalf("details.Model = %s, want marshaled model", details.Model)
	}
}
