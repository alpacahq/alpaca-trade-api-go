package marketdata

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"cloud.google.com/go/civil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/alpacahq/alpaca-trade-api-go/v3/alpaca"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/pagination"
)

func TestStockPaginationRejectsRepeatedTokens(t *testing.T) {
	transport := &scriptedTransport{
		t:        t,
		statuses: []int{http.StatusOK, http.StatusOK},
		bodies: []string{
			`{"trades":{"AAPL":[{}]},"next_page_token":"repeat"}`,
			`{"trades":{"AAPL":[{}]},"next_page_token":"repeat"}`,
		},
	}
	_, err := newScriptedClient(t, transport, -1).GetTrades(
		"AAPL",
		GetTradesRequest{},
	)
	require.ErrorIs(t, err, pagination.ErrRepeatedToken)
	require.Len(t, transport.responses, 2)
	for _, response := range transport.responses {
		assertClosedAfterDrain(t, response)
	}
	assert.True(t, transport.closedBeforeCall[1])
}

func TestCryptoPaginationRejectsRepeatedTokens(t *testing.T) {
	transport := &scriptedTransport{
		t:        t,
		statuses: []int{http.StatusOK, http.StatusOK},
		bodies: []string{
			`{"trades":{"BTC/USD":[{}]},"next_page_token":"repeat"}`,
			`{"trades":{"BTC/USD":[{}]},"next_page_token":"repeat"}`,
		},
	}
	_, err := newScriptedClient(t, transport, -1).GetCryptoTrades(
		"BTC/USD",
		GetCryptoTradesRequest{},
	)
	require.ErrorIs(t, err, pagination.ErrRepeatedToken)
	require.Len(t, transport.responses, 2)
	for _, response := range transport.responses {
		assertClosedAfterDrain(t, response)
	}
	assert.True(t, transport.closedBeforeCall[1])
}

func TestHistoricalPaginationEmptyTokenAdvancesOnceAndRejectsRepeat(t *testing.T) {
	t.Run("advances once on single empty token", func(t *testing.T) {
		var observedQueries []string
		client := NewClient(ClientOpts{BaseURL: "https://compat.invalid"})
		callCount := 0
		client.do = func(_ *Client, request *http.Request) (*http.Response, error) {
			observedQueries = append(observedQueries, request.URL.RawQuery)
			callCount++
			if callCount == 1 {
				return mockResp(`{"trades":{"AAPL":[{"i":1}]},"next_page_token":""}`)(nil, request)
			}
			return mockResp(`{"trades":{}}`)(nil, request)
		}

		trades, err := client.GetMultiTrades([]string{"AAPL"}, GetTradesRequest{PageLimit: 1})
		require.NoError(t, err)
		require.Len(t, trades["AAPL"], 1)
		assert.Equal(t, []string{
			"limit=1&symbols=AAPL",
			"limit=1&page_token=&symbols=AAPL",
		}, observedQueries)
	})

	t.Run("rejects repeated empty token", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusOK},
			bodies: []string{
				`{"quotes":{"AAPL":[{}]},"next_page_token":""}`,
				`{"quotes":{"AAPL":[{}]},"next_page_token":""}`,
			},
		}
		_, err := newScriptedClient(t, transport, -1).GetMultiQuotes(
			[]string{"AAPL"},
			GetQuotesRequest{},
		)
		require.ErrorIs(t, err, pagination.ErrRepeatedToken)
		require.Len(t, transport.responses, 2)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})
}

func TestHistoricalPaginationHandlesEmptyIntermediateAndOversizedPages(t *testing.T) {
	var observedQueries []string
	transport := &scriptedTransport{
		t:        t,
		statuses: []int{http.StatusOK, http.StatusOK},
		bodies: []string{
			`{"trades":{},"next_page_token":"next"}`,
			`{"trades":{"BTC/USD":[{"i":1},{"i":2},{"i":3}]},"next_page_token":"next"}`,
		},
	}
	client := NewClient(ClientOpts{
		BaseURL:    "https://compat.invalid",
		RetryLimit: -1,
		RetryDelay: time.Nanosecond,
		HTTPClient: &http.Client{
			Transport: roundTripperFunc(func(request *http.Request) (*http.Response, error) {
				observedQueries = append(observedQueries, request.URL.RawQuery)
				return transport.RoundTrip(request)
			}),
		},
	})

	trades, err := client.GetCryptoMultiTrades(
		[]string{"BTC/USD"},
		GetCryptoTradesRequest{PageLimit: 2, TotalLimit: 2},
	)
	require.NoError(t, err)
	require.Len(t, trades["BTC/USD"], 3)
	assert.Equal(t, []string{
		"limit=2&symbols=BTC%2FUSD",
		"limit=2&page_token=next&symbols=BTC%2FUSD",
	}, observedQueries)
	require.Len(t, transport.responses, 2)
	assert.True(t, transport.closedBeforeCall[1])
	for _, response := range transport.responses {
		assertClosedAfterDrain(t, response)
	}
}

func TestHistoricalPaginationShrinksFinalPageLimit(t *testing.T) {
	var observedQueries []string
	client := NewClient(ClientOpts{BaseURL: "https://compat.invalid"})
	callCount := 0
	client.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		observedQueries = append(observedQueries, request.URL.RawQuery)
		callCount++
		if callCount == 1 {
			return mockResp(`{"bars":{"AAPL":[{"c":1},{"c":2}]},"next_page_token":"p2"}`)(nil, request)
		}
		return mockResp(`{"bars":{"AAPL":[{"c":3}]},"next_page_token":null}`)(nil, request)
	}

	bars, err := client.GetMultiBars(
		[]string{"AAPL"},
		GetBarsRequest{PageLimit: 2, TotalLimit: 3},
	)
	require.NoError(t, err)
	require.Len(t, bars["AAPL"], 3)
	assert.Equal(t, []string{
		"adjustment=raw&limit=2&symbols=AAPL&timeframe=1Day",
		"adjustment=raw&limit=1&page_token=p2&symbols=AAPL&timeframe=1Day",
	}, observedQueries)
}

