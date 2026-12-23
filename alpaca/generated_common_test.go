package alpaca

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func TestInvokeGeneratedTradingAndLegacySlashPreservation(t *testing.T) {
	var mu sync.Mutex
	var observedMarkers []string
	var observedURIs []string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "" {
			t.Errorf("expected empty Accept header, got %q", r.Header.Get("Accept"))
		}
		if r.Header.Get("APCA-API-KEY-ID") != "test-key" ||
			r.Header.Get("APCA-API-SECRET-KEY") != "test-secret" ||
			r.Header.Get("User-Agent") != Version() {
			t.Errorf("unexpected auth or user-agent headers: %v", r.Header)
		}
		mu.Lock()
		observedURIs = append(observedURIs, r.RequestURI)
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/account") {
			w.Header().Set("Content-Encoding", "gzip")
			_, _ = w.Write(gzipTradingPayload(t, `{"id":"acc-1","account_number":"123","status":"ACTIVE"}`))
			return
		}
		_, _ = w.Write([]byte(`{"option_contracts":[],"next_page_token":null}`))
	}))
	defer server.Close()

	client := NewClient(ClientOpts{
		APIKey:     "test-key",
		APISecret:  "test-secret",
		BaseURL:    server.URL + "/proxy%2Ftenant",
		RetryDelay: time.Nanosecond,
		HTTPClient: &http.Client{
			Transport: alpacaRoundTripperFunc(func(req *http.Request) (*http.Response, error) {
				if marker, ok := req.Context().Value(generatedruntime.OperationContextKey).(string); ok {
					mu.Lock()
					observedMarkers = append(observedMarkers, marker)
					mu.Unlock()
				}
				return http.DefaultTransport.RoundTrip(req)
			}),
		},
	})

	accountResp, err := client.invokeGeneratedTrading(
		"getAccount",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(gen.AccountsAPI.GetAccount(ctx).Execute())
		},
	)
	require.NoError(t, err)
	require.NotNil(t, accountResp)
	var account Account
	require.NoError(t, decodeGeneratedTradingResponse(accountResp, &account))
	assert.Equal(t, "acc-1", account.ID)

	contractResp, err := client.invokeGeneratedTrading(
		"get-options-contracts",
		func(raw *http.Request) {
			raw.Header.Set("X-Custom-Probe", "1")
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			req := gen.AssetsAPI.GetOptionsContracts(ctx).UnderlyingSymbols("AAPL")
			return generatedruntime.Exec(req.Execute())
		},
	)
	require.NoError(t, err)
	var contractsPage optionContractsResponse
	require.NoError(t, decodeGeneratedTradingResponse(contractResp, &contractsPage))
	assert.Empty(t, contractsPage.OptionContracts)

	assetResp, err := client.invokeGeneratedTrading(
		"getOptionContractSymbolOrId",
		func(raw *http.Request) {
			preserveLegacySymbolSlashes(raw, "BTC/USD")
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(gen.AssetsAPI.GetOptionContractSymbolOrId(ctx, "BTC/USD").Execute())
		},
	)
	require.NoError(t, err)
	require.NoError(t, generatedruntime.DrainAndClose(assetResp))

	rawPayload := `{"id":"acc-stream","account_number":"456","status":"ACTIVE"}`
	streamBody := &trackingBody{r: strings.NewReader(rawPayload)}
	streamClient := NewClient(ClientOpts{BaseURL: "https://paper-api.alpaca.markets"})
	streamClient.do = func(_ *Client, req *http.Request) (*http.Response, error) {
		assert.Empty(t, req.Header.Values("Accept"))
		assert.Empty(t, req.Header.Values("User-Agent"))
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       streamBody,
			Request:    req,
		}, nil
	}
	streamedResp, err := streamClient.invokeGeneratedTrading(
		"getAccount",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(gen.AccountsAPI.GetAccount(ctx).Execute())
		},
	)
	require.NoError(t, err)
	assert.Equal(t, len(rawPayload), streamBody.r.Len(), "response body must remain unread before facade decoding")
	assert.False(t, streamBody.closed)
	var streamedAccount Account
	require.NoError(t, decodeGeneratedTradingResponse(streamedResp, &streamedAccount))
	assert.Equal(t, "acc-stream", streamedAccount.ID)
	assert.Equal(t, 1, streamBody.closeCalls)
	assert.True(t, streamBody.eofBeforeClose)
	var nilRespAccount Account
	require.ErrorContains(t, decodeGeneratedTradingResponse(nil, &nilRespAccount), "response body is nil")
	require.ErrorContains(t, decodeGeneratedTradingResponse(&http.Response{}, &nilRespAccount), "response body is nil")
	assert.Empty(t, nilRespAccount.ID)

	nilValue, err := decodeGeneratedTradingValue[Account](nil)
	require.ErrorContains(t, err, "response body is nil")
	assert.Nil(t, nilValue)
	nilBodyValue, err := decodeGeneratedTradingValue[Account](&http.Response{})
	require.ErrorContains(t, err, "response body is nil")
	assert.Nil(t, nilBodyValue)
	valueBody := &trackingBody{r: strings.NewReader(`{"id":"acc-generic","status":"ACTIVE"}`)}
	decodedValue, err := decodeGeneratedTradingValue[Account](&http.Response{
		StatusCode: http.StatusOK,
		Body:       valueBody,
	})
	require.NoError(t, err)
	require.NotNil(t, decodedValue)
	assert.Equal(t, "acc-generic", decodedValue.ID)
	assert.Equal(t, 1, valueBody.closeCalls)
	assert.True(t, valueBody.eofBeforeClose)

	nilSlice, err := decodeGeneratedTradingSlice[positionSlice](nil)
	require.ErrorContains(t, err, "response body is nil")
	assert.Nil(t, nilSlice)
	nilBodySlice, err := decodeGeneratedTradingSlice[positionSlice](&http.Response{})
	require.ErrorContains(t, err, "response body is nil")
	assert.Nil(t, nilBodySlice)
	nullSliceBody := &trackingBody{r: strings.NewReader("null")}
	decodedNullSlice, err := decodeGeneratedTradingSlice[positionSlice](&http.Response{
		StatusCode: http.StatusOK,
		Body:       nullSliceBody,
	})
	require.NoError(t, err)
	assert.Nil(t, decodedNullSlice)
	assert.Equal(t, 1, nullSliceBody.closeCalls)
	assert.True(t, nullSliceBody.eofBeforeClose)
	emptySliceBody := &trackingBody{r: strings.NewReader("[]")}
	decodedEmptySlice, err := decodeGeneratedTradingSlice[positionSlice](&http.Response{
		StatusCode: http.StatusOK,
		Body:       emptySliceBody,
	})
	require.NoError(t, err)
	assert.NotNil(t, decodedEmptySlice)
	assert.Empty(t, decodedEmptySlice)
	assert.Equal(t, 1, emptySliceBody.closeCalls)
	assert.True(t, emptySliceBody.eofBeforeClose)

	assert.Panics(t, func() {
		var zeroClient Client
		_, _ = zeroClient.invokeGeneratedTrading(
			"getAccount",
			nil,
			func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
				return generatedruntime.Exec(gen.AccountsAPI.GetAccount(ctx).Execute())
			},
		)
	})

	plainReq, err := http.NewRequest(http.MethodGet, "https://example.com/proxy%2Ftenant/v2/assets/AAPL", nil)
	require.NoError(t, err)
	preserveLegacySymbolSlashes(plainReq, "AAPL")
	assert.Equal(t, "/proxy%2Ftenant/v2/assets/AAPL", plainReq.URL.RawPath)
	preserveLegacySymbolSlashes(plainReq, "ETH/USD")
	assert.Equal(t, "/proxy%2Ftenant/v2/assets/AAPL", plainReq.URL.RawPath)
	preserveLegacySymbolSlashes(nil, "BTC/USD")
	preserveLegacySymbolSlashes(&http.Request{}, "BTC/USD")

	for name, test := range map[string]struct {
		rawURL string
		symbol string
		want   string
	}{
		"crypto pair slash preserved": {
			rawURL: "https://example.com/v2/assets/BTC%2FUSD",
			symbol: "BTC/USD",
			want:   "/v2/assets/BTC/USD",
		},
		"pre-escaped crypto pair slash preserved": {
			rawURL: "https://example.com/v2/assets/BTC%252FUSD",
			symbol: "BTC%2FUSD",
			want:   "/v2/assets/BTC%2FUSD",
		},
		"lowercase pre-escaped crypto pair slash preserved": {
			rawURL: "https://example.com/v2/assets/BTC%252fUSD",
			symbol: "BTC%2fUSD",
			want:   "/v2/assets/BTC%2fUSD",
		},
		"pre-escaped crypto pair slash preserves encoded base path": {
			rawURL: "https://example.com/proxy%2Ftenant/v2/assets/BTC%252FUSD",
			symbol: "BTC%2FUSD",
			want:   "/proxy%2Ftenant/v2/assets/BTC%2FUSD",
		},
		"already double-encoded crypto pair stays untouched": {
			rawURL: "https://example.com/v2/assets/BTC%25252FUSD",
			symbol: "BTC%252FUSD",
			want:   "/v2/assets/BTC%25252FUSD",
		},
		"mid-segment suffix not rewritten": {
			rawURL: "https://example.com/v2/assets/my-BTC%2FUSD",
			symbol: "BTC/USD",
			want:   "/v2/assets/my-BTC%2FUSD",
		},
		"double-encoded dot segment stays percent encoded": {
			rawURL: "https://example.com/v2/assets/" + url.PathEscape("%2e%2e/orders"),
			symbol: "%2e%2e/orders",
			want:   "/v2/assets/%252e%252e/orders",
		},
		"double-encoded dot segment with pre-escaped slash stays percent encoded": {
			rawURL: "https://example.com/v2/assets/" + url.PathEscape("%2e%2e%2Forders"),
			symbol: "%2e%2e%2Forders",
			want:   "/v2/assets/%252e%252e%2Forders",
		},
		"parent traversal rejected": {
			rawURL: "https://example.com/v2/assets/..%2Forders",
			symbol: "../orders",
			want:   "/v2/assets/..%2Forders",
		},
		"pre-escaped parent traversal rejected": {
			rawURL: "https://example.com/v2/assets/..%252Forders",
			symbol: "..%2Forders",
			want:   "/v2/assets/..%252Forders",
		},
		"nested parent traversal rejected": {
			rawURL: "https://example.com/v2/assets/BTC%2F..%2Faccount",
			symbol: "BTC/../account",
			want:   "/v2/assets/BTC%2F..%2Faccount",
		},
		"pre-escaped nested parent traversal rejected": {
			rawURL: "https://example.com/v2/assets/BTC%252F..%252Faccount",
			symbol: "BTC%2F..%2Faccount",
			want:   "/v2/assets/BTC%252F..%252Faccount",
		},
		"current dot segment rejected": {
			rawURL: "https://example.com/v2/assets/.%2FBTC",
			symbol: "./BTC",
			want:   "/v2/assets/.%2FBTC",
		},
		"pre-escaped current dot segment rejected": {
			rawURL: "https://example.com/v2/assets/.%252FBTC",
			symbol: ".%2FBTC",
			want:   "/v2/assets/.%252FBTC",
		},
		"leading slash rejected": {
			rawURL: "https://example.com/v2/assets/%2FBTC%2FUSD",
			symbol: "/BTC/USD",
			want:   "/v2/assets/%2FBTC%2FUSD",
		},
		"pre-escaped leading slash rejected": {
			rawURL: "https://example.com/v2/assets/%252FBTC%252FUSD",
			symbol: "%2FBTC%2FUSD",
			want:   "/v2/assets/%252FBTC%252FUSD",
		},
		"trailing slash rejected": {
			rawURL: "https://example.com/v2/assets/BTC%2FUSD%2F",
			symbol: "BTC/USD/",
			want:   "/v2/assets/BTC%2FUSD%2F",
		},
		"pre-escaped trailing slash rejected": {
			rawURL: "https://example.com/v2/assets/BTC%252FUSD%252F",
			symbol: "BTC%2FUSD%2F",
			want:   "/v2/assets/BTC%252FUSD%252F",
		},
		"empty middle segment rejected": {
			rawURL: "https://example.com/v2/assets/BTC%2F%2FUSD",
			symbol: "BTC//USD",
			want:   "/v2/assets/BTC%2F%2FUSD",
		},
		"pre-escaped empty middle segment rejected": {
			rawURL: "https://example.com/v2/assets/BTC%252F%252FUSD",
			symbol: "BTC%2F%2FUSD",
			want:   "/v2/assets/BTC%252F%252FUSD",
		},
	} {
		t.Run(name, func(t *testing.T) {
			req, reqErr := http.NewRequest(http.MethodGet, test.rawURL, nil)
			require.NoError(t, reqErr)
			preserveLegacySymbolSlashes(req, test.symbol)
			assert.Equal(t, test.want, req.URL.EscapedPath())
		})
	}

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, observedMarkers, 3)
	assert.True(t, strings.HasPrefix(observedMarkers[0], "trading:getAccount#"))
	assert.True(t, strings.HasPrefix(observedMarkers[1], "trading:get-options-contracts#"))
	assert.True(t, strings.HasPrefix(observedMarkers[2], "trading:getOptionContractSymbolOrId#"))
	assert.Equal(t, []string{
		"/proxy%2Ftenant/v2/account",
		"/proxy%2Ftenant/v2/options/contracts?underlying_symbols=AAPL",
		"/proxy%2Ftenant/v2/options/contracts/BTC/USD",
	}, observedURIs)
}

