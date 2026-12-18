package marketdata

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/alpacahq/alpaca-trade-api-go/v3/alpaca"
	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/marketdata"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func TestInvokeGeneratedMarketDataStreamingGzipAndBeforeHook(t *testing.T) {
	var mu sync.Mutex
	var observedMarkers []string
	var observedQueries []string

	server := httptest.NewServer(http.HandlerFunc(func(
		writer http.ResponseWriter,
		request *http.Request,
	) {
		if request.Header.Get("Accept") != "" {
			t.Errorf("expected empty Accept header, got %q", request.Header.Get("Accept"))
		}
		if got := request.Header.Get("Accept-Encoding"); got != "gzip" {
			t.Errorf("Accept-Encoding = %q, want gzip", got)
		}
		mu.Lock()
		observedQueries = append(observedQueries, request.URL.RawQuery)
		mu.Unlock()

		writer.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(request.URL.Path, "/quotes/latest") {
			writer.Header().Set("Content-Encoding", "gzip")
			compressed := gzip.NewWriter(writer)
			_ = json.NewEncoder(compressed).Encode(map[string]any{
				"quotes": map[string]any{
					"AAPL": map[string]any{
						"t":  "2026-11-10T12:00:00Z",
						"bp": 123.4,
						"bs": 7,
						"bx": "V",
						"ap": 123.5,
						"as": 8,
						"ax": "Q",
						"c":  []string{"R"},
						"z":  "C",
					},
				},
			})
			if err := compressed.Close(); err != nil {
				t.Errorf("close gzip writer: %v", err)
			}
			return
		}
		_, _ = writer.Write([]byte(`{"trades":{"BTC/USD":{"t":"2026-11-10T12:00:00Z","p":50000,"s":0.5}}}`))
	}))
	defer server.Close()

	client := NewClient(ClientOpts{
		BaseURL:    server.URL,
		RetryDelay: time.Nanosecond,
		HTTPClient: &http.Client{
			Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				if marker, ok := req.Context().Value(generatedruntime.OperationContextKey).(string); ok {
					mu.Lock()
					observedMarkers = append(observedMarkers, marker)
					mu.Unlock()
				}
				return http.DefaultTransport.RoundTrip(req)
			}),
		},
	})

	quotesResp, err := client.invokeGeneratedMarketData(
		"StockLatestQuotes",
		func(raw *http.Request) {
			query := raw.URL.Query()
			query.Set("probe", "1")
			raw.URL.RawQuery = query.Encode()
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			req := gen.StockAPI.StockLatestQuotes(ctx).
				Symbols("AAPL,TSLA").
				Feed(generated.StockLatestFeed(IEX)).
				Currency("EUR")
			return generatedruntime.Exec(req.Execute())
		},
	)
	require.NoError(t, err)
	var quotes latestQuotesResponse
	require.NoError(t, decodeGeneratedMarketDataResponse(quotesResp, &quotes))
	require.Contains(t, quotes.Quotes, "AAPL")

	cryptoResp, err := client.invokeGeneratedMarketData(
		"CryptoLatestTrades",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			req := gen.CryptoAPI.CryptoLatestTrades(ctx, generated.CryptoLatestLoc("us")).
				Symbols("BTC/USD")
			return generatedruntime.Exec(req.Execute())
		},
	)
	require.NoError(t, err)
	var trades latestCryptoTradesResponse
	require.NoError(t, decodeGeneratedMarketDataResponse(cryptoResp, &trades))
	require.Contains(t, trades.Trades, "BTC/USD")

	rawPayload := `{"quotes":{"MSFT":{"bp":300.5,"bs":1,"ap":301.0,"as":2}}}`
	streamBody := &trackingBody{r: strings.NewReader(rawPayload)}
	var observedSSEHost string
	streamClient := NewClient(ClientOpts{BaseURL: "https://custom-proxy.example.com"})
	streamClient.do = func(_ *Client, req *http.Request) (*http.Response, error) {
		assert.Empty(t, req.Header.Values("Accept"))
		assert.Empty(t, req.Header.Values("User-Agent"))
		observedSSEHost = req.URL.Host
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       streamBody,
			Request:    req,
		}, nil
	}
	streamedResp, err := streamClient.invokeGeneratedMarketData(
		"StockLatestQuotes",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(gen.StockAPI.StockLatestQuotes(ctx).Symbols("MSFT").Execute())
		},
	)
	require.NoError(t, err)
	assert.Equal(t, len(rawPayload), streamBody.r.Len(), "response body must remain unread before facade decoding")
	assert.False(t, streamBody.closed)
	var streamedQuotes latestQuotesResponse
	require.NoError(t, decodeGeneratedMarketDataResponse(streamedResp, &streamedQuotes))
	require.Contains(t, streamedQuotes.Quotes, "MSFT")
	assert.Equal(t, 1, streamBody.closeCalls)
	assert.True(t, streamBody.eofBeforeClose)

	sseBody := &trackingBody{r: strings.NewReader("[]")}
	streamClient.do = func(_ *Client, req *http.Request) (*http.Response, error) {
		observedSSEHost = req.URL.Host
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       sseBody,
			Request:    req,
		}, nil
	}
	sseResp, err := streamClient.invokeGeneratedMarketData(
		"SubscribeToCorporateActionsEventsSSE",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(
				gen.CorporateActionsAPI.SubscribeToCorporateActionsEventsSSE(ctx).Execute(),
			)
		},
	)
	require.NoError(t, err)
	require.NoError(t, generatedruntime.DrainAndClose(sseResp))
	assert.Equal(
		t,
		"custom-proxy.example.com",
		observedSSEHost,
		"BaseURL must not be overridden by OperationServers defaults",
	)
	assert.Equal(t, 1, sseBody.closeCalls)
	assert.True(t, sseBody.eofBeforeClose)

	assert.PanicsWithValue(t, "custom marketdata roundtripper panic", func() {
		panicClient := NewClient(ClientOpts{
			BaseURL: "https://data.alpaca.markets",
			HTTPClient: &http.Client{
				Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
					panic("custom marketdata roundtripper panic")
				}),
			},
		})
		_, _ = panicClient.invokeGeneratedMarketData(
			"StockLatestQuotes",
			nil,
			func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
				return generatedruntime.Exec(gen.StockAPI.StockLatestQuotes(ctx).Symbols("AAPL").Execute())
			},
		)
	})

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, observedMarkers, 2)
	assert.True(t, strings.HasPrefix(observedMarkers[0], "data:StockLatestQuotes#"))
	assert.True(t, strings.HasPrefix(observedMarkers[1], "data:CryptoLatestTrades#"))
	assert.Equal(t, []string{
		"currency=EUR&feed=iex&probe=1&symbols=AAPL%2CTSLA",
		"symbols=BTC%2FUSD",
	}, observedQueries)
}