func TestHistoricalStockDefaultsAndEmptySymbolsParity(t *testing.T) {
	client := NewClient(ClientOpts{
		BaseURL:  "https://compat.invalid",
		Feed:     IEX,
		Currency: "EUR",
	})

	var gotPath, gotQuery string
	client.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		gotPath = request.URL.Path
		gotQuery = request.URL.RawQuery
		return mockResp(`{}`)(nil, request)
	}

	_, err := client.GetMultiTrades(nil, GetTradesRequest{})
	require.NoError(t, err)
	assert.Equal(t, "/v2/stocks/trades", gotPath)
	assert.Equal(t, "currency=EUR&feed=iex", gotQuery)

	_, err = client.GetMultiQuotes(
		[]string{"AAPL"},
		GetQuotesRequest{Feed: SIP, Currency: "CHF", AsOf: "2026-01-02", Sort: SortDesc},
	)
	require.NoError(t, err)
	assert.Equal(t, "/v2/stocks/quotes", gotPath)
	assert.Equal(t, "asof=2026-01-02&currency=CHF&feed=sip&sort=desc&symbols=AAPL", gotQuery)

	_, err = client.GetMultiBars(
		[]string{"AAPL", "MSFT"},
		GetBarsRequest{},
	)
	require.NoError(t, err)
	assert.Equal(t, "/v2/stocks/bars", gotPath)
	assert.Equal(
		t,
		"adjustment=raw&currency=EUR&feed=iex&symbols=AAPL%2CMSFT&timeframe=1Day",
		gotQuery,
	)

	_, err = client.GetMultiAuctions(
		[]string{"AAPL"},
		GetAuctionsRequest{},
	)
	require.NoError(t, err)
	assert.Equal(t, "/v2/stocks/auctions", gotPath)
	assert.Equal(t, "currency=EUR&feed=sip&symbols=AAPL", gotQuery)
}

func TestHistoricalCryptoPreservesFeedDefaultsOverridesAndEmptySymbols(t *testing.T) {
	client := NewClient(ClientOpts{
		BaseURL:    "https://compat.invalid",
		CryptoFeed: US1,
	})

	var gotPath, gotQuery string
	client.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		gotPath = request.URL.Path
		gotQuery = request.URL.RawQuery
		return mockResp(`{}`)(nil, request)
	}

	_, err := client.GetCryptoTrades("BTC/USD", GetCryptoTradesRequest{})
	require.NoError(t, err)
	assert.Equal(t, "/v1beta3/crypto/us-1/trades", gotPath)
	assert.Equal(t, "symbols=BTC%2FUSD", gotQuery)

	_, err = client.GetCryptoMultiTrades(nil, GetCryptoTradesRequest{CryptoFeed: US})
	require.NoError(t, err)
	assert.Equal(t, "/v1beta3/crypto/us/trades", gotPath)
	assert.Equal(t, "symbols=", gotQuery)

	_, err = client.GetCryptoQuotes("ETH/USD", GetCryptoQuotesRequest{})
	require.NoError(t, err)
	assert.Equal(t, "/v1beta3/crypto/us-1/quotes", gotPath)
	assert.Equal(t, "symbols=ETH%2FUSD", gotQuery)

	_, err = client.GetCryptoMultiQuotes(
		[]string{"ETH/USD"},
		GetCryptoQuotesRequest{CryptoFeed: BS1},
	)
	require.NoError(t, err)
	assert.Equal(t, "/v1beta3/crypto/bs-1/quotes", gotPath)
	assert.Equal(t, "symbols=ETH%2FUSD", gotQuery)

	_, err = client.GetCryptoMultiBars([]string{"BTC/USD"}, GetCryptoBarsRequest{})
	require.NoError(t, err)
	assert.Equal(t, "/v1beta3/crypto/us-1/bars", gotPath)
	assert.Equal(t, "symbols=BTC%2FUSD&timeframe=1Day", gotQuery)

	_, err = client.GetCryptoMultiBars(
		[]string{"BTC/USD"},
		GetCryptoBarsRequest{CryptoFeed: US, TimeFrame: NewTimeFrame(5, Min)},
	)
	require.NoError(t, err)
	assert.Equal(t, "/v1beta3/crypto/us/bars", gotPath)
	assert.Equal(t, "symbols=BTC%2FUSD&timeframe=5Min", gotQuery)
}

