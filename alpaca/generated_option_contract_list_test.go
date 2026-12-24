package alpaca

import (
	"net/http"
	"testing"
	"time"

	"cloud.google.com/go/civil"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/pagination"
)

func TestOptionContractPaginationRejectsRepeatedTokens(t *testing.T) {
	transport := &scriptedTransport{
		t:        t,
		statuses: []int{http.StatusOK, http.StatusOK},
		bodies: []string{
			`{"option_contracts":[{"id":"c1","symbol":"AAPL271217C00150000"}],"next_page_token":"repeat"}`,
			`{"option_contracts":[{"id":"c2","symbol":"AAPL271217C00160000"}],"next_page_token":"repeat"}`,
		},
	}
	_, err := newScriptedClient(t, transport, -1).GetOptionContracts(
		GetOptionContractsRequest{UnderlyingSymbols: "AAPL"},
	)
	require.ErrorIs(t, err, pagination.ErrRepeatedToken)
	require.Len(t, transport.responses, 2)
	assert.True(t, transport.closedBeforeCall[1])
	for _, response := range transport.responses {
		assertClosedAfterDrain(t, response)
	}
}

func TestOptionContractPaginationEmptyTokenAdvancesOnceAndRejectsRepeat(t *testing.T) {
	t.Run("advances once on single empty token", func(t *testing.T) {
		var observedQueries []string
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusOK},
			bodies: []string{
				`{"option_contracts":[{"id":"c1","symbol":"AAPL271217C00150000"}],"next_page_token":""}`,
				`{"option_contracts":[],"next_page_token":null}`,
			},
		}
		client := NewClient(ClientOpts{
			BaseURL:    "https://compat.invalid",
			RetryLimit: -1,
			RetryDelay: time.Nanosecond,
			HTTPClient: &http.Client{
				Transport: alpacaRoundTripperFunc(func(request *http.Request) (*http.Response, error) {
					observedQueries = append(observedQueries, request.URL.RawQuery)
					return transport.RoundTrip(request)
				}),
			},
		})

		contracts, err := client.GetOptionContracts(GetOptionContractsRequest{
			UnderlyingSymbols: "AAPL",
			PageLimit:         1,
		})
		require.NoError(t, err)
		require.Len(t, contracts, 1)
		assert.Equal(t, []string{
			"limit=1&show_deliverables=false&underlying_symbols=AAPL",
			"limit=1&page_token=&show_deliverables=false&underlying_symbols=AAPL",
		}, observedQueries)
		require.Len(t, transport.responses, 2)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})

	t.Run("rejects repeated empty token", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusOK},
			bodies: []string{
				`{"option_contracts":[{"id":"c1","symbol":"AAPL271217C00150000"}],"next_page_token":""}`,
				`{"option_contracts":[{"id":"c2","symbol":"AAPL271217C00160000"}],"next_page_token":""}`,
			},
		}
		_, err := newScriptedClient(t, transport, -1).GetOptionContracts(
			GetOptionContractsRequest{UnderlyingSymbols: "AAPL"},
		)
		require.ErrorIs(t, err, pagination.ErrRepeatedToken)
		require.Len(t, transport.responses, 2)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})
}

func TestOptionContractPaginationHandlesEmptyIntermediateOversizedAndShrink(t *testing.T) {
	t.Run("advances past empty intermediate page and keeps oversized final page", func(t *testing.T) {
		var observedQueries []string
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusOK},
			bodies: []string{
				`{"option_contracts":[],"next_page_token":"next"}`,
				`{"option_contracts":[{"id":"c1"},{"id":"c2"},{"id":"c3"}],"next_page_token":"next"}`,
			},
		}
		client := NewClient(ClientOpts{
			BaseURL:    "https://compat.invalid",
			RetryLimit: -1,
			RetryDelay: time.Nanosecond,
			HTTPClient: &http.Client{
				Transport: alpacaRoundTripperFunc(func(request *http.Request) (*http.Response, error) {
					observedQueries = append(observedQueries, request.URL.RawQuery)
					return transport.RoundTrip(request)
				}),
			},
		})

		contracts, err := client.GetOptionContracts(GetOptionContractsRequest{
			UnderlyingSymbols: "AAPL",
			PageLimit:         2,
			TotalLimit:        2,
		})
		require.NoError(t, err)
		require.Len(t, contracts, 3)
		assert.Equal(t, []string{
			"limit=2&show_deliverables=false&underlying_symbols=AAPL",
			"limit=2&page_token=next&show_deliverables=false&underlying_symbols=AAPL",
		}, observedQueries)
		require.Len(t, transport.responses, 2)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})

	t.Run("shrinks final page limit and returns non-nil empty slice when empty", func(t *testing.T) {
		var observedQueries []string
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK, http.StatusOK, http.StatusOK},
			bodies: []string{
				`{"option_contracts":[{"id":"c1"},{"id":"c2"}],"next_page_token":"p2"}`,
				`{"option_contracts":[{"id":"c3"}],"next_page_token":null}`,
				`{"option_contracts":[],"next_page_token":null}`,
			},
		}
		client := NewClient(ClientOpts{
			BaseURL:    "https://compat.invalid",
			RetryLimit: -1,
			RetryDelay: time.Nanosecond,
			HTTPClient: &http.Client{
				Transport: alpacaRoundTripperFunc(func(request *http.Request) (*http.Response, error) {
					observedQueries = append(observedQueries, request.URL.RawQuery)
					return transport.RoundTrip(request)
				}),
			},
		})

		contracts, err := client.GetOptionContracts(GetOptionContractsRequest{
			PageLimit:  2,
			TotalLimit: 3,
		})
		require.NoError(t, err)
		require.Len(t, contracts, 3)

		emptyContracts, err := client.GetOptionContracts(GetOptionContractsRequest{})
		require.NoError(t, err)
		require.NotNil(t, emptyContracts)
		assert.Empty(t, emptyContracts)

		assert.Equal(t, []string{
			"limit=2&show_deliverables=false",
			"limit=1&page_token=p2&show_deliverables=false",
			"show_deliverables=false",
		}, observedQueries)
		require.Len(t, transport.responses, 3)
		assert.True(t, transport.closedBeforeCall[1])
		for _, response := range transport.responses {
			assertClosedAfterDrain(t, response)
		}
	})
}

