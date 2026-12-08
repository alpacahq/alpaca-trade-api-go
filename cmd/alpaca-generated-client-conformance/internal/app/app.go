package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/alpacahq/alpaca-trade-api-go/v3/cmd/alpaca-generated-client-conformance/internal/driver"
	"github.com/alpacahq/alpaca-trade-api-go/v3/cmd/alpaca-generated-client-conformance/internal/protocol"
	"github.com/alpacahq/alpaca-trade-api-go/v3/cmd/alpaca-generated-client-conformance/internal/registry"
	"github.com/alpacahq/alpaca-trade-api-go/v3/cmd/alpaca-generated-client-conformance/internal/safety"
)

const (
	codeInvalidCLI       = "invalid-cli"
	codeInvalidInput     = "invalid-input"
	codeUnknownOperation = "unknown-operation"
	codeInfrastructure   = "infrastructure"
)

type commandOptions struct {
	api      protocol.API
	baseURL  string
	caseFile string
	list     bool
}

type diagnosticError struct {
	api         protocol.API
	operationID protocol.OperationID
	code        string
	exitCode    int
	err         error
}

func (e *diagnosticError) Error() string {
	return e.err.Error()
}

func (e *diagnosticError) Unwrap() error {
	return e.err
}

func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	envelope, err := run(ctx, args)
	exitCode := protocol.ExitSuccess
	if err != nil {
		diagErr := asDiagnosticError(err)
		api := diagErr.api
		if !api.IsValid() {
			api = ""
		}
		code := diagErr.code
		exitCode = diagErr.exitCode
		message := diagErr.Error()
		if _, stderrErr := fmt.Fprintln(stderr, message); stderrErr != nil {
			code = codeInfrastructure
			exitCode = protocol.ExitInfra
			message = fmt.Sprintf("%s (write stderr diagnostic: %v)", message, stderrErr)
		}
		envelope = protocol.Diagnostic{
			ProtocolVersion: protocol.Version,
			Type:            "diagnostic",
			API:             api,
			OperationID:     diagErr.operationID,
			Code:            code,
			Message:         message,
			ExitCode:        exitCode,
		}
	}
	if err := json.NewEncoder(stdout).Encode(envelope); err != nil {
		// Best-effort diagnostic; stdout has already failed so ExitInfra is returned either way.
		_, _ = fmt.Fprintf(stderr, "write stdout JSON envelope: %v\n", err)
		return protocol.ExitInfra
	}
	return exitCode
}

func run(ctx context.Context, args []string) (any, error) {
	options, err := parseCommand(args)
	if err != nil {
		return nil, &diagnosticError{
			api:      options.api,
			code:     codeInvalidCLI,
			exitCode: protocol.ExitInvalid,
			err:      err,
		}
	}
	reg, err := registry.Load()
	if err != nil {
		return nil, &diagnosticError{
			api:      options.api,
			code:     codeInfrastructure,
			exitCode: protocol.ExitInfra,
			err:      err,
		}
	}
	if options.list {
		return buildOperationList(options.api, reg), nil
	}
	return executeCase(ctx, options, reg)
}

func asDiagnosticError(err error) *diagnosticError {
	var diagErr *diagnosticError
	if errors.As(err, &diagErr) {
		return diagErr
	}
	return &diagnosticError{
		code:     codeInfrastructure,
		exitCode: protocol.ExitInfra,
		err:      err,
	}
}