func TestHistoricalSingleSymbolWrappersAggregatePagesAndHandleMissingSymbol(t *testing.T) {
	t.Run("GetBars aggregates pages and returns nil slice when symbol missing", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusOK, http.StatusOK},
			bodies: []string{
				`{"bars":{"AAPL":[{"c":10}]},"next_page_token":"b2"}`,
				`{"bars":{"AAPL":[{"c":11}]},"next_page_token":null}`,
				`{"bars":{}}`,
			},
		}
		client := newScriptedClient(t, transport, -1)

		bars, err := client.GetBars("AAPL", GetBarsRequest{PageLimit: 1})
		require.NoError(t, err)
		require.Len(t, bars, 2)
		assert.Equal(t, 10.0, bars[0].Close)
		assert.Equal(t, 11.0, bars[1].Close)

		missing, err := client.GetBars("AAPL", GetBarsRequest{})
		require.NoError(t, err)
		assert.Nil(t, missing)
		require.Len(t, transport.responses, 3)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})

	t.Run("GetQuotes aggregates pages and returns nil slice when symbol missing", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusOK, http.StatusOK},
			bodies: []string{
				`{"quotes":{"AAPL":[{"bp":100.5,"ap":101.5}]},"next_page_token":"q2"}`,
				`{"quotes":{"AAPL":[{"bp":102.5,"ap":103.5}]},"next_page_token":null}`,
				`{"quotes":{}}`,
			},
		}
		client := newScriptedClient(t, transport, -1)

		quotes, err := client.GetQuotes("AAPL", GetQuotesRequest{PageLimit: 1})
		require.NoError(t, err)
		require.Len(t, quotes, 2)
		assert.Equal(t, 100.5, quotes[0].BidPrice)
		assert.Equal(t, 102.5, quotes[1].BidPrice)

		missing, err := client.GetQuotes("AAPL", GetQuotesRequest{})
		require.NoError(t, err)
		assert.Nil(t, missing)
		require.Len(t, transport.responses, 3)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})

	t.Run("GetAuctions aggregates pages and returns nil slice when symbol missing", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusOK, http.StatusOK},
			bodies: []string{
				`{"auctions":{"AAPL":[{"d":"2026-01-02"}]},"next_page_token":"a2"}`,
				`{"auctions":{"AAPL":[{"d":"2026-01-03"}]},"next_page_token":null}`,
				`{"auctions":{}}`,
			},
		}
		client := newScriptedClient(t, transport, -1)

		auctions, err := client.GetAuctions("AAPL", GetAuctionsRequest{PageLimit: 1})
		require.NoError(t, err)
		require.Len(t, auctions, 2)
		assert.Equal(t, "2026-01-02", auctions[0].Date.String())
		assert.Equal(t, "2026-01-03", auctions[1].Date.String())

		missing, err := client.GetAuctions("AAPL", GetAuctionsRequest{})
		require.NoError(t, err)
		assert.Nil(t, missing)
		require.Len(t, transport.responses, 3)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})

	t.Run("GetCryptoBars aggregates pages and returns nil slice when symbol missing", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusOK, http.StatusOK},
			bodies: []string{
				`{"bars":{"BTC/USD":[{"c":101.5}]},"next_page_token":"cb2"}`,
				`{"bars":{"BTC/USD":[{"c":102.5}]},"next_page_token":null}`,
				`{"bars":{}}`,
			},
		}
		client := newScriptedClient(t, transport, -1)

		bars, err := client.GetCryptoBars("BTC/USD", GetCryptoBarsRequest{PageLimit: 1})
		require.NoError(t, err)
		require.Len(t, bars, 2)
		assert.Equal(t, 101.5, bars[0].Close)
		assert.Equal(t, 102.5, bars[1].Close)

		missing, err := client.GetCryptoBars("BTC/USD", GetCryptoBarsRequest{})
		require.NoError(t, err)
		assert.Nil(t, missing)
		require.Len(t, transport.responses, 3)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})
}

func TestHistoricalCryptoMultiBarsAndQuotesAdvanceAcrossPages(t *testing.T) {
	t.Run("crypto multi bars advances across two pages", func(t *testing.T) {
		var observedPaths, observedQueries []string
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusOK},
			bodies: []string{
				`{"bars":{"BTC/USD":[{"c":101.5}]},"next_page_token":"cb-p2"}`,
				`{"bars":{"BTC/USD":[{"c":102.5}],"ETH/USD":[{"c":202.5}]},"next_page_token":null}`,
			},
		}
		client := NewClient(ClientOpts{
			BaseURL:    "https://compat.invalid",
			CryptoFeed: US1,
			RetryLimit: -1,
			RetryDelay: time.Nanosecond,
			HTTPClient: &http.Client{
				Transport: roundTripperFunc(func(request *http.Request) (*http.Response, error) {
					observedPaths = append(observedPaths, request.URL.Path)
					observedQueries = append(observedQueries, request.URL.RawQuery)
					return transport.RoundTrip(request)
				}),
			},
		})

		bars, err := client.GetCryptoMultiBars(
			[]string{"BTC/USD", "ETH/USD"},
			GetCryptoBarsRequest{PageLimit: 1},
		)
		require.NoError(t, err)
		require.Len(t, bars["BTC/USD"], 2)
		require.Len(t, bars["ETH/USD"], 1)
		assert.Equal(t, 102.5, bars["BTC/USD"][1].Close)
		assert.Equal(t, 202.5, bars["ETH/USD"][0].Close)
		assert.Equal(t, []string{
			"/v1beta3/crypto/us-1/bars",
			"/v1beta3/crypto/us-1/bars",
		}, observedPaths)
		assert.Equal(t, []string{
			"limit=1&symbols=BTC%2FUSD%2CETH%2FUSD&timeframe=1Day",
			"limit=1&page_token=cb-p2&symbols=BTC%2FUSD%2CETH%2FUSD&timeframe=1Day",
		}, observedQueries)
		require.Len(t, transport.responses, 2)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})

	t.Run("crypto multi quotes advances across two pages", func(t *testing.T) {
		var observedPaths, observedQueries []string
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusOK},
			bodies: []string{
				`{"quotes":{"ETH/USD":[{"bp":1800.5,"ap":1801.5}]},"next_page_token":"cq-p2"}`,
				`{"quotes":{"ETH/USD":[{"bp":1802.5,"ap":1803.5}]},"next_page_token":null}`,
			},
		}
		client := NewClient(ClientOpts{
			BaseURL:    "https://compat.invalid",
			CryptoFeed: BS1,
			RetryLimit: -1,
			RetryDelay: time.Nanosecond,
			HTTPClient: &http.Client{
				Transport: roundTripperFunc(func(request *http.Request) (*http.Response, error) {
					observedPaths = append(observedPaths, request.URL.Path)
					observedQueries = append(observedQueries, request.URL.RawQuery)
					return transport.RoundTrip(request)
				}),
			},
		})

		quotes, err := client.GetCryptoMultiQuotes(
			[]string{"ETH/USD"},
			GetCryptoQuotesRequest{PageLimit: 1},
		)
		require.NoError(t, err)
		require.Len(t, quotes["ETH/USD"], 2)
		assert.Equal(t, 1800.5, quotes["ETH/USD"][0].BidPrice)
		assert.Equal(t, 1802.5, quotes["ETH/USD"][1].BidPrice)
		assert.Equal(t, []string{
			"/v1beta3/crypto/bs-1/quotes",
			"/v1beta3/crypto/bs-1/quotes",
		}, observedPaths)
		assert.Equal(t, []string{
			"limit=1&symbols=ETH%2FUSD",
			"limit=1&page_token=cq-p2&symbols=ETH%2FUSD",
		}, observedQueries)
		require.Len(t, transport.responses, 2)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})
}

