package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/alpacahq/alpaca-trade-api-go/v3/cmd/alpaca-generated-client-conformance/internal/protocol"
	"github.com/alpacahq/alpaca-trade-api-go/v3/cmd/alpaca-generated-client-conformance/internal/registry"
)

//nolint:gocognit // Explicit per-record assertions are easier to audit than hidden helpers.
func TestOperationListsAreCompleteAndExposeExactSSEExclusions(t *testing.T) {
	reg, err := registry.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, api := range []protocol.API{protocol.APITrading, protocol.APIData} {
		want := len(reg.ForAPI(api))
		t.Run(string(api), func(t *testing.T) {
			code, stdout, stderr := invoke(t, string(api), "", nil, true)
			if code != 0 || stderr != "" {
				t.Fatalf("code=%d stderr=%q", code, stderr)
			}
			var list protocol.OperationList
			decodeOne(t, stdout, &list)
			if len(list.Operations) != want {
				t.Fatalf("operation count is %d, want %d", len(list.Operations), want)
			}
			notApplicable := 0
			for _, op := range list.Operations {
				if op.SDKMethod == "" || op.Generated.Execute == "" {
					t.Fatalf("missing generated identity: %+v", op)
				}
				if !op.Applicable {
					notApplicable++
					if op.DecisionID != "ADR6" || !strings.Contains(op.Reason, "streaming") {
						t.Fatalf("bad not-applicable record: %+v", op)
					}
				}
			}
			if notApplicable != 1 {
				t.Fatalf("not-applicable count is %d", notApplicable)
			}
		})
	}
}

func TestTradingPathHeaderBodyAndTypedResult(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/locates" {
			t.Errorf("request is %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Idempotency-Key") != "conformance-case" {
			t.Errorf("idempotency header is %q", r.Header.Get("Idempotency-Key"))
		}
		if r.Header.Get("APCA-API-KEY-ID") != "stage2-nonproduction-key" {
			t.Errorf("auth key is %q", r.Header.Get("APCA-API-KEY-ID"))
		}
		body, _ := io.ReadAll(r.Body)
		var got map[string]any
		_ = json.Unmarshal(body, &got)
		if got["symbol"] != "TSLA" || got["qty"] != float64(100) {
			t.Errorf("body is %s", body)
		}
		w.Header().Set("Content-Type", "application/json")
		response := `{"all_or_none":false,"created_at":"2026-01-01T00:00:00Z",` +
			`"id":"locate-id","requested_qty":100,"status":"requested","symbol":"TSLA"}`
		_, _ = io.WriteString(w, response)
	}))
	defer server.Close()
	input := map[string]any{
		"operationId": "createLocates",
		"input": map[string]any{
			"header": map[string]any{"Idempotency-Key": "conformance-case"},
			"body":   map[string]any{"symbol": "TSLA", "qty": 100, "all_or_none": false},
		},
	}
	code, stdout, stderr := invoke(t, "trading", server.URL, input, false)
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stderr=%s stdout=%s", code, stderr, stdout)
	}
	var result protocol.ExecutionResult
	decodeOne(t, stdout, &result)
	if !result.Invoked || result.SDKMethod != "trading.LocatesAPIService.CreateLocatesExecute" {
		t.Fatalf("unexpected identity: %+v", result)
	}
	var parsed map[string]any
	if err := json.Unmarshal(result.Parsed, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["id"] != "locate-id" || parsed["symbol"] != "TSLA" {
		t.Fatalf("parsed result is %s", result.Parsed)
	}
}