func TestInvokeGeneratedMarketDataConcurrentSharedClient(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta3/crypto/us/latest/trades" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		if r.URL.Query().Get("symbols") != "BTC/USD" {
			t.Errorf("unexpected symbols query %q", r.URL.Query().Get("symbols"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"trades":{}}`))
	}))
	defer server.Close()

	client := NewClient(ClientOpts{
		BaseURL:    server.URL,
		RetryLimit: -1,
	})

	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := client.invokeGeneratedMarketData(
				"CryptoLatestTrades",
				nil,
				func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
					req := gen.CryptoAPI.CryptoLatestTrades(ctx, generated.CryptoLatestLoc("us")).
						Symbols("BTC/USD")
					return generatedruntime.Exec(req.Execute())
				},
			)
			if err != nil {
				t.Errorf("invokeGeneratedMarketData error: %v", err)
				return
			}
			var decoded latestCryptoTradesResponse
			if decodeErr := decodeGeneratedMarketDataResponse(resp, &decoded); decodeErr != nil {
				t.Errorf("decodeGeneratedMarketDataResponse: %v", decodeErr)
			}
		}()
	}
	wg.Wait()
}

func TestMarketDataGeneratedErrorVariants(t *testing.T) {
	t.Run("passes through compressed APIError with request ID", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-Request-ID", "md-req-429")
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write(gzipPayload(t, `{"code":40310000,"message":"forbidden"}`))
		}))
		defer server.Close()

		client := NewClient(ClientOpts{BaseURL: server.URL, RetryLimit: -1})
		resp, err := client.invokeGeneratedMarketData(
			"StockLatestQuotes",
			nil,
			func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
				return generatedruntime.Exec(gen.StockAPI.StockLatestQuotes(ctx).Symbols("AAPL").Execute())
			},
		)
		assert.Nil(t, resp)
		var apiErr *alpaca.APIError
		require.ErrorAs(t, err, &apiErr)
		assert.Equal(t, http.StatusForbidden, apiErr.StatusCode)
		assert.Equal(t, 40310000, apiErr.Code)
		assert.Equal(t, "forbidden", apiErr.Message)
		assert.Equal(t, "md-req-429", apiErr.RequestID)
	})

	t.Run("converts custom do >= 300 unread response and strips empty symbols", func(t *testing.T) {
		var observedRawQuery string
		badSymbolBody := &trackingBody{r: strings.NewReader(`{"code":42210000,"message":"bad symbol"}`)}
		client := NewClient(ClientOpts{
			BaseURL:  "https://data.alpaca.markets",
			Feed:     SIP,
			Currency: "USD",
		})
		client.do = func(_ *Client, req *http.Request) (*http.Response, error) {
			observedRawQuery = req.URL.RawQuery
			return &http.Response{
				StatusCode: http.StatusUnprocessableEntity,
				Status:     http.StatusText(http.StatusUnprocessableEntity),
				Header: http.Header{
					"Content-Type": {"application/json"},
					"X-Request-Id": {"md-custom-do"},
				},
				Body:    badSymbolBody,
				Request: req,
			}, nil
		}
		resp, err := client.invokeGeneratedMarketData(
			"StockLatestQuotes",
			func(raw *http.Request) {
				query := raw.URL.Query()
				query.Del("symbols")
				raw.URL.RawQuery = query.Encode()
			},
			func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
				req := gen.StockAPI.StockLatestQuotes(ctx).
					Symbols("").
					Feed(generated.StockLatestFeed(IEX)).
					Currency("USD")
				return generatedruntime.Exec(req.Execute())
			},
		)
		assert.Equal(t, "currency=USD&feed=iex", observedRawQuery)
		assert.Nil(t, resp)
		var apiErr *alpaca.APIError
		require.ErrorAs(t, err, &apiErr)
		assert.Equal(t, http.StatusUnprocessableEntity, apiErr.StatusCode)
		assert.Equal(t, 42210000, apiErr.Code)
		assert.Equal(t, "bad symbol", apiErr.Message)
		assert.Equal(t, "md-custom-do", apiErr.RequestID)
		assert.Equal(t, 1, badSymbolBody.closeCalls)
		assert.True(t, badSymbolBody.eofBeforeClose)
	})

	t.Run("unwraps synthetic url.Error on 200 malformed gzip and handles nil decode response", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Encoding", "gzip")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("not a gzip payload"))
		}))
		defer server.Close()

		client := NewClient(ClientOpts{BaseURL: server.URL, RetryLimit: -1})
		resp, err := client.invokeGeneratedMarketData(
			"StockLatestQuotes",
			nil,
			func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
				return generatedruntime.Exec(gen.StockAPI.StockLatestQuotes(ctx).Symbols("AAPL").Execute())
			},
		)
		assert.Nil(t, resp)
		require.ErrorIs(t, err, gzip.ErrHeader)
		var urlErr *url.Error
		assert.NotErrorAs(t, err, &urlErr)

		malformedBody := &trackingBody{r: strings.NewReader("not a gzip payload")}
		client.do = func(_ *Client, req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusUnprocessableEntity,
				Header: http.Header{
					"Content-Encoding": {"gzip"},
					"X-Request-Id":     {"md-malformed-422"},
				},
				Body:    malformedBody,
				Request: req,
			}, nil
		}
		resp, err = client.invokeGeneratedMarketData(
			"StockLatestQuotes",
			nil,
			func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
				return generatedruntime.Exec(gen.StockAPI.StockLatestQuotes(ctx).Symbols("AAPL").Execute())
			},
		)
		assert.Nil(t, resp)
		var apiErr *alpaca.APIError
		require.ErrorAs(t, err, &apiErr)
		require.ErrorIs(t, err, gzip.ErrHeader)
		assert.Equal(t, http.StatusUnprocessableEntity, apiErr.StatusCode)
		assert.Equal(t, "md-malformed-422", apiErr.RequestID)
		assert.Equal(t, 1, malformedBody.closeCalls)

		var target latestQuotesResponse
		require.ErrorContains(t, decodeGeneratedMarketDataResponse(nil, &target), "response body is nil")
		require.ErrorContains(t, decodeGeneratedMarketDataResponse(&http.Response{}, &target), "response body is nil")
		assert.Empty(t, target.Quotes)
	})

	t.Run("covers NoBody fallbacks, inner url.Error, publicError drain, and < 300 draining", func(t *testing.T) {
		sentinel := errors.New("network unreachable")
		inner := &url.Error{Op: "Get", URL: "https://redirect.data.example.com", Err: sentinel}
		outer := &url.Error{Op: "Get", URL: "https://data.alpaca.markets", Err: inner}

		got := marketDataGeneratedError(nil, outer)
		var gotURL *url.Error
		require.ErrorAs(t, got, &gotURL)
		assert.Same(t, inner, gotURL)

		tracked := &trackingBody{r: strings.NewReader("unread marketdata payload")}
		okResp := &http.Response{StatusCode: http.StatusOK, Body: tracked}
		plainErr := errors.New("decode failure")
		require.ErrorIs(t, marketDataGeneratedError(okResp, plainErr), plainErr)
		assert.Equal(t, 1, tracked.closeCalls)
		assert.True(t, tracked.eofBeforeClose)

		pubTracked := &trackingBody{r: strings.NewReader("unread md public error body")}
		pubResp := &http.Response{StatusCode: http.StatusBadRequest, Body: pubTracked}
		pubErr := &alpaca.APIError{StatusCode: http.StatusBadRequest, Message: "md public"}
		assert.Same(t, pubErr, marketDataGeneratedError(pubResp, pubErr))
		assert.Equal(t, 1, pubTracked.closeCalls)

		emptyClient := NewClient(ClientOpts{BaseURL: "https://data.alpaca.markets"})
		emptyClient.do = func(_ *Client, req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusBadGateway,
				Header:     http.Header{"X-Request-Id": {"md-empty-502"}},
				Body:       http.NoBody,
				Request:    req,
			}, nil
		}
		emptyResp, emptyErr := emptyClient.invokeGeneratedMarketData(
			"StockLatestQuotes",
			nil,
			func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
				return generatedruntime.Exec(gen.StockAPI.StockLatestQuotes(ctx).Symbols("AAPL").Execute())
			},
		)
		assert.Nil(t, emptyResp)
		var apiErr *alpaca.APIError
		require.ErrorAs(t, emptyErr, &apiErr)
		assert.Equal(t, http.StatusBadGateway, apiErr.StatusCode)
		assert.Empty(t, apiErr.Message)
		assert.Equal(t, "md-empty-502", apiErr.RequestID)

		noBodyErrResp := &http.Response{
			StatusCode: http.StatusBadGateway,
			Header:     http.Header{"X-Request-Id": {"md-nobody-502"}},
			Body:       http.NoBody,
		}
		got = marketDataGeneratedError(noBodyErrResp, sentinel)
		apiErr = nil
		require.ErrorAs(t, got, &apiErr)
		require.ErrorIs(t, got, sentinel)
		assert.Equal(t, http.StatusBadGateway, apiErr.StatusCode)
		assert.Equal(t, "md-nobody-502", apiErr.RequestID)

		noBodyNilErrResp := &http.Response{
			StatusCode: http.StatusBadGateway,
			Header:     http.Header{"X-Request-Id": {"md-nobody-nil-err"}},
			Body:       http.NoBody,
		}
		got = marketDataGeneratedError(noBodyNilErrResp, nil)
		apiErr = nil
		require.ErrorAs(t, got, &apiErr)
		assert.Equal(t, http.StatusBadGateway, apiErr.StatusCode)
		assert.Empty(t, apiErr.Message)
		assert.Equal(t, "md-nobody-nil-err", apiErr.RequestID)
		assert.NoError(t, apiErr.Unwrap())
	})
}
