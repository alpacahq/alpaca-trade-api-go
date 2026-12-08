//nolint:goconst,lll // Mutation definitions intentionally preserve exact source snippets.
package wire

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

type sourceMutation struct {
	ID       string
	Path     string
	Old      string
	New      string
	Replace  int
	Detector string
}

func sourceMutations() []sourceMutation {
	return []sourceMutation{
		{"WIRE-SRC-METHOD", "internal/generated/trading/api_orders.go", "http.MethodPost", "http.MethodGet", 1, "PostOrder method/path mismatch"},
		{
			"WIRE-SRC-PATH",
			"internal/generated/trading/api_orders.go",
			"localBasePath, err := a.client.cfg.ServerURLWithContext(r.ctx, \"OrdersAPIService.PostOrder\")\n" +
				"\tif err != nil {\n" +
				"\t\treturn localVarReturnValue, nil, &GenericOpenAPIError{error: err.Error()}\n" +
				"\t}\n\n" +
				"\tlocalVarPath := localBasePath + \"/v2/orders\"",
			"localBasePath, err := a.client.cfg.ServerURLWithContext(r.ctx, \"OrdersAPIService.PostOrder\")\n" +
				"\tif err != nil {\n" +
				"\t\treturn localVarReturnValue, nil, &GenericOpenAPIError{error: err.Error()}\n" +
				"\t}\n\n" +
				"\tlocalVarPath := localBasePath + \"/v2/orders-mutant\"",
			1,
			"PostOrder method/path mismatch",
		},
		{"WIRE-SRC-MARKET-DATA-METHOD", "internal/generated/marketdata/api_stock.go", "http.MethodGet", "http.MethodPost", 1, "independent specification mismatch"},
		{"WIRE-SRC-MARKET-DATA-PATH", "internal/generated/marketdata/api_stock.go", `localBasePath + "/v2/stocks/{symbol}/auctions"`, `localBasePath + "/v2/stocks/{symbol}/auctions-mutant"`, 1, "independent specification mismatch"},
		{"WIRE-SRC-QUERY-NAME", "internal/generated/trading/api_orders.go", `"direction", r.direction`, `"direction_mutant", r.direction`, 1, "query direction mismatch"},
		{"WIRE-SRC-QUERY-LOCATION", "internal/generated/trading/api_orders.go", `parameterAddToHeaderOrQuery(localVarQueryParams, "direction", r.direction, "form", "")`, `parameterAddToHeaderOrQuery(localVarHeaderParams, "direction", r.direction, "simple", "")`, 1, "query direction mismatch"},
		{"WIRE-SRC-COLLECTION", "internal/generated/trading/api_orders.go", `for i := 0; i < s.Len(); i++`, `for i := 0; i < 1; i++`, 1, "query asset_class mismatch"},
		{"WIRE-SRC-AUTH", "internal/generated/trading/api_orders.go", `localVarHeaderParams["APCA-API-KEY-ID"] = key`, `localVarHeaderParams["APCA-API-KEY-ID-MUTANT"] = key`, 0, "auth mismatch"},
		{"WIRE-SRC-BODY", "internal/generated/trading/api_orders.go", `localVarPostBody = r.createOrderRequest`, `localVarPostBody = nil`, 1, "unexpected end of JSON input"},
		{"WIRE-SRC-ENUM", "internal/generated/trading/model_order_status.go", "*v = enumTypeValue\n\treturn nil", `return fmt.Errorf("wire mutant rejects unknown enum")`, 1, "wire mutant rejects unknown enum"},
		{"WIRE-SRC-ANYOF-CAPTURE", "internal/generated/trading/model_get_account_activities_200_response_inner.go", `dst.raw = append(dst.raw[:0], data...)`, `dst.raw = nil`, 0, "anyOf RawJSON"},
		{"WIRE-SRC-ANYOF-COPY", "internal/generated/trading/model_get_account_activities_200_response_inner.go", `return append([]byte(nil), src.raw...)`, `return src.raw`, 1, "anyOf RawJSON did not return an independent exact copy"},
		{"WIRE-SRC-ANYOF-MARSHAL", "internal/generated/trading/model_get_account_activities_200_response_inner.go", `return src.RawJSON(), nil`, `return []byte("{}"), nil`, 1, "parsed generated result lacks type"},
		{"WIRE-SRC-ONEOF-CAPTURE", "internal/generated/trading/model_position_closed_response_body.go", `dst.raw = append(dst.raw[:0], data...)`, `dst.raw = nil`, 1, "did not retain exact raw JSON"},
		{"WIRE-SRC-ONEOF-COPY", "internal/generated/trading/model_position_closed_response_body.go", `return append([]byte(nil), src.raw...)`, `return src.raw`, 1, "RawJSON exposed mutable storage"},
		{"WIRE-SRC-ONEOF-MARSHAL", "internal/generated/trading/model_position_closed_response_body.go", `return src.RawJSON(), nil`, `return []byte("{}"), nil`, 1, "exact raw round trip changed"},
		{"WIRE-SRC-ONEOF-REQUIRED-FIELDS", "internal/generated/trading/model_position_closed_response_body.go", "if _, present := input[key]; !present {\n\t\t\treturn false\n\t\t}", "if _, present := input[key]; !present {\n\t\t\tcontinue\n\t\t}", 1, "retained the wrong oneOf branch set"},
		{"WIRE-SRC-ONEOF-ZERO", "internal/generated/trading/model_position_closed_response_body.go", `if match >= 1 {`, `if match >= 0 {`, 1, "WIRE-FOCUSED-ONEOF-ZERO-MATCH accepted"},
		{"WIRE-SRC-ONEOF-METADATA", "internal/generated/trading/model_position_closed_response_body.go", `return append([]string(nil), src.matchedSchemas...)`, `return nil`, 1, "did not expose a matched branch"},
		{"WIRE-SRC-ONEOF-AMBIGUITY", "internal/generated/trading/model_position_closed_response_body.go", `return len(src.matchedSchemas) > 1`, `return len(src.matchedSchemas) >= 1`, 1, "ambiguity metadata changed"},
		{"WIRE-SRC-NULLABLE", "internal/generated/trading/model_order.go", `if o.Legs != nil {`, `if true {`, 1, "nullable collection omission mismatch"},
		{"WIRE-SRC-REQUIRED", "internal/generated/trading/model_account.go", "*o = Account(varAccount)", `return fmt.Errorf("wire mutant required rejection")`, 1, "wire mutant required rejection"},
		{"WIRE-SRC-ADDITIONAL", "internal/generated/trading/model_create_order_request.go", `o.AdditionalProperties = additionalProperties`, `o.AdditionalProperties = nil`, 1, "additional property was lost"},
		{"WIRE-SRC-DECIMAL", "internal/generated/trading/model_create_order_request.go", `toSerialize["limit_price"] = o.LimitPrice`, `toSerialize["limit_price"] = "0"`, 1, "decimal string was not exact"},
		{"WIRE-SRC-ERROR-BODY", "internal/generated/trading/api_accounts.go", "body:  localVarBody,", "body:  nil,", 1, "GenericOpenAPIError raw body lost"},
		{"WIRE-SRC-ERROR-TYPE", "internal/generated/trading/api_accounts.go", `return localVarReturnValue, localVarHTTPResponse, newErr`, `_ = newErr
		return localVarReturnValue, localVarHTTPResponse, &url.Error{Op: "wire", URL: localVarPath, Err: context.Canceled}`, 1, "GenericOpenAPIError raw body lost"},
		{"WIRE-SRC-REPLAY", "internal/generated/trading/api_accounts.go", `localVarHTTPResponse.Body = io.NopCloser(bytes.NewBuffer(localVarBody))`, `localVarHTTPResponse.Body = io.NopCloser(bytes.NewBuffer(nil))`, 1, "response body replay failed"},
		{"WIRE-SRC-HEADER", "internal/generated/trading/api_accounts.go", `return localVarReturnValue, localVarHTTPResponse, nil`, "localVarHTTPResponse.Header = nil\n\treturn localVarReturnValue, localVarHTTPResponse, nil", 1, "typed success fixture failed"},
	}
}