func TestDataQueryAuthAndRawGeneratedModelJSON(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://192.0.2.1:9")
	t.Setenv("APCA_API_KEY_ID", "ambient-key-must-not-be-used")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/stocks/trades/latest" || r.URL.Query().Get("symbols") != "AAPL,TSLA" {
			t.Errorf("request URL is %s", r.URL.String())
		}
		if r.Header.Get("APCA-API-KEY-ID") != "stage2-nonproduction-key" {
			t.Errorf("auth key is %q", r.Header.Get("APCA-API-KEY-ID"))
		}
		w.Header().Set("Content-Type", "application/json")
		response := `{"trades":{"AAPL":{"c":[],"i":7,"p":123.5,"s":2,` +
			`"t":"2026-01-01T00:00:00Z","x":"V","z":"C",` +
			`"future_leaf":{"kept":true}}},"future_root":{"kept":true}}`
		_, _ = io.WriteString(w, response)
	}))
	defer server.Close()
	input := map[string]any{
		"operationId": "StockLatestTrades",
		"input": map[string]any{"query": map[string]any{
			"symbols": "AAPL,TSLA", "feed": "delayed_sip",
		}},
	}
	code, stdout, stderr := invoke(t, "data", server.URL, input, false)
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stderr=%s stdout=%s", code, stderr, stdout)
	}
	var result protocol.ExecutionResult
	decodeOne(t, stdout, &result)
	if result.SDKMethod != "marketdata.StockAPIService.StockLatestTradesExecute" {
		t.Fatalf("sdk method is %q", result.SDKMethod)
	}
	if !bytes.Contains(result.Parsed, []byte(`"future_root":{"kept":true}`)) ||
		!bytes.Contains(result.Parsed, []byte(`"future_leaf":{"kept":true}`)) {
		t.Fatalf("generated raw JSON was projected: %s", result.Parsed)
	}
}

func TestNoContentAndBinaryResults(t *testing.T) {
	t.Run("no-content", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v2/orders/order-id" {
				t.Errorf("path is %s", r.URL.Path)
			}
			w.WriteHeader(http.StatusNoContent)
		}))
		defer server.Close()
		input := map[string]any{
			"operationId": "deleteOrderByOrderID",
			"input": map[string]any{
				"path": map[string]any{"order_id": "order-id"},
			},
		}
		code, stdout, _ := invoke(t, "trading", server.URL, input, false)
		if code != 0 {
			t.Fatalf("code=%d stdout=%s", code, stdout)
		}
		var result protocol.ExecutionResult
		decodeOne(t, stdout, &result)
		if string(result.Parsed) != "null" || !result.Invoked {
			t.Fatalf("unexpected result: %+v", result)
		}
	})
	t.Run("binary", func(t *testing.T) {
		wantPNG := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0xff, 0x00, 0xfe}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(wantPNG)
		}))
		defer server.Close()
		input := map[string]any{"operationId": "Logos", "input": map[string]any{"path": map[string]any{"symbol": "AAPL"}}}
		code, stdout, stderr := invoke(t, "data", server.URL, input, false)
		if code != 0 || stderr != "" {
			t.Fatalf("code=%d stderr=%s", code, stderr)
		}
		var result protocol.ExecutionResult
		decodeOne(t, stdout, &result)
		var binary protocol.BinaryResult
		if err := json.Unmarshal(result.Parsed, &binary); err != nil || binary.Encoding != "base64" {
			t.Fatalf("binary result is %s, err=%v", result.Parsed, err)
		}
		gotPNG, err := base64.StdEncoding.DecodeString(binary.Data)
		if err != nil || !bytes.Equal(gotPNG, wantPNG) {
			t.Fatalf("decoded binary = %x (want %x), err=%v", gotPNG, wantPNG, err)
		}
	})
}

//nolint:gocognit // Both error media paths intentionally share one explicit audit flow.
func TestGeneratedAPIErrorsExitZeroWithStructuredDetails(t *testing.T) {
	for name, body := range map[string]string{
		"json":     `{"code":42210000,"message":"bad order"}`,
		"non-json": "upstream unavailable",
	} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				if name == "json" {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusUnprocessableEntity)
				} else {
					w.Header().Set("Content-Type", "text/plain")
					w.WriteHeader(http.StatusBadGateway)
				}
				_, _ = io.WriteString(w, body)
			}))
			defer server.Close()
			input := map[string]any{"operationId": "getAccount", "input": map[string]any{}}
			code, stdout, stderr := invoke(t, "trading", server.URL, input, false)
			if code != 0 || stderr != "" {
				t.Fatalf("code=%d stderr=%s", code, stderr)
			}
			var result protocol.ExecutionResult
			decodeOne(t, stdout, &result)
			if result.Error == nil || result.GeneratedError == nil || result.GeneratedError.Kind != "api" {
				t.Fatalf("missing structured error: %+v", result)
			}
			if name == "json" && len(result.GeneratedError.Body) == 0 {
				t.Fatal("JSON error body missing")
			}
			if name == "non-json" && result.GeneratedError.BodyText != body {
				t.Fatalf("body text is %q", result.GeneratedError.BodyText)
			}
			if calls.Load() != 1 {
				t.Fatalf("generated client made %d attempts, want exactly one", calls.Load())
			}
		})
	}
}