func TestHistoricalPaginationMalformedMetadataAndMidPageFailure(t *testing.T) {
	t.Run("nil transport response returns defensive error", func(t *testing.T) {
		client := NewClient(ClientOpts{BaseURL: "https://compat.invalid"})
		client.do = func(_ *Client, _ *http.Request) (*http.Response, error) {
			return nil, nil
		}

		got, err := client.GetMultiTrades([]string{"AAPL"}, GetTradesRequest{})
		require.Error(t, err)
		assert.Nil(t, got)
	})

	t.Run("rejects malformed next_page_token and closes body", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK},
			bodies: []string{
				`{"trades":{"AAPL":[{"i":1}]},"next_page_token":7}`,
			},
		}
		got, err := newScriptedClient(t, transport, -1).GetMultiTrades(
			[]string{"AAPL"},
			GetTradesRequest{},
		)
		require.Error(t, err)
		assert.Nil(t, got)
		require.Len(t, transport.responses, 1)
		assertClosedAfterDrain(t, transport.responses[0])
	})

	t.Run("mid-page failure returns nil map and closes all bodies", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusUnprocessableEntity},
			bodies: []string{
				`{"quotes":{"BTC/USD":[{"bp":100.5,"bs":1,"ap":101.5,"as":2}]},"next_page_token":"p2"}`,
				`{"code":42210000,"message":"second page rejected"}`,
			},
		}
		got, err := newScriptedClient(t, transport, -1).GetCryptoMultiQuotes(
			[]string{"BTC/USD"},
			GetCryptoQuotesRequest{PageLimit: 1},
		)
		require.Error(t, err)
		assert.Nil(t, got)
		require.Len(t, transport.responses, 2)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})
}

func TestOptionPaginationRejectsRepeatedTokens(t *testing.T) {
	t.Run("option trades", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusOK},
			bodies: []string{
				`{"trades":{"AAPL271217C00150000":[{}]},"next_page_token":"repeat"}`,
				`{"trades":{"AAPL271217C00150000":[{}]},"next_page_token":"repeat"}`,
			},
		}
		_, err := newScriptedClient(t, transport, -1).GetOptionTrades(
			"AAPL271217C00150000",
			GetOptionTradesRequest{},
		)
		require.ErrorIs(t, err, pagination.ErrRepeatedToken)
		require.Len(t, transport.responses, 2)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})

	t.Run("option snapshots", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusOK},
			bodies: []string{
				`{"snapshots":{"AAPL271217C00150000":{}},"next_page_token":"repeat"}`,
				`{"snapshots":{"AAPL271217C00150000":{}},"next_page_token":"repeat"}`,
			},
		}
		_, err := newScriptedClient(t, transport, -1).GetOptionSnapshots(
			[]string{"AAPL271217C00150000"},
			GetOptionSnapshotRequest{},
		)
		require.ErrorIs(t, err, pagination.ErrRepeatedToken)
		require.Len(t, transport.responses, 2)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})
}

func TestOptionPaginationEmptyTokenAdvancesOnceAndRejectsRepeat(t *testing.T) {
	t.Run("advances once on single empty token", func(t *testing.T) {
		var observedQueries []string
		client := NewClient(ClientOpts{BaseURL: "https://compat.invalid"})
		callCount := 0
		client.do = func(_ *Client, request *http.Request) (*http.Response, error) {
			observedQueries = append(observedQueries, request.URL.RawQuery)
			callCount++
			if callCount == 1 {
				return mockResp(`{"snapshots":{"AAPL271217C00150000":{}},"next_page_token":""}`)(nil, request)
			}
			return mockResp(`{"snapshots":{}}`)(nil, request)
		}

		snapshots, err := client.GetOptionChain("AAPL", GetOptionChainRequest{PageLimit: 1})
		require.NoError(t, err)
		require.Len(t, snapshots, 1)
		assert.Equal(t, []string{
			"limit=1",
			"limit=1&page_token=",
		}, observedQueries)
	})

	t.Run("rejects repeated empty token", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusOK},
			bodies: []string{
				`{"bars":{"AAPL271217C00150000":[{}]},"next_page_token":""}`,
				`{"bars":{"AAPL271217C00150000":[{}]},"next_page_token":""}`,
			},
		}
		_, err := newScriptedClient(t, transport, -1).GetMultiOptionBars(
			[]string{"AAPL271217C00150000"},
			GetOptionBarsRequest{},
		)
		require.ErrorIs(t, err, pagination.ErrRepeatedToken)
		require.Len(t, transport.responses, 2)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})
}