func parseCommand(args []string) (commandOptions, error) {
	if len(args) == 0 || args[0] != "contract" {
		return commandOptions{}, errors.New("expected subcommand: contract")
	}
	flags := flag.NewFlagSet("contract", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	api := flags.String("api", "", "trading or data")
	baseURL := flags.String("base-url", "", "loopback URL")
	caseFile := flags.String("case-json-file", "", "case JSON file")
	list := flags.Bool("list-operations", false, "list generated operations")
	if err := flags.Parse(args[1:]); err != nil {
		return commandOptions{}, err
	}
	options := commandOptions{
		api:      protocol.API(*api),
		baseURL:  *baseURL,
		caseFile: *caseFile,
		list:     *list,
	}
	if flags.NArg() != 0 {
		return options, errors.New("unexpected positional arguments")
	}
	if !options.api.IsValid() {
		return options, errors.New("--api must be trading or data")
	}
	switch {
	case options.list == (options.caseFile != ""):
		return options, errors.New(
			"exactly one of --list-operations or --case-json-file is required",
		)
	case options.list:
		if options.baseURL != "" {
			return options, errors.New(
				"--base-url is not accepted with --list-operations",
			)
		}
	default:
		if options.baseURL == "" {
			return options, errors.New("--base-url is required with --case-json-file")
		}
	}
	return options, nil
}

func buildOperationList(api protocol.API, reg registry.Registry) protocol.OperationList {
	operations := reg.ForAPI(api)
	records := make([]protocol.OperationRecord, 0, len(operations))
	pkg := generatedPackage(api)
	for _, op := range operations {
		method := protocol.GeneratedMethod{
			Package: pkg, Service: op.Service, Builder: op.BuilderMethod,
			Execute: op.ExecuteMethod,
		}
		records = append(records, protocol.OperationRecord{
			OperationID: op.OperationID, Applicable: op.Applicable, Generated: method,
			SDKMethod: pkg + "." + op.Service + "." + op.ExecuteMethod,
			Reason:    op.Reason, DecisionID: op.DecisionID,
		})
	}
	return protocol.OperationList{
		ProtocolVersion: protocol.Version, Type: "operation-list", API: api,
		RegistrySHA256: reg.SHA256, InventorySHA256: registry.InventorySHA256,
		Operations: records,
	}
}

func generatedPackage(api protocol.API) string {
	if api == protocol.APIData {
		return "marketdata"
	}
	return "trading"
}

func executeCase(
	ctx context.Context,
	options commandOptions,
	reg registry.Registry,
) (protocol.ExecutionResult, error) {
	file, err := os.Open(options.caseFile)
	if err != nil {
		return protocol.ExecutionResult{}, &diagnosticError{
			api:      options.api,
			code:     codeInvalidInput,
			exitCode: protocol.ExitInvalid,
			err:      fmt.Errorf("open case JSON: %w", err),
		}
	}
	c, decodeErr := protocol.DecodeCase(file)
	closeErr := file.Close()
	if decodeErr != nil {
		return protocol.ExecutionResult{}, &diagnosticError{
			api:      options.api,
			code:     codeInvalidInput,
			exitCode: protocol.ExitInvalid,
			err:      decodeErr,
		}
	}
	if closeErr != nil {
		return protocol.ExecutionResult{}, &diagnosticError{
			api:         options.api,
			operationID: c.OperationID,
			code:        codeInfrastructure,
			exitCode:    protocol.ExitInfra,
			err:         closeErr,
		}
	}
	op, ok := reg.Lookup(options.api, c.OperationID)
	if !ok {
		return protocol.ExecutionResult{}, &diagnosticError{
			api:         options.api,
			operationID: c.OperationID,
			code:        codeUnknownOperation,
			exitCode:    protocol.ExitUnknown,
			err:         errors.New("operationId is not registered for selected API"),
		}
	}
	if err := validateMetadata(options.api, op, c); err != nil {
		return protocol.ExecutionResult{}, &diagnosticError{
			api:         options.api,
			operationID: c.OperationID,
			code:        codeInvalidInput,
			exitCode:    protocol.ExitInvalid,
			err:         err,
		}
	}
	endpoint, err := safety.NewEndpoint(options.baseURL)
	if err != nil {
		return protocol.ExecutionResult{}, &diagnosticError{
			api:         options.api,
			operationID: c.OperationID,
			code:        codeInvalidCLI,
			exitCode:    protocol.ExitInvalid,
			err:         err,
		}
	}
	result, err := driver.Execute(ctx, options.api, endpoint, op, c)
	if err != nil {
		var invalid *driver.InvalidInputError
		if errors.As(err, &invalid) {
			return protocol.ExecutionResult{}, &diagnosticError{
				api:         options.api,
				operationID: c.OperationID,
				code:        codeInvalidInput,
				exitCode:    protocol.ExitInvalid,
				err:         invalid,
			}
		}
		return protocol.ExecutionResult{}, &diagnosticError{
			api:         options.api,
			operationID: c.OperationID,
			code:        codeInfrastructure,
			exitCode:    protocol.ExitInfra,
			err:         err,
		}
	}
	return result, nil
}

func validateMetadata(api protocol.API, op registry.Operation, c protocol.CaseInput) error {
	if c.Method != "" && c.Method != op.Method {
		return fmt.Errorf("method metadata is %q, want %q", c.Method, op.Method)
	}
	if c.Path != "" && c.Path != op.Path {
		return fmt.Errorf("path metadata is %q, want %q", c.Path, op.Path)
	}
	specVersion, ok := registry.SpecVersion(api)
	if !ok {
		return fmt.Errorf("no specification version for API %q", api)
	}
	if c.SpecVersion != "" && c.SpecVersion != specVersion {
		return fmt.Errorf("spec_version metadata is %q, want %q", c.SpecVersion, specVersion)
	}
	endpointVersion := registry.EndpointVersion(op.Path)
	if c.EndpointVersion != "" && c.EndpointVersion != endpointVersion {
		return fmt.Errorf("endpoint_version metadata is %q, want %q", c.EndpointVersion, endpointVersion)
	}
	return nil
}