func TestSSEExclusionsSuppressTransport(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		calls.Add(1)
	}))
	defer server.Close()
	for api, operationID := range map[string]string{
		"trading": "subscribeToActivitiesSSE",
		"data":    "SubscribeToCorporateActionsEventsSSE",
	} {
		input := map[string]any{"operationId": operationID, "input": map[string]any{}}
		code, stdout, stderr := invoke(t, api, server.URL, input, false)
		if code != 0 || stderr != "" {
			t.Fatalf("%s: code=%d stderr=%s", api, code, stderr)
		}
		var result protocol.ExecutionResult
		decodeOne(t, stdout, &result)
		if result.Invoked || result.NotApplicable == nil || result.NotApplicable.DecisionID != "ADR6" {
			t.Fatalf("%s: %+v", api, result)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("SSE exclusions made %d transport calls", calls.Load())
	}
}

func TestInputAndExitClassificationFailsClosed(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		calls.Add(1)
	}))
	defer server.Close()
	cases := []struct {
		name  string
		input string
		exit  int
		code  string
	}{
		{"unknown operation", `{"operationId":"absent","input":{}}`, 3, "unknown-operation"},
		{"missing input", `{"operationId":"getAccount"}`, 2, "invalid-input"},
		{"unknown query", `{"operationId":"getAccount","input":{"query":{"unexpected":true}}}`, 2, "invalid-input"},
		{"missing required", `{"operationId":"getOrderByOrderID","input":{}}`, 2, "invalid-input"},
		{"null required path", `{"operationId":"getOrderByOrderID","input":{"path":{"order_id":null}}}`, 2, "invalid-input"},
		{"null optional scalar", `{"operationId":"getAllOrders","input":{"query":{"limit":null}}}`, 2, "invalid-input"},
		{"range", `{"operationId":"getAllOrders","input":{"query":{"limit":999999999999999999}}}`, 2, "invalid-input"},
		{"wrong scalar type", `{"operationId":"getAllOrders","input":{"query":{"limit":"100"}}}`, 2, "invalid-input"},
		{"null required body", `{"operationId":"createLocates","input":{"body":null}}`, 2, "invalid-input"},
		{"scalar required body", `{"operationId":"createLocates","input":{"body":"invalid"}}`, 2, "invalid-input"},
		{
			"null array item",
			`{"operationId":"getAllOrders","input":{"query":{"asset_class":["us_equity",null]}}}`,
			2,
			"invalid-input",
		},
		{"wrong method", `{"operationId":"getAccount","method":"POST","input":{}}`, 2, "invalid-input"},
		{"wrong path", `{"operationId":"getAccount","path":"/v2/wrong","input":{}}`, 2, "invalid-input"},
		{"wrong spec version", `{"operationId":"getAccount","spec_version":"0","input":{}}`, 2, "invalid-input"},
		{"wrong endpoint version", `{"operationId":"getAccount","endpoint_version":"v1","input":{}}`, 2, "invalid-input"},
		{
			"unknown auth alternative",
			`{"operationId":"getAccount","auth_alternative":"oauth","input":{}}`,
			2,
			"invalid-input",
		},
		{"basic auth on trading", `{"operationId":"getAccount","auth_alternative":"basic","input":{}}`, 2, "invalid-input"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			exit, stdout, _ := invokeRaw(t, "trading", server.URL, []byte(test.input))
			if exit != test.exit {
				t.Fatalf("exit=%d stdout=%s", exit, stdout)
			}
			var diagnostic protocol.Diagnostic
			decodeOne(t, stdout, &diagnostic)
			if diagnostic.Code != test.code {
				t.Fatalf("diagnostic is %+v", diagnostic)
			}
		})
	}
	if calls.Load() != 0 {
		t.Fatalf("invalid cases made %d transport calls", calls.Load())
	}
}