func TestOptionPaginationHandlesEmptyIntermediateOversizedAndDuplicateSnapshots(t *testing.T) {
	t.Run("option bars advances past empty page and retains oversized terminal page", func(t *testing.T) {
		var observedQueries []string
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusOK},
			bodies: []string{
				`{"bars":{},"next_page_token":"next"}`,
				`{"bars":{"AAPL271217C00150000":[{"c":1},{"c":2},{"c":3}]},"next_page_token":"next"}`,
			},
		}
		client := NewClient(ClientOpts{
			BaseURL:    "https://compat.invalid",
			RetryLimit: -1,
			RetryDelay: time.Nanosecond,
			HTTPClient: &http.Client{
				Transport: roundTripperFunc(func(request *http.Request) (*http.Response, error) {
					observedQueries = append(observedQueries, request.URL.RawQuery)
					return transport.RoundTrip(request)
				}),
			},
		})

		bars, err := client.GetOptionBars(
			"AAPL271217C00150000",
			GetOptionBarsRequest{PageLimit: 2, TotalLimit: 2},
		)
		require.NoError(t, err)
		require.Len(t, bars, 3)
		assert.Equal(t, []string{
			"limit=2&symbols=AAPL271217C00150000&timeframe=1Day",
			"limit=2&page_token=next&symbols=AAPL271217C00150000&timeframe=1Day",
		}, observedQueries)
		require.Len(t, transport.responses, 2)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})

	t.Run("option snapshots counts duplicate keys across pages and shrinks final limit", func(t *testing.T) {
		var observedQueries []string
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusOK},
			bodies: []string{
				`{"snapshots":{"AAPL271217C00150000":{"impliedVolatility":0.25},` +
					`"AAPL271217P00150000":{"impliedVolatility":0.30}},"next_page_token":"p2"}`,
				`{"snapshots":{"AAPL271217C00150000":{"impliedVolatility":0.35}},"next_page_token":"p2"}`,
			},
		}
		client := NewClient(ClientOpts{
			BaseURL:    "https://compat.invalid",
			RetryLimit: -1,
			RetryDelay: time.Nanosecond,
			HTTPClient: &http.Client{
				Transport: roundTripperFunc(func(request *http.Request) (*http.Response, error) {
					observedQueries = append(observedQueries, request.URL.RawQuery)
					return transport.RoundTrip(request)
				}),
			},
		})

		snapshots, err := client.GetOptionSnapshots(
			[]string{"AAPL271217C00150000", "AAPL271217P00150000"},
			GetOptionSnapshotRequest{PageLimit: 2, TotalLimit: 3},
		)
		require.NoError(t, err)
		require.Len(t, snapshots, 2)
		assert.Equal(t, 0.35, snapshots["AAPL271217C00150000"].ImpliedVolatility)
		assert.Equal(t, []string{
			"limit=2&symbols=AAPL271217C00150000%2CAAPL271217P00150000",
			"limit=1&page_token=p2&symbols=AAPL271217C00150000%2CAAPL271217P00150000",
		}, observedQueries)
		require.Len(t, transport.responses, 2)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})
}

func TestOptionChainQueryEncodingAndMidPageCleanup(t *testing.T) {
	t.Run("option chain encodes all filter parameters and advances pages", func(t *testing.T) {
		var observedPaths, observedQueries []string
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusOK},
			bodies: []string{
				`{"snapshots":{"AAPL271217C00150000":{"impliedVolatility":0.25}},"next_page_token":"oc-p2"}`,
				`{"snapshots":{"AAPL271217C00160000":{"impliedVolatility":0.28}},"next_page_token":null}`,
			},
		}
		client := NewClient(ClientOpts{
			BaseURL:    "https://compat.invalid",
			RetryLimit: -1,
			RetryDelay: time.Nanosecond,
			HTTPClient: &http.Client{
				Transport: roundTripperFunc(func(request *http.Request) (*http.Response, error) {
					observedPaths = append(observedPaths, request.URL.Path)
					observedQueries = append(observedQueries, request.URL.RawQuery)
					return transport.RoundTrip(request)
				}),
			},
		})

		snapshots, err := client.GetOptionChain("AAPL", GetOptionChainRequest{
			Feed:              OPRA,
			PageLimit:         1,
			Type:              Call,
			StrikePriceGte:    150.5,
			StrikePriceLte:    200.25,
			ExpirationDate:    civil.Date{Year: 2027, Month: time.December, Day: 17},
			ExpirationDateGte: civil.Date{Year: 2027, Month: time.January, Day: 1},
			ExpirationDateLte: civil.Date{Year: 2027, Month: time.December, Day: 31},
			RootSymbol:        "AAPL1",
		})
		require.NoError(t, err)
		require.Len(t, snapshots, 2)
		assert.Equal(t, []string{
			"/v1beta1/options/snapshots/AAPL",
			"/v1beta1/options/snapshots/AAPL",
		}, observedPaths)
		assert.Equal(t, []string{
			"expiration_date=2027-12-17&expiration_date_gte=2027-01-01&expiration_date_lte=2027-12-31" +
				"&feed=opra&limit=1&root_symbol=AAPL1&strike_price_gte=150.5&strike_price_lte=200.25&type=call",
			"expiration_date=2027-12-17&expiration_date_gte=2027-01-01&expiration_date_lte=2027-12-31" +
				"&feed=opra&limit=1&page_token=oc-p2&root_symbol=AAPL1&strike_price_gte=150.5&strike_price_lte=200.25&type=call",
		}, observedQueries)
		require.Len(t, transport.responses, 2)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})

	t.Run("option snapshot nil when symbol absent and mid-page failure closes bodies", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusOK, http.StatusUnprocessableEntity},
			bodies: []string{
				`{"snapshots":{}}`,
				`{"snapshots":{"AAPL271217C00150000":{}},"next_page_token":"p2"}`,
				`{"code":42210000,"message":"second page rejected"}`,
			},
		}
		client := newScriptedClient(t, transport, -1)

		missing, err := client.GetOptionSnapshot("AAPL271217C00150000", GetOptionSnapshotRequest{})
		require.NoError(t, err)
		assert.Nil(t, missing)

		got, err := client.GetOptionChain("AAPL", GetOptionChainRequest{PageLimit: 1})
		require.Error(t, err)
		assert.Nil(t, got)
		require.Len(t, transport.responses, 3)
		assert.True(t, transport.closedBeforeCall[2])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})

	t.Run("option trades rejects malformed next_page_token and closes body", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK},
			bodies:   []string{`{"trades":{"AAPL271217C00150000":[{}]},"next_page_token":7}`},
		}
		got, err := newScriptedClient(t, transport, -1).GetOptionMultiTrades(
			[]string{"AAPL271217C00150000"},
			GetOptionTradesRequest{},
		)
		require.Error(t, err)
		assert.Nil(t, got)
		require.Len(t, transport.responses, 1)
		assertClosedAfterDrain(t, transport.responses[0])
	})
}

