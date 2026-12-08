package driver

import (
	"context"
	"reflect"
	"strings"
	"testing"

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