func TestInvalidCLIFlagsFailClosed(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		args    []string
		wantAPI protocol.API
		wantMsg string
	}{
		{"empty args", nil, "", "expected subcommand: contract"},
		{"wrong subcommand", []string{"verify"}, "", "expected subcommand: contract"},
		{"unknown flag", []string{"contract", "--unknown"}, "", "flag provided but not defined"},
		{
			"unexpected positional",
			[]string{"contract", "--api", "trading", "--list-operations", "extra"},
			protocol.APITrading,
			"unexpected positional arguments",
		},
		{"missing api", []string{"contract", "--list-operations"}, "", "--api must be trading or data"},
		{
			"invalid api",
			[]string{"contract", "--api", "broker", "--list-operations"},
			"",
			"--api must be trading or data",
		},
		{
			"neither mode",
			[]string{"contract", "--api", "trading"},
			protocol.APITrading,
			"exactly one of --list-operations or --case-json-file is required",
		},
		{
			"both modes",
			[]string{"contract", "--api", "trading", "--list-operations", "--case-json-file", "case.json"},
			protocol.APITrading,
			"exactly one of --list-operations or --case-json-file is required",
		},
		{
			"list with base url",
			[]string{"contract", "--api", "trading", "--list-operations", "--base-url", "http://127.0.0.1:1"},
			protocol.APITrading,
			"--base-url is not accepted with --list-operations",
		},
		{
			"case without base url",
			[]string{"contract", "--api", "trading", "--case-json-file", "case.json"},
			protocol.APITrading,
			"--base-url is required with --case-json-file",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			exit := Run(context.Background(), tc.args, &stdout, &stderr)
			if exit != protocol.ExitInvalid {
				t.Fatalf("exit = %d, want %d (stdout=%s)", exit, protocol.ExitInvalid, stdout.String())
			}
			var diagnostic protocol.Diagnostic
			decodeOne(t, strings.TrimSpace(stdout.String()), &diagnostic)
			if diagnostic.API != tc.wantAPI ||
				diagnostic.Code != codeInvalidCLI ||
				diagnostic.ExitCode != protocol.ExitInvalid ||
				!strings.Contains(diagnostic.Message, tc.wantMsg) {
				t.Fatalf("diagnostic = %+v, want api=%q code=%q msg~%q", diagnostic, tc.wantAPI, codeInvalidCLI, tc.wantMsg)
			}
		})
	}
}

func TestInvalidAPIDiagnosticOmitsOutOfSchemaValue(t *testing.T) {
	t.Parallel()
	var stdout, stderr bytes.Buffer
	exit := Run(
		context.Background(),
		[]string{"contract", "--api", "broker", "--list-operations"},
		&stdout,
		&stderr,
	)
	if exit != protocol.ExitInvalid {
		t.Fatalf("exit = %d, want %d", exit, protocol.ExitInvalid)
	}
	var diagnostic protocol.Diagnostic
	decodeOne(t, strings.TrimSpace(stdout.String()), &diagnostic)
	if diagnostic.API != "" || diagnostic.Code != "invalid-cli" {
		t.Fatalf("diagnostic = %+v", diagnostic)
	}
}

func TestDataAuthAlternativesAndResponseMetadata(t *testing.T) {
	for _, test := range []struct {
		name, alternative string
		wantBasic         bool
	}{
		{"api key", "api-key", false},
		{"basic", "basic", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hasBasic := strings.HasPrefix(r.Header.Get("Authorization"), "Basic ")
				hasAPIKey := r.Header.Get("APCA-API-KEY-ID") != ""
				if hasBasic != test.wantBasic || hasAPIKey == test.wantBasic {
					t.Errorf("basic=%v api-key=%v", hasBasic, hasAPIKey)
				}
				w.Header().Set("X-RateLimit-Limit", "100")
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"bars":{}}`)
			}))
			defer server.Close()
			raw := fmt.Sprintf(
				`{"operationId":"StockLatestBars","auth_alternative":%q,"input":{"query":{"symbols":"AAPL"}}}`,
				test.alternative,
			)
			exit, stdout, _ := invokeRaw(t, "data", server.URL, []byte(raw))
			if exit != 0 {
				t.Fatalf("exit=%d stdout=%s", exit, stdout)
			}
			var result protocol.ExecutionResult
			decodeOne(t, stdout, &result)
			if result.ResponseMetadata == nil ||
				http.Header(result.ResponseMetadata.Headers).Get("X-RateLimit-Limit") != "100" {
				t.Fatalf("response metadata is %+v", result.ResponseMetadata)
			}
		})
	}
}

func TestExactOptionalMetadataReachesTransport(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{}`)
	}))
	defer server.Close()
	specVersion, ok := registry.SpecVersion(protocol.APITrading)
	if !ok {
		t.Fatal("missing trading spec version")
	}
	raw := fmt.Sprintf(
		`{"operationId":"getAccount","method":"GET","path":"/v2/account",`+
			`"spec_version":%q,"endpoint_version":"v2","input":{}}`,
		specVersion,
	)
	code, _, stderr := invokeRaw(t, "trading", server.URL, []byte(raw))
	if code != 0 || stderr != "" || calls.Load() != 1 {
		t.Fatalf("code=%d stderr=%q calls=%d", code, stderr, calls.Load())
	}
}