func TestOptionContractPaginationQueryFormattingAndErrorCleanup(t *testing.T) {
	t.Run("preserves full query parameters and decimal strike precision", func(t *testing.T) {
		var gotPath, gotQuery string
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK},
			bodies:   []string{`{"option_contracts":[],"next_page_token":null}`},
		}
		client := NewClient(ClientOpts{
			BaseURL:    "https://compat.invalid",
			RetryLimit: -1,
			RetryDelay: time.Nanosecond,
			HTTPClient: &http.Client{
				Transport: alpacaRoundTripperFunc(func(request *http.Request) (*http.Response, error) {
					gotPath = request.URL.Path
					gotQuery = request.URL.RawQuery
					return transport.RoundTrip(request)
				}),
			},
		})

		strikeGTE := decimal.RequireFromString("150.123456789")
		strikeLTE := decimal.RequireFromString("200.987654321")
		_, err := client.GetOptionContracts(GetOptionContractsRequest{
			UnderlyingSymbols:     "AAPL,MSFT",
			ShowDeliverable:       true,
			Status:                OptionStatusActive,
			ExpirationDate:        civil.Date{Year: 2027, Month: time.December, Day: 17},
			ExpirationDateGTE:     civil.Date{Year: 2027, Month: time.January, Day: 1},
			ExpirationDateLTE:     civil.Date{Year: 2027, Month: time.December, Day: 31},
			RootSymbol:            "AAPL",
			Type:                  OptionTypeCall,
			Style:                 OptionStyleAmerican,
			StrikePriceGTE:        strikeGTE,
			StrikePriceLTE:        strikeLTE,
			PennyProgramIndicator: true,
			PageLimit:             50,
		})
		require.NoError(t, err)
		assert.Equal(t, "/v2/options/contracts", gotPath)
		assert.Equal(
			t,
			"expiration_date=2027-12-17&expiration_date_gte=2027-01-01&expiration_date_lte=2027-12-31"+
				"&limit=50&ppind=true&root_symbol=AAPL&show_deliverables=true&status=active"+
				"&strike_price_gte=150.123456789&strike_price_lte=200.987654321&style=american"+
				"&type=call&underlying_symbols=AAPL%2CMSFT",
			gotQuery,
		)
	})

	t.Run("nil transport response returns defensive error", func(t *testing.T) {
		client := NewClient(ClientOpts{BaseURL: "https://compat.invalid"})
		client.do = func(_ *Client, _ *http.Request) (*http.Response, error) {
			return nil, nil
		}

		got, err := client.GetOptionContracts(GetOptionContractsRequest{UnderlyingSymbols: "AAPL"})
		require.ErrorContains(t, err, "nil response")
		assert.Nil(t, got)
	})

	t.Run("rejects malformed next_page_token and closes body", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK},
			bodies:   []string{`{"option_contracts":[{"id":"c1"}],"next_page_token":7}`},
		}
		got, err := newScriptedClient(t, transport, -1).GetOptionContracts(
			GetOptionContractsRequest{UnderlyingSymbols: "AAPL"},
		)
		require.Error(t, err)
		assert.Nil(t, got)
		require.Len(t, transport.responses, 1)
		assertClosedAfterDrain(t, transport.responses[0])
	})
}