func newsPagePayload(startID, count int, nextPageToken *string) string {
	var builder strings.Builder
	builder.WriteString(`{"news":[`)
	for i := range count {
		if i > 0 {
			builder.WriteByte(',')
		}
		fmt.Fprintf(&builder, `{"id":%d}`, startID+i)
	}
	builder.WriteString(`],"next_page_token":`)
	if nextPageToken == nil {
		builder.WriteString(`null}`)
	} else {
		fmt.Fprintf(&builder, `%q}`, *nextPageToken)
	}
	return builder.String()
}

func TestNewsPaginationDefaultsAndNoTotalLimit(t *testing.T) {
	t.Run("empty request suppresses openapi sort default and returns non-nil empty slice", func(t *testing.T) {
		var gotPath, gotQuery string
		client := NewClient(ClientOpts{BaseURL: "https://compat.invalid"})
		client.do = func(_ *Client, request *http.Request) (*http.Response, error) {
			gotPath = request.URL.Path
			gotQuery = request.URL.RawQuery
			return mockResp(`{"news":[],"next_page_token":null}`)(nil, request)
		}

		got, err := client.GetNews(GetNewsRequest{})
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.Empty(t, got)
		assert.Equal(t, "/v1beta1/news", gotPath)
		assert.Equal(t, "limit=50", gotQuery)
	})

	t.Run("default total limit shrinks final page and stops at 50", func(t *testing.T) {
		p2 := "news-p2"
		ignored := "news-p3"
		var observedQueries []string
		client := NewClient(ClientOpts{BaseURL: "https://compat.invalid"})
		callCount := 0
		client.do = func(_ *Client, request *http.Request) (*http.Response, error) {
			observedQueries = append(observedQueries, request.URL.RawQuery)
			callCount++
			if callCount == 1 {
				return mockResp(newsPagePayload(1, 30, &p2))(nil, request)
			}
			return mockResp(newsPagePayload(31, 20, &ignored))(nil, request)
		}

		got, err := client.GetNews(GetNewsRequest{PageLimit: 30})
		require.NoError(t, err)
		require.Len(t, got, 50)
		assert.Equal(t, 1, got[0].ID)
		assert.Equal(t, 50, got[49].ID)
		assert.Equal(t, []string{
			"limit=30",
			"limit=20&page_token=news-p2",
		}, observedQueries)
	})

	t.Run("no total limit continues past 50 items and encodes all filters", func(t *testing.T) {
		p2 := "news-p2"
		var observedQueries []string
		client := NewClient(ClientOpts{BaseURL: "https://compat.invalid"})
		callCount := 0
		client.do = func(_ *Client, request *http.Request) (*http.Response, error) {
			observedQueries = append(observedQueries, request.URL.RawQuery)
			callCount++
			if callCount == 1 {
				return mockResp(newsPagePayload(1, 30, &p2))(nil, request)
			}
			return mockResp(newsPagePayload(31, 25, nil))(nil, request)
		}

		got, err := client.GetNews(GetNewsRequest{
			Symbols:            []string{"AAPL", "TSLA"},
			Start:              time.Date(2026, time.January, 2, 0, 0, 0, 0, time.UTC),
			End:                time.Date(2026, time.January, 3, 0, 0, 0, 0, time.UTC),
			Sort:               SortAsc,
			IncludeContent:     true,
			ExcludeContentless: true,
			NoTotalLimit:       true,
		})
		require.NoError(t, err)
		require.Len(t, got, 55)
		assert.Equal(t, []string{
			"end=2026-01-03T00%3A00%3A00Z&exclude_contentless=true&include_content=true" +
				"&sort=asc&start=2026-01-02T00%3A00%3A00Z&symbols=AAPL%2CTSLA",
			"end=2026-01-03T00%3A00%3A00Z&exclude_contentless=true&include_content=true" +
				"&page_token=news-p2&sort=asc&start=2026-01-02T00%3A00%3A00Z&symbols=AAPL%2CTSLA",
		}, observedQueries)
	})
}