func TestBodyUsesGeneratedUnmarshalPolicy(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		var object map[string]any
		if err := json.Unmarshal(body, &object); err != nil {
			t.Errorf("request body: %v", err)
		}
		if object["driver_unknown"] != "preserved" || object["qty"] != float64(0) || object["symbol"] != "" {
			t.Errorf("generated body behavior was repaired: %s", body)
		}
		w.Header().Set("Content-Type", "application/json")
		response := `{"all_or_none":false,"created_at":"2026-01-01T00:00:00Z",` +
			`"id":"locate-id","requested_qty":0,"status":"requested","symbol":""}`
		_, _ = io.WriteString(w, response)
	}))
	defer server.Close()
	input := map[string]any{
		"operationId": "createLocates",
		"input": map[string]any{
			"body": map[string]any{"driver_unknown": "preserved"},
		},
	}
	code, stdout, stderr := invoke(t, "trading", server.URL, input, false)
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stderr=%s stdout=%s", code, stderr, stdout)
	}
	if calls.Load() != 1 {
		t.Fatalf("transport calls=%d, want 1", calls.Load())
	}
}

func TestEveryEnvelopeWriteFailureIsInfrastructure(t *testing.T) {
	success := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{}`)
	}))
	defer success.Close()
	apiError := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"message":"bad"}`)
	}))
	defer apiError.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:1/forbidden", http.StatusFound)
	}))
	defer redirect.Close()

	cases := []struct {
		name string
		args []string
	}{
		{"operation-list", []string{"contract", "--api", "trading", "--list-operations"}},
		{"success", caseArgs(t, "trading", success.URL, `{"operationId":"getAccount","input":{}}`)},
		{"api-error", caseArgs(t, "trading", apiError.URL, `{"operationId":"getAccount","input":{}}`)},
		{"not-applicable", caseArgs(t, "trading", success.URL, `{"operationId":"subscribeToActivitiesSSE","input":{}}`)},
		{"invalid-input", caseArgs(t, "trading", success.URL, `{"operationId":"getOrderByOrderID","input":{}}`)},
		{"infrastructure", caseArgs(t, "trading", redirect.URL, `{"operationId":"getAccount","input":{}}`)},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var stderr bytes.Buffer
			code := Run(context.Background(), test.args, errorWriter{}, &stderr)
			if code != protocol.ExitInfra || !strings.Contains(stderr.String(), "write stdout JSON envelope") {
				t.Fatalf("code=%d stderr=%q", code, stderr.String())
			}
		})
	}
}

func TestDiagnosticStderrWriteFailurePromotesToInfrastructure(t *testing.T) {
	t.Parallel()
	var stdout bytes.Buffer
	code := Run(
		context.Background(),
		[]string{"contract", "--api", "trading"},
		&stdout,
		errorWriter{},
	)
	if code != protocol.ExitInfra {
		t.Fatalf("code=%d stdout=%s, want %d", code, stdout.String(), protocol.ExitInfra)
	}
	var diagnostic protocol.Diagnostic
	decodeOne(t, strings.TrimSpace(stdout.String()), &diagnostic)
	if diagnostic.API != protocol.APITrading ||
		diagnostic.Code != "infrastructure" ||
		diagnostic.ExitCode != protocol.ExitInfra ||
		!strings.Contains(diagnostic.Message, "write stderr diagnostic") {
		t.Fatalf("diagnostic = %+v", diagnostic)
	}
}