func TestTradingGeneratedErrorVariants(t *testing.T) {
	t.Run("passes through public APIError from defaultDo", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-Request-ID", "req-404")
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write(gzipTradingPayload(t, `{"code":40410000,"message":"missing"}`))
		}))
		defer server.Close()

		client := NewClient(ClientOpts{BaseURL: server.URL, RetryLimit: -1})
		resp, err := client.invokeGeneratedTrading(
			"getAccount",
			nil,
			func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
				return generatedruntime.Exec(gen.AccountsAPI.GetAccount(ctx).Execute())
			},
		)
		assert.Nil(t, resp)
		var apiErr *APIError
		require.ErrorAs(t, err, &apiErr)
		assert.Equal(t, http.StatusNotFound, apiErr.StatusCode)
		assert.Equal(t, 40410000, apiErr.Code)
		assert.Equal(t, "missing", apiErr.Message)
		assert.Equal(t, "req-404", apiErr.RequestID)
	})

	t.Run("converts GenericOpenAPIError when custom do returns status >= 300", func(t *testing.T) {
		rejectedBody := &trackingBody{r: strings.NewReader(`{"code":42210000,"message":"rejected"}`)}
		client := NewClient(ClientOpts{BaseURL: "https://example.com"})
		client.do = func(_ *Client, req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusUnprocessableEntity,
				Status:     http.StatusText(http.StatusUnprocessableEntity),
				Header: http.Header{
					"Content-Type": {"application/json"},
					"X-Request-Id": {"custom-do-req"},
				},
				Body:    rejectedBody,
				Request: req,
			}, nil
		}
		resp, err := client.invokeGeneratedTrading(
			"getAccount",
			nil,
			func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
				return generatedruntime.Exec(gen.AccountsAPI.GetAccount(ctx).Execute())
			},
		)
		assert.Nil(t, resp)
		var apiErr *APIError
		require.ErrorAs(t, err, &apiErr)
		assert.Equal(t, http.StatusUnprocessableEntity, apiErr.StatusCode)
		assert.Equal(t, 42210000, apiErr.Code)
		assert.Equal(t, "rejected", apiErr.Message)
		assert.Equal(t, "custom-do-req", apiErr.RequestID)
		assert.Equal(t, 1, rejectedBody.closeCalls)
		assert.True(t, rejectedBody.eofBeforeClose)
	})

	t.Run("preserves inner transport url.Error and drains < 300 or publicError responses", func(t *testing.T) {
		sentinel := errors.New("dial refused")
		inner := &url.Error{Op: "Get", URL: "https://redirect.example.com", Err: sentinel}
		outer := &url.Error{Op: "Get", URL: "https://api.alpaca.markets", Err: inner}

		got := tradingGeneratedError(nil, outer)
		var gotURL *url.Error
		require.ErrorAs(t, got, &gotURL)
		assert.Same(t, inner, gotURL)

		tracked := &trackingBody{r: strings.NewReader("unread payload")}
		okResp := &http.Response{StatusCode: http.StatusOK, Body: tracked}
		plainErr := errors.New("decode failure")
		require.ErrorIs(t, tradingGeneratedError(okResp, plainErr), plainErr)
		assert.Equal(t, 1, tracked.closeCalls)
		assert.True(t, tracked.eofBeforeClose)

		pubTracked := &trackingBody{r: strings.NewReader("unread public error body")}
		pubResp := &http.Response{StatusCode: http.StatusBadRequest, Body: pubTracked}
		pubErr := &APIError{StatusCode: http.StatusBadRequest, Message: "public"}
		assert.Same(t, pubErr, tradingGeneratedError(pubResp, pubErr))
		assert.Equal(t, 1, pubTracked.closeCalls)
	})

	t.Run("unwraps synthetic url.Error on 200 encoding failure and handles void deletes", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Encoding", "br")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("compressed"))
		}))
		defer server.Close()

		client := NewClient(ClientOpts{BaseURL: server.URL, RetryLimit: -1})
		resp, err := client.invokeGeneratedTrading(
			"getAccount",
			nil,
			func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
				return generatedruntime.Exec(gen.AccountsAPI.GetAccount(ctx).Execute())
			},
		)
		assert.Nil(t, resp)
		require.ErrorContains(t, err, `unsupported content encoding "br"`)
		var urlErr *url.Error
		assert.NotErrorAs(t, err, &urlErr)

		malformedBody := &trackingBody{r: strings.NewReader("not a gzip payload")}
		client.do = func(_ *Client, req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusUnprocessableEntity,
				Header: http.Header{
					"Content-Encoding": {"gzip"},
					"X-Request-Id":     {"custom-malformed-422"},
				},
				Body:    malformedBody,
				Request: req,
			}, nil
		}
		resp, err = client.invokeGeneratedTrading(
			"getAccount",
			nil,
			func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
				return generatedruntime.Exec(gen.AccountsAPI.GetAccount(ctx).Execute())
			},
		)
		assert.Nil(t, resp)
		var apiErr *APIError
		require.ErrorAs(t, err, &apiErr)
		require.ErrorIs(t, err, gzip.ErrHeader)
		assert.Equal(t, http.StatusUnprocessableEntity, apiErr.StatusCode)
		assert.Equal(t, "custom-malformed-422", apiErr.RequestID)
		assert.Equal(t, 1, malformedBody.closeCalls)

		voidBody := &trackingBody{r: strings.NewReader("ignored delete body")}
		client.do = func(_ *Client, req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusNoContent,
				Body:       voidBody,
				Request:    req,
			}, nil
		}
		resp, err = client.invokeGeneratedTrading(
			"deleteOrderByOrderID",
			nil,
			func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
				return gen.OrdersAPI.DeleteOrderByOrderID(ctx, "ord-nil-body").Execute()
			},
		)
		require.NoError(t, err)
		closeResp(resp)
		assert.Equal(t, 1, voidBody.closeCalls)
		assert.True(t, voidBody.eofBeforeClose)

		discardBody := &trackingBody{r: strings.NewReader(`[{"id":"ord-1","status":200}]`)}
		client.do = func(_ *Client, req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusMultiStatus,
				Body:       discardBody,
				Request:    req,
			}, nil
		}
		resp, err = client.invokeGeneratedTrading(
			"deleteAllOrders",
			nil,
			func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
				return generatedruntime.Exec(gen.OrdersAPI.DeleteAllOrders(ctx).Execute())
			},
		)
		require.NoError(t, err)
		closeResp(resp)
		assert.Equal(t, 1, discardBody.closeCalls)
		assert.True(t, discardBody.eofBeforeClose)

		client.do = func(_ *Client, req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusUnprocessableEntity,
				Header:     http.Header{"X-Request-Id": {"cancel-err-422"}},
				Body:       io.NopCloser(strings.NewReader(`{"code":42210000,"message":"already canceled"}`)),
				Request:    req,
			}, nil
		}
		resp, err = client.invokeGeneratedTrading(
			"deleteOrderByOrderID",
			nil,
			func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
				return gen.OrdersAPI.DeleteOrderByOrderID(ctx, "ord-422").Execute()
			},
		)
		assert.Nil(t, resp)
		apiErr = nil
		require.ErrorAs(t, err, &apiErr)
		assert.Equal(t, http.StatusUnprocessableEntity, apiErr.StatusCode)
		assert.Equal(t, 42210000, apiErr.Code)
		assert.Equal(t, "already canceled", apiErr.Message)
		assert.Equal(t, "cancel-err-422", apiErr.RequestID)

		client.do = func(_ *Client, req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusBadGateway,
				Header:     http.Header{"X-Request-Id": {"trading-empty-502"}},
				Body:       http.NoBody,
				Request:    req,
			}, nil
		}
		resp, err = client.invokeGeneratedTrading(
			"getAccount",
			nil,
			func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
				return generatedruntime.Exec(gen.AccountsAPI.GetAccount(ctx).Execute())
			},
		)
		assert.Nil(t, resp)
		apiErr = nil
		require.ErrorAs(t, err, &apiErr)
		assert.Equal(t, http.StatusBadGateway, apiErr.StatusCode)
		assert.Empty(t, apiErr.Message)
		assert.Equal(t, "trading-empty-502", apiErr.RequestID)

		noBodyNilErrResp := &http.Response{
			StatusCode: http.StatusBadGateway,
			Header:     http.Header{"X-Request-Id": {"trading-nobody-nil-err"}},
			Body:       http.NoBody,
		}
		got := tradingGeneratedError(noBodyNilErrResp, nil)
		apiErr = nil
		require.ErrorAs(t, got, &apiErr)
		assert.Equal(t, http.StatusBadGateway, apiErr.StatusCode)
		assert.Empty(t, apiErr.Message)
		assert.Equal(t, "trading-nobody-nil-err", apiErr.RequestID)
		assert.NoError(t, apiErr.Unwrap())
	})
}

func TestInvokeGeneratedTradingConcurrentSharedClient(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"acc-concurrent","status":"ACTIVE"}`))
	}))
	defer server.Close()

	client := NewClient(ClientOpts{
		APIKey:     "key",
		APISecret:  "secret",
		BaseURL:    server.URL,
		RetryLimit: -1,
	})

	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := client.invokeGeneratedTrading(
				"getAccount",
				nil,
				func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
					return generatedruntime.Exec(gen.AccountsAPI.GetAccount(ctx).Execute())
				},
			)
			if err != nil {
				t.Errorf("invokeGeneratedTrading failed: %v", err)
				return
			}
			var decoded Account
			if decodeErr := decodeGeneratedTradingResponse(resp, &decoded); decodeErr != nil {
				t.Errorf("decodeGeneratedTradingResponse failed: %v", decodeErr)
			}
		}()
	}
	wg.Wait()
}
