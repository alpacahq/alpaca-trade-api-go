package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/alpacahq/alpaca-trade-api-go/v3/cmd/alpaca-generated-conformance/internal/protocol"

	"github.com/alpacahq/alpaca-trade-api-go/v3/cmd/alpaca-generated-conformance/internal/driver"
	"github.com/alpacahq/alpaca-trade-api-go/v3/cmd/alpaca-generated-conformance/internal/registry"
	"github.com/alpacahq/alpaca-trade-api-go/v3/cmd/alpaca-generated-conformance/internal/safety"
)

type commandOptions struct {
	api      string
	baseURL  string
	caseFile string
	list     bool
}

type diagnosticEmitter func(api, operationID, code, message string, exit int) int

func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	emit := func(api, operationID, code, message string, exit int) int {
		fmt.Fprintln(stderr, message)
		if api != protocol.APITrading && api != protocol.APIData {
			api = ""
		}
		return writeEnvelope(stdout, stderr, protocol.Diagnostic{
			ProtocolVersion: protocol.Version, Type: "diagnostic", API: api,
			OperationID: operationID, Code: code, Message: message, ExitCode: exit,
		}, exit)
	}
	options, err := parseCommand(args)
	if err != nil {
		return emit(options.api, "", "invalid-cli", err.Error(), protocol.ExitInvalid)
	}
	reg, err := registry.Load()
	if err != nil {
		return emit(options.api, "", "infrastructure", err.Error(), protocol.ExitInfra)
	}
	if options.list {
		return writeOperationList(stdout, stderr, options.api, reg)
	}
	return executeCase(ctx, stdout, stderr, options, reg, emit)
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
	options := func() commandOptions {
		return commandOptions{
			api: *api, baseURL: *baseURL, caseFile: *caseFile, list: *list,
		}
	}
	if flags.NArg() != 0 {
		return options(), errors.New("unexpected positional arguments")
	}
	if *api != protocol.APITrading && *api != protocol.APIData {
		return options(), errors.New("--api must be trading or data")
	}
	if *list == (*caseFile != "") {
		return options(), errors.New(
			"exactly one of --list-operations or --case-json-file is required",
		)
	}
	if *list && *baseURL != "" {
		return options(), errors.New(
			"--base-url is not accepted with --list-operations",
		)
	}
	if !*list && *baseURL == "" {
		return options(), errors.New("--base-url is required with --case-json-file")
	}
	return options(), nil
}

func writeOperationList(
	stdout io.Writer,
	stderr io.Writer,
	api string,
	reg registry.Registry,
) int {
	operations := reg.ForAPI(api)
	records := make([]protocol.OperationRecord, 0, len(operations))
	for _, op := range operations {
		pkg := generatedPackage(api)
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
	return writeEnvelope(stdout, stderr, protocol.OperationList{
		ProtocolVersion: protocol.Version, Type: "operation-list", API: api,
		RegistrySHA256: reg.SHA256, InventorySHA256: registry.InventorySHA256,
		Operations: records,
	}, protocol.ExitSuccess)
}

func generatedPackage(api string) string {
	if api == protocol.APIData {
		return "marketdata"
	}
	return "trading"
}

func executeCase(
	ctx context.Context,
	stdout io.Writer,
	stderr io.Writer,
	options commandOptions,
	reg registry.Registry,
	emit diagnosticEmitter,
) int {
	file, err := os.Open(options.caseFile)
	if err != nil {
		return emit(
			options.api, "", "invalid-input",
			fmt.Sprintf("open case JSON: %v", err), protocol.ExitInvalid,
		)
	}
	c, decodeErr := protocol.DecodeCase(file)
	closeErr := file.Close()
	if decodeErr != nil {
		return emit(options.api, "", "invalid-input", decodeErr.Error(), protocol.ExitInvalid)
	}
	if closeErr != nil {
		return emit(
			options.api, c.OperationID, "infrastructure",
			closeErr.Error(), protocol.ExitInfra,
		)
	}
	op, ok := reg.Lookup(options.api, c.OperationID)
	if !ok {
		return emit(
			options.api, c.OperationID, "unknown-operation",
			"operationId is not registered for selected API", protocol.ExitUnknown,
		)
	}
	if err := validateMetadata(options.api, op, c); err != nil {
		return emit(
			options.api, c.OperationID, "invalid-input",
			err.Error(), protocol.ExitInvalid,
		)
	}
	endpoint, err := safety.NewEndpoint(options.baseURL)
	if err != nil {
		return emit(
			options.api, c.OperationID, "invalid-cli",
			err.Error(), protocol.ExitInvalid,
		)
	}
	result, err := driver.Execute(ctx, options.api, endpoint, op, c)
	if err != nil {
		var invalid *driver.InvalidInputError
		if errors.As(err, &invalid) {
			return emit(
				options.api, c.OperationID, "invalid-input",
				invalid.Error(), protocol.ExitInvalid,
			)
		}
		return emit(
			options.api, c.OperationID, "infrastructure",
			err.Error(), protocol.ExitInfra,
		)
	}
	return writeEnvelope(stdout, stderr, result, protocol.ExitSuccess)
}

func validateMetadata(api string, op registry.Operation, c protocol.CaseInput) error {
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

func writeEnvelope(stdout, stderr io.Writer, value any, nominalExit int) int {
	if err := json.NewEncoder(stdout).Encode(value); err != nil {
		fmt.Fprintf(stderr, "write stdout JSON envelope: %v\n", err)
		return protocol.ExitInfra
	}
	return nominalExit
}
