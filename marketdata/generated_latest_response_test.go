package marketdata

import (
	"math"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/marketdata"
)

func TestGeneratedLatestResponsesPreservePublicUint32Range(t *testing.T) {
	t.Run("stock quote", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK},
			bodies: []string{
				`{"quotes":{"AAPL":{"bs":2147483648,"as":4294967295}}}`,
			},
		}
		quotes, err := newScriptedClient(t, transport, -1).GetLatestQuotes(
			[]string{"AAPL"},
			GetLatestQuoteRequest{},
		)
		require.NoError(t, err)
		assert.Equal(t, uint32(2147483648), quotes["AAPL"].BidSize)
		assert.Equal(t, uint32(math.MaxUint32), quotes["AAPL"].AskSize)
		assertClosedAfterDrain(t, transport.responses[0])
	})

	t.Run("option quote", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK},
			bodies: []string{
				`{"quotes":{"AAPL271217C00150000":{"bs":4294967295,"as":4294967295}}}`,
			},
		}
		quotes, err := newScriptedClient(t, transport, -1).GetLatestOptionQuotes(
			[]string{"AAPL271217C00150000"},
			GetLatestOptionQuoteRequest{},
		)
		require.NoError(t, err)
		assert.Equal(t, uint32(math.MaxUint32), quotes["AAPL271217C00150000"].BidSize)
		assert.Equal(t, uint32(math.MaxUint32), quotes["AAPL271217C00150000"].AskSize)
		assertClosedAfterDrain(t, transport.responses[0])
	})

	t.Run("option trade", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK},
			bodies: []string{
				`{"trades":{"AAPL271217C00150000":{"s":4294967295}}}`,
			},
		}
		trades, err := newScriptedClient(t, transport, -1).GetLatestOptionTrades(
			[]string{"AAPL271217C00150000"},
			GetLatestOptionTradeRequest{},
		)
		require.NoError(t, err)
		assert.Equal(t, uint32(math.MaxUint32), trades["AAPL271217C00150000"].Size)
		assertClosedAfterDrain(t, transport.responses[0])
	})
}

func TestGeneratedLatestResponsesPreservePublicBodySemantics(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{name: "empty 200", status: http.StatusOK},
		{name: "empty 204", status: http.StatusNoContent},
		{name: "malformed JSON", status: http.StatusOK, body: `{"quotes":`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			transport := &scriptedTransport{
				t:        t,
				statuses: []int{test.status},
				bodies:   []string{test.body},
			}
			_, err := newScriptedClient(t, transport, -1).GetLatestQuotes(
				[]string{"AAPL"},
				GetLatestQuoteRequest{},
			)
			require.Error(t, err)
			var generatedError *generated.GenericOpenAPIError
			assert.NotErrorAs(t, err, &generatedError)
			require.Len(t, transport.responses, 1)
			assertClosedAfterDrain(t, transport.responses[0])
		})
	}

	t.Run("null", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK},
			bodies:   []string{"null"},
		}
		quotes, err := newScriptedClient(t, transport, -1).GetLatestQuotes(
			[]string{"AAPL"},
			GetLatestQuoteRequest{},
		)
		require.NoError(t, err)
		assert.Nil(t, quotes)
		assertClosedAfterDrain(t, transport.responses[0])
	})
}

func TestGeneratedLatestReadsFailClosedOnNilResponse(t *testing.T) {
	newClient := func(resp *http.Response) *Client {
		c := NewClient(ClientOpts{BaseURL: "https://compat.invalid"})
		c.do = func(_ *Client, _ *http.Request) (*http.Response, error) {
			return resp, nil
		}
		return c
	}

	cases := []struct {
		name string
		call func(*Client) error
	}{
		{
			name: "GetLatestBars",
			call: func(c *Client) error {
				_, err := c.GetLatestBars([]string{"AAPL"}, GetLatestBarRequest{})
				return err
			},
		},
		{
			name: "GetLatestQuotes",
			call: func(c *Client) error {
				_, err := c.GetLatestQuotes([]string{"AAPL"}, GetLatestQuoteRequest{})
				return err
			},
		},
		{
			name: "GetLatestTrades",
			call: func(c *Client) error {
				_, err := c.GetLatestTrades([]string{"AAPL"}, GetLatestTradeRequest{})
				return err
			},
		},
		{
			name: "GetSnapshots",
			call: func(c *Client) error {
				_, err := c.GetSnapshots([]string{"AAPL"}, GetSnapshotRequest{})
				return err
			},
		},
		{
			name: "GetLatestCryptoBars",
			call: func(c *Client) error {
				_, err := c.GetLatestCryptoBars([]string{"BTC/USD"}, GetLatestCryptoBarRequest{})
				return err
			},
		},
		{
			name: "GetLatestCryptoTrades",
			call: func(c *Client) error {
				_, err := c.GetLatestCryptoTrades([]string{"BTC/USD"}, GetLatestCryptoTradeRequest{})
				return err
			},
		},
		{
			name: "GetLatestCryptoQuotes",
			call: func(c *Client) error {
				_, err := c.GetLatestCryptoQuotes([]string{"BTC/USD"}, GetLatestCryptoQuoteRequest{})
				return err
			},
		},
		{
			name: "GetCryptoSnapshots",
			call: func(c *Client) error {
				_, err := c.GetCryptoSnapshots([]string{"BTC/USD"}, GetCryptoSnapshotRequest{})
				return err
			},
		},
		{
			name: "GetLatestOptionQuotes",
			call: func(c *Client) error {
				_, err := c.GetLatestOptionQuotes([]string{"AAPL271217C00150000"}, GetLatestOptionQuoteRequest{})
				return err
			},
		},
		{
			name: "GetLatestOptionTrades",
			call: func(c *Client) error {
				_, err := c.GetLatestOptionTrades([]string{"AAPL271217C00150000"}, GetLatestOptionTradeRequest{})
				return err
			},
		},
		{
			name: "GetFixedIncomeLatestPrices",
			call: func(c *Client) error {
				_, err := c.GetFixedIncomeLatestPrices([]string{"US912828YV68"})
				return err
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name+"/nil-response", func(t *testing.T) {
			err := tc.call(newClient(nil))
			require.Error(t, err)
			assert.Contains(t, err.Error(), "nil response")
		})
		t.Run(tc.name+"/nil-body", func(t *testing.T) {
			err := tc.call(newClient(&http.Response{StatusCode: http.StatusOK}))
			require.Error(t, err)
		})
	}
}