func TestNewsPaginationTokensOversizedAndErrors(t *testing.T) {
	t.Run("advances once on single empty token and rejects repeated empty token", func(t *testing.T) {
		var observedQueries []string
		client := NewClient(ClientOpts{BaseURL: "https://compat.invalid"})
		callCount := 0
		client.do = func(_ *Client, request *http.Request) (*http.Response, error) {
			observedQueries = append(observedQueries, request.URL.RawQuery)
			callCount++
			if callCount == 1 {
				return mockResp(`{"news":[{"id":1}],"next_page_token":""}`)(nil, request)
			}
			return mockResp(`{"news":[]}`)(nil, request)
		}

		got, err := client.GetNews(GetNewsRequest{PageLimit: 1})
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, []string{"limit=1", "limit=1&page_token="}, observedQueries)

		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusOK},
			bodies: []string{
				`{"news":[{"id":1}],"next_page_token":""}`,
				`{"news":[{"id":2}],"next_page_token":""}`,
			},
		}
		got, err = newScriptedClient(t, transport, -1).GetNews(GetNewsRequest{PageLimit: 1})
		require.ErrorIs(t, err, pagination.ErrRepeatedToken)
		assert.Nil(t, got)
		require.Len(t, transport.responses, 2)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})

	t.Run("rejects repeated non-empty token and closes page bodies", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusOK},
			bodies: []string{
				`{"news":[{"id":1}],"next_page_token":"repeat"}`,
				`{"news":[{"id":2}],"next_page_token":"repeat"}`,
			},
		}
		got, err := newScriptedClient(t, transport, -1).GetNews(GetNewsRequest{PageLimit: 1})
		require.ErrorIs(t, err, pagination.ErrRepeatedToken)
		assert.Nil(t, got)
		require.Len(t, transport.responses, 2)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})

	t.Run("empty intermediate page and oversized page exit before cycle check", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusOK},
			bodies: []string{
				`{"news":[],"next_page_token":"cycle"}`,
				`{"news":[{"id":1},{"id":2},{"id":3}],"next_page_token":"cycle"}`,
			},
		}
		got, err := newScriptedClient(t, transport, -1).GetNews(
			GetNewsRequest{PageLimit: 2, TotalLimit: 2},
		)
		require.NoError(t, err)
		require.Len(t, got, 3)
		require.Len(t, transport.responses, 2)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})

	t.Run("invalid base url and wrapped api, decode, and nil response errors", func(t *testing.T) {
		badURLClient := NewClient(ClientOpts{BaseURL: "http://[::1]:namedport"})
		badURLClient.do = func(_ *Client, _ *http.Request) (*http.Response, error) {
			t.Fatal("server should not be called on invalid news url")
			return nil, nil
		}
		_, err := badURLClient.GetNews(GetNewsRequest{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid news url:")

		apiTransport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusUnprocessableEntity},
			bodies:   []string{`{"code":42220000,"message":"news rejected"}`},
		}
		_, err = newScriptedClient(t, apiTransport, -1).GetNews(GetNewsRequest{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to get news:")
		var apiErr *alpaca.APIError
		require.ErrorAs(t, err, &apiErr)
		assert.Equal(t, 42220000, apiErr.Code)
		require.Len(t, apiTransport.responses, 1)
		assertClosedAfterDrain(t, apiTransport.responses[0])

		decodeTransport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK},
			bodies:   []string{`{"news":[{"id":1}],"next_page_token":7}`},
		}
		_, err = newScriptedClient(t, decodeTransport, -1).GetNews(GetNewsRequest{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to unmarshal news:")
		require.Len(t, decodeTransport.responses, 1)
		assertClosedAfterDrain(t, decodeTransport.responses[0])

		nilClient := NewClient(ClientOpts{BaseURL: "https://compat.invalid"})
		nilClient.do = func(_ *Client, _ *http.Request) (*http.Response, error) {
			return nil, nil
		}
		_, err = nilClient.GetNews(GetNewsRequest{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to get news:")
	})

	t.Run("mid-page api error discards partial news and closes all bodies", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusUnprocessableEntity},
			bodies: []string{
				`{"news":[{"id":1}],"next_page_token":"p2"}`,
				`{"code":42220001,"message":"second news page rejected"}`,
			},
		}
		got, err := newScriptedClient(t, transport, -1).GetNews(GetNewsRequest{PageLimit: 1})
		require.Error(t, err)
		assert.Nil(t, got)
		assert.Contains(t, err.Error(), "failed to get news:")
		var apiErr *alpaca.APIError
		require.ErrorAs(t, err, &apiErr)
		assert.Equal(t, 42220001, apiErr.Code)
		require.Len(t, transport.responses, 2)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})
}