func (r *runner) qualifySourceMutations() ([]mutationResult, error) {
	if os.Getenv("WIRE_MUTATION_PROBE") == "1" {
		return nil, nil
	}
	results := make([]mutationResult, 0, len(sourceMutations()))
	for _, mutation := range sourceMutations() {
		result, err := r.qualifySourceMutation(mutation)
		if err != nil {
			return nil, err
		}
		results = append(results, result)
	}
	return results, nil
}

func (r *runner) qualifySourceMutation(mutation sourceMutation) (mutationResult, error) {
	originalPath := filepath.Join(r.repo, mutation.Path)
	original, err := os.ReadFile(originalPath)
	if err != nil {
		return mutationResult{}, err
	}
	mutant, applied := replaceOccurrence(original, []byte(mutation.Old), []byte(mutation.New), mutation.Replace)
	if !applied {
		return mutationResult{}, fmt.Errorf("%s source replacement did not apply", mutation.ID)
	}
	temp, err := os.MkdirTemp("", "alpaca-wire-overlay-")
	if err != nil {
		return mutationResult{}, err
	}
	defer func() { _ = os.RemoveAll(temp) }()
	mutantPath := filepath.Join(temp, filepath.Base(mutation.Path))
	// #nosec G703 -- mutantPath is joined under MkdirTemp using filepath.Base of a fixed source mutation path.
	if err := os.WriteFile(mutantPath, mutant, 0o600); err != nil {
		return mutationResult{}, err
	}
	overlay := map[string]interface{}{"Replace": map[string]string{originalPath: mutantPath}}
	overlayData, err := json.Marshal(overlay)
	if err != nil {
		return mutationResult{}, fmt.Errorf("%s marshal overlay: %w", mutation.ID, err)
	}
	overlayPath := filepath.Join(temp, "overlay.json")
	if err := os.WriteFile(overlayPath, overlayData, 0o600); err != nil {
		return mutationResult{}, err
	}
	// #nosec G204 -- currentGoExecutable resolves the local Go toolchain and overlayPath is created in MkdirTemp above.
	command := exec.Command(currentGoExecutable(), "test", "-count=1", "-run", "^TestMutationProbe$",
		"-overlay", overlayPath, "./wire")
	command.Dir = filepath.Join(r.repo, "tools", "generated-sdk")
	command.Env = append(os.Environ(),
		"WIRE_MUTATION_PROBE=1", "WIRE_MUTATION_ID="+mutation.ID, "WIRE_MUTATION_DETECTOR="+mutation.Detector)
	output, runErr := command.CombinedOutput()
	killedMarker := "WIRE-MUTATION-KILLED:" + mutation.ID + ":" + mutation.Detector
	if runErr == nil {
		return mutationResult{}, fmt.Errorf("%s mutation survived:\n%s", mutation.ID, output)
	}
	if !bytes.Contains(output, []byte(killedMarker)) {
		return mutationResult{}, fmt.Errorf("%s invalid mutation run: %w\n%s", mutation.ID, runErr, output)
	}
	logicalOverlay, err := canonicalJSON(map[string]interface{}{
		"source": mutation.Path, "mutant_sha256": digest(mutant),
	})
	if err != nil {
		return mutationResult{}, fmt.Errorf("%s marshal logical overlay: %w", mutation.ID, err)
	}
	return mutationResult{
		ID: mutation.ID, Kind: "source-producer", Status: "killed",
		Detector: mutation.Detector, AppliedInputSHA256: digest(mutant),
		Reason: fmt.Sprintf(
			"source=%s original_sha256=%s mutant_sha256=%s overlay_sha256=%s detector=%s",
			mutation.Path, digest(original), digest(mutant), digest(logicalOverlay), mutation.Detector,
		),
	}, nil
}

func replaceOccurrence(source, old, replacement []byte, occurrence int) ([]byte, bool) {
	if occurrence == 0 {
		if !bytes.Contains(source, old) {
			return nil, false
		}
		return bytes.ReplaceAll(source, old, replacement), true
	}
	offset := 0
	for index := 1; index <= occurrence; index++ {
		found := bytes.Index(source[offset:], old)
		if found < 0 {
			return nil, false
		}
		offset += found
		if index == occurrence {
			result := append([]byte(nil), source[:offset]...)
			result = append(result, replacement...)
			result = append(result, source[offset+len(old):]...)
			return result, true
		}
		offset += len(old)
	}
	return nil, false
}

func detectorMatches(err error, detector string) bool {
	return err != nil && strings.Contains(err.Error(), detector)
}

func currentGoExecutable() string {
	if goRoot := os.Getenv("GOROOT"); goRoot != "" {
		candidate := filepath.Join(goRoot, "bin", goExecutableName())
		// #nosec G703 -- candidate inspects the active GOROOT toolchain binary path.
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			return candidate
		}
	}
	return goExecutableName()
}

func goExecutableName() string {
	if runtime.GOOS == "windows" {
		return "go.exe"
	}
	return "go"
}