func TestRedirectIsInfrastructureFailureAndNotFollowed(t *testing.T) {
	var escaped atomic.Int64
	escape := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		escaped.Add(1)
	}))
	defer escape.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, escape.URL, http.StatusFound)
	}))
	defer server.Close()
	input := map[string]any{"operationId": "getAccount", "input": map[string]any{}}
	code, stdout, _ := invoke(t, "trading", server.URL, input, false)
	if code != protocol.ExitInfra {
		t.Fatalf("code=%d stdout=%s", code, stdout)
	}
	if escaped.Load() != 0 {
		t.Fatal("redirect target was called")
	}
}

func TestOversizedGeneratedResponseIsInfrastructureFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"padding":"`+strings.Repeat("x", 8<<20)+`"}`)
	}))
	defer server.Close()
	input := map[string]any{"operationId": "getAccount", "input": map[string]any{}}
	code, stdout, _ := invoke(t, "trading", server.URL, input, false)
	if code != protocol.ExitInfra {
		t.Fatalf("code=%d stdout=%s", code, stdout)
	}
}

func TestTruncatedBodyIsInfrastructureWhileMalformedJSONIsDecodeError(t *testing.T) {
	t.Run("truncated-body", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hijacker, ok := w.(http.Hijacker)
			if !ok {
				t.Error("ResponseWriter does not support Hijacker")
				return
			}
			conn, buf, err := hijacker.Hijack()
			if err != nil {
				t.Errorf("Hijack: %v", err)
				return
			}
			_, _ = buf.WriteString(
				"HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n" +
					"Content-Length: 64\r\nConnection: close\r\n\r\n{\"id\":\"short",
			)
			_ = buf.Flush()
			_ = conn.Close()
		}))
		defer server.Close()
		input := map[string]any{"operationId": "getAccount", "input": map[string]any{}}
		code, stdout, _ := invoke(t, "trading", server.URL, input, false)
		if code != protocol.ExitInfra {
			t.Fatalf("code=%d stdout=%s, want %d", code, stdout, protocol.ExitInfra)
		}
		var diagnostic protocol.Diagnostic
		decodeOne(t, stdout, &diagnostic)
		if diagnostic.Code != "infrastructure" {
			t.Fatalf("diagnostic = %+v", diagnostic)
		}
	})
	t.Run("malformed-json", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{malformed`)
		}))
		defer server.Close()
		input := map[string]any{"operationId": "getAccount", "input": map[string]any{}}
		code, stdout, stderr := invoke(t, "trading", server.URL, input, false)
		if code != protocol.ExitSuccess || stderr != "" {
			t.Fatalf("code=%d stderr=%q stdout=%s", code, stderr, stdout)
		}
		var result protocol.ExecutionResult
		decodeOne(t, stdout, &result)
		if result.GeneratedError == nil || result.GeneratedError.Kind != "decode" {
			t.Fatalf("result = %+v, want decode error", result)
		}
	})
}

func invoke(t *testing.T, api, baseURL string, input map[string]any, list bool) (int, string, string) {
	t.Helper()
	args := []string{"contract", "--api", api}
	if list {
		args = append(args, "--list-operations")
	} else {
		raw, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		path := t.TempDir() + "/case.json"
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		args = append(args, "--base-url", baseURL, "--case-json-file", path)
	}
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), args, &stdout, &stderr)
	return code, strings.TrimSpace(stdout.String()), strings.TrimSpace(stderr.String())
}

func invokeRaw(t *testing.T, api, baseURL string, raw []byte) (int, string, string) {
	t.Helper()
	args := caseArgs(t, api, baseURL, string(raw))
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), args, &stdout, &stderr)
	return code, strings.TrimSpace(stdout.String()), strings.TrimSpace(stderr.String())
}

func caseArgs(t *testing.T, api, baseURL, raw string) []string {
	t.Helper()
	path := t.TempDir() + "/case.json"
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	return []string{"contract", "--api", api, "--base-url", baseURL, "--case-json-file", path}
}

type errorWriter struct{}

func (errorWriter) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}

func decodeOne(t *testing.T, raw string, target any) {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(raw))
	if err := decoder.Decode(target); err != nil {
		t.Fatal(err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		t.Fatalf("stdout contains more than one JSON value: %q", raw)
	}
}