func TestCorporateActionsPaginationQueryAccumulationAndCycles(t *testing.T) {
	t.Run("empty request suppresses openapi defaults", func(t *testing.T) {
		var gotPath, gotQuery string
		client := NewClient(ClientOpts{BaseURL: "https://compat.invalid"})
		client.do = func(_ *Client, request *http.Request) (*http.Response, error) {
			gotPath = request.URL.Path
			gotQuery = request.URL.RawQuery
			return mockResp(`{"corporate_actions":{},"next_page_token":null}`)(nil, request)
		}

		got, err := client.GetCorporateActions(GetCorporateActionsRequest{})
		require.NoError(t, err)
		assert.Equal(t, CorporateActions{}, got)
		assert.Equal(t, "/v1/corporate-actions", gotPath)
		assert.Empty(t, gotQuery)
	})

	t.Run("encodes filters, shrinks final page limit, and accumulates all 15 action slices", func(t *testing.T) {
		var observedQueries []string
		page1 := `{"corporate_actions":{` +
			`"reverse_splits":[{"id":"rs-1"}],"forward_splits":[{"id":"fs-1"}],` +
			`"unit_splits":[{"id":"us-1"}],"cash_dividends":[{"id":"cd-1"}],` +
			`"cash_mergers":[{"id":"cm-1"}],"stock_mergers":[{"id":"sm-1"}],` +
			`"stock_and_cash_mergers":[{"id":"scm-1"}],"stock_dividends":[{"id":"sd-1"}]` +
			`},"next_page_token":"ca-p2"}`
		page2 := `{"corporate_actions":{` +
			`"redemptions":[{"id":"rd-1"}],"spin_offs":[{"id":"so-1"}],` +
			`"name_changes":[{"id":"nc-1"}],"worthless_removals":[{"id":"wr-1"}],` +
			`"rights_distributions":[{"id":"rg-1"}],"partial_calls":[{"id":"pc-1"}],` +
			`"reorganizations":[{"id":"ro-1"}]` +
			`},"next_page_token":null}`
		client := NewClient(ClientOpts{BaseURL: "https://compat.invalid"})
		callCount := 0
		client.do = func(_ *Client, request *http.Request) (*http.Response, error) {
			observedQueries = append(observedQueries, request.URL.RawQuery)
			callCount++
			if callCount == 1 {
				return mockResp(page1)(nil, request)
			}
			return mockResp(page2)(nil, request)
		}

		got, err := client.GetCorporateActions(GetCorporateActionsRequest{
			Symbols:    []string{"AAPL", "MSFT"},
			Cusips:     []string{"037833100"},
			Types:      []string{"cash_dividend", "forward_split"},
			IDs:        []string{"id-1", "id-2"},
			Start:      civil.Date{Year: 2026, Month: time.January, Day: 1},
			End:        civil.Date{Year: 2026, Month: time.January, Day: 31},
			Sort:       SortAsc,
			PageLimit:  10,
			TotalLimit: 15,
		})
		require.NoError(t, err)
		require.Len(t, got.ReverseSplits, 1)
		require.Len(t, got.ForwardSplits, 1)
		require.Len(t, got.UnitSplits, 1)
		require.Len(t, got.CashDividends, 1)
		require.Len(t, got.CashMergers, 1)
		require.Len(t, got.StockMergers, 1)
		require.Len(t, got.StockAndCashMergers, 1)
		require.Len(t, got.StockDividends, 1)
		require.Len(t, got.Redemptions, 1)
		require.Len(t, got.SpinOffs, 1)
		require.Len(t, got.NameChanges, 1)
		require.Len(t, got.WorthlessRemovals, 1)
		require.Len(t, got.RightsDistributions, 1)
		require.Len(t, got.PartialCalls, 1)
		require.Len(t, got.Reorganizations, 1)
		assert.Equal(t, []string{
			"cusips=037833100&end=2026-01-31&ids=id-1%2Cid-2&limit=10" +
				"&sort=asc&start=2026-01-01&symbols=AAPL%2CMSFT&types=cash_dividend%2Cforward_split",
			"cusips=037833100&end=2026-01-31&ids=id-1%2Cid-2&limit=7&page_token=ca-p2" +
				"&sort=asc&start=2026-01-01&symbols=AAPL%2CMSFT&types=cash_dividend%2Cforward_split",
		}, observedQueries)
	})

	t.Run("empty intermediate page and oversized page exit before cycle check", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusOK},
			bodies: []string{
				`{"corporate_actions":{},"next_page_token":"cycle"}`,
				`{"corporate_actions":{"cash_dividends":[{"id":"ca-1"},{"id":"ca-2"},{"id":"ca-3"}]},` +
					`"next_page_token":"cycle"}`,
			},
		}
		got, err := newScriptedClient(t, transport, -1).GetCorporateActions(
			GetCorporateActionsRequest{PageLimit: 2, TotalLimit: 2},
		)
		require.NoError(t, err)
		require.Len(t, got.CashDividends, 3)
		require.Len(t, transport.responses, 2)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})

	t.Run("empty token advances once and repeated token preserves partial results", func(t *testing.T) {
		var observedQueries []string
		client := NewClient(ClientOpts{BaseURL: "https://compat.invalid"})
		callCount := 0
		client.do = func(_ *Client, request *http.Request) (*http.Response, error) {
			observedQueries = append(observedQueries, request.URL.RawQuery)
			callCount++
			if callCount == 1 {
				return mockResp(`{"corporate_actions":{"cash_dividends":[{"id":"ca-1"}]},"next_page_token":""}`)(
					nil,
					request,
				)
			}
			return mockResp(`{"corporate_actions":{}}`)(nil, request)
		}

		got, err := client.GetCorporateActions(GetCorporateActionsRequest{PageLimit: 1})
		require.NoError(t, err)
		require.Len(t, got.CashDividends, 1)
		assert.Equal(t, []string{"limit=1", "limit=1&page_token="}, observedQueries)

		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusOK},
			bodies: []string{
				`{"corporate_actions":{"cash_dividends":[{"id":"ca-1"}]},"next_page_token":"repeat"}`,
				`{"corporate_actions":{"cash_dividends":[{"id":"ca-2"}]},"next_page_token":"repeat"}`,
			},
		}
		got, err = newScriptedClient(t, transport, -1).GetCorporateActions(GetCorporateActionsRequest{})
		require.ErrorIs(t, err, pagination.ErrRepeatedToken)
		require.Len(t, got.CashDividends, 2)
		assert.Equal(t, "ca-1", got.CashDividends[0].ID)
		assert.Equal(t, "ca-2", got.CashDividends[1].ID)
		require.Len(t, transport.responses, 2)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})

	t.Run("rejects malformed next_page_token and closes body", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK},
			bodies:   []string{`{"corporate_actions":{"cash_dividends":[{"id":"ca-1"}]},"next_page_token":7}`},
		}
		got, err := newScriptedClient(t, transport, -1).GetCorporateActions(GetCorporateActionsRequest{})
		require.Error(t, err)
		assert.Equal(t, CorporateActions{}, got)
		require.Len(t, transport.responses, 1)
		assertClosedAfterDrain(t, transport.responses[0])
	})

	t.Run("mid-page api error preserves partial corporate actions and closes all bodies", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusUnprocessableEntity},
			bodies: []string{
				`{"corporate_actions":{"cash_dividends":[{"id":"ca-1"}]},"next_page_token":"p2"}`,
				`{"code":42220002,"message":"second corporate actions page rejected"}`,
			},
		}
		got, err := newScriptedClient(t, transport, -1).GetCorporateActions(
			GetCorporateActionsRequest{PageLimit: 1},
		)
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "failed to get")
		var apiErr *alpaca.APIError
		require.ErrorAs(t, err, &apiErr)
		assert.Equal(t, 42220002, apiErr.Code)
		require.Len(t, got.CashDividends, 1)
		assert.Equal(t, "ca-1", got.CashDividends[0].ID)
		require.Len(t, transport.responses, 2)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})
}
