package marketdata

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStockLatestPreservesClientDefaultsAndRequestOverrides(t *testing.T) {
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

	_, err := client.GetLatestBars([]string{"AAPL", "MSFT"}, GetLatestBarRequest{})
	require.NoError(t, err)
	assert.Equal(t, "/v2/stocks/bars/latest", gotPath)
	assert.Equal(t, "currency=EUR&feed=iex&symbols=AAPL%2CMSFT", gotQuery)

	_, err = client.GetLatestQuotes([]string{"AAPL"}, GetLatestQuoteRequest{})
	require.NoError(t, err)
	assert.Equal(t, "/v2/stocks/quotes/latest", gotPath)
	assert.Equal(t, "currency=EUR&feed=iex&symbols=AAPL", gotQuery)

	_, err = client.GetLatestQuotes(
		[]string{"AAPL"},
		GetLatestQuoteRequest{Feed: OTC, Currency: "CHF"},
	)
	require.NoError(t, err)
	assert.Equal(t, "/v2/stocks/quotes/latest", gotPath)
	assert.Equal(t, "currency=CHF&feed=otc&symbols=AAPL", gotQuery)

	_, err = client.GetLatestTrades(
		[]string{"AAPL"},
		GetLatestTradeRequest{Feed: SIP, Currency: "GBP"},
	)
	require.NoError(t, err)
	assert.Equal(t, "/v2/stocks/trades/latest", gotPath)
	assert.Equal(t, "currency=GBP&feed=sip&symbols=AAPL", gotQuery)

	_, err = client.GetSnapshots(
		[]string{"AAPL"},
		GetSnapshotRequest{Feed: DelayedSIP, Currency: "CAD"},
	)
	require.NoError(t, err)
	assert.Equal(t, "/v2/stocks/snapshots", gotPath)
	assert.Equal(t, "currency=CAD&feed=delayed_sip&symbols=AAPL", gotQuery)
}

func TestCryptoLatestPreservesFeedDefaultsOverridesAndEmptySymbols(t *testing.T) {
	client := NewClient(ClientOpts{
		BaseURL:    "https://compat.invalid",
		CryptoFeed: US1,
	})

	var gotPath, gotRawQuery string
	client.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		gotPath = request.URL.Path
		gotRawQuery = request.URL.RawQuery
		return mockResp(`{}`)(nil, request)
	}

	_, err := client.GetLatestCryptoBars([]string{"BTC/USD"}, GetLatestCryptoBarRequest{})
	require.NoError(t, err)
	assert.Equal(t, "/v1beta3/crypto/us-1/latest/bars", gotPath)
	assert.Equal(t, "symbols=BTC%2FUSD", gotRawQuery)

	_, err = client.GetLatestCryptoTrades(
		nil,
		GetLatestCryptoTradeRequest{CryptoFeed: US},
	)
	require.NoError(t, err)
	assert.Equal(t, "/v1beta3/crypto/us/latest/trades", gotPath)
	assert.Equal(t, "symbols=", gotRawQuery)

	_, err = client.GetLatestCryptoQuotes(
		[]string{"ETH/USD"},
		GetLatestCryptoQuoteRequest{CryptoFeed: BS1},
	)
	require.NoError(t, err)
	assert.Equal(t, "/v1beta3/crypto/bs-1/latest/quotes", gotPath)
	assert.Equal(t, "symbols=ETH%2FUSD", gotRawQuery)

	_, err = client.GetCryptoSnapshots(
		[]string{"BTC/USD"},
		GetCryptoSnapshotRequest{},
	)
	require.NoError(t, err)
	assert.Equal(t, "/v1beta3/crypto/us-1/snapshots", gotPath)
	assert.Equal(t, "symbols=BTC%2FUSD", gotRawQuery)

	_, err = client.GetCryptoSnapshots(
		[]string{"BTC/USD"},
		GetCryptoSnapshotRequest{CryptoFeed: BS1},
	)
	require.NoError(t, err)
	assert.Equal(t, "/v1beta3/crypto/bs-1/snapshots", gotPath)
	assert.Equal(t, "symbols=BTC%2FUSD", gotRawQuery)
}

func TestOptionLatestPreservesClientDefaults(t *testing.T) {
	c := NewClient(ClientOpts{
		BaseURL:  "https://compat.invalid",
		Feed:     Indicative,
		Currency: "JPY",
	})
	c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		query := request.URL.Query()
		assert.Equal(t, "AAPL271217C00150000", query.Get("symbols"))
		assert.Equal(t, "indicative", query.Get("feed"))
		assert.Equal(t, "JPY", query.Get("currency"))
		return mockResp(`{"quotes":{}}`)(nil, request)
	}

	_, err := c.GetLatestOptionQuotes(
		[]string{"AAPL271217C00150000"},
		GetLatestOptionQuoteRequest{},
	)
	require.NoError(t, err)
}

func TestOptionLatestRequestFeedOverridesClientDefault(t *testing.T) {
	c := NewClient(ClientOpts{
		BaseURL: "https://compat.invalid",
		Feed:    Indicative,
	})
	c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		assert.Equal(t, "opra", request.URL.Query().Get("feed"))
		return mockResp(`{"trades":{}}`)(nil, request)
	}

	_, err := c.GetLatestOptionTrades(
		[]string{"AAPL271217C00150000"},
		GetLatestOptionTradeRequest{Feed: OPRA},
	)
	require.NoError(t, err)
}

func TestDirectReadsPreserveEmptyCollectionRequests(t *testing.T) {
	t.Run("stock latest quotes", func(t *testing.T) {
		c := NewClient(ClientOpts{BaseURL: "https://compat.invalid"})
		c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
			assert.False(t, request.URL.Query().Has("symbols"))
			return mockResp(`{"quotes":{}}`)(nil, request)
		}
		_, err := c.GetLatestQuotes(nil, GetLatestQuoteRequest{})
		require.NoError(t, err)
	})

	t.Run("stock latest bars", func(t *testing.T) {
		c := NewClient(ClientOpts{BaseURL: "https://compat.invalid"})
		c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
			assert.False(t, request.URL.Query().Has("symbols"))
			return mockResp(`{"bars":{}}`)(nil, request)
		}
		_, err := c.GetLatestBars(nil, GetLatestBarRequest{})
		require.NoError(t, err)
	})

	t.Run("stock latest trades", func(t *testing.T) {
		c := NewClient(ClientOpts{BaseURL: "https://compat.invalid"})
		c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
			assert.False(t, request.URL.Query().Has("symbols"))
			return mockResp(`{"trades":{}}`)(nil, request)
		}
		_, err := c.GetLatestTrades(nil, GetLatestTradeRequest{})
		require.NoError(t, err)
	})

	t.Run("stock snapshots", func(t *testing.T) {
		c := NewClient(ClientOpts{BaseURL: "https://compat.invalid"})
		c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
			assert.False(t, request.URL.Query().Has("symbols"))
			return mockResp(`{}`)(nil, request)
		}
		_, err := c.GetSnapshots(nil, GetSnapshotRequest{})
		require.NoError(t, err)
	})

	t.Run("option latest quotes", func(t *testing.T) {
		c := NewClient(ClientOpts{BaseURL: "https://compat.invalid"})
		c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
			assert.False(t, request.URL.Query().Has("symbols"))
			assert.False(t, request.URL.Query().Has("feed"))
			return mockResp(`{"quotes":{}}`)(nil, request)
		}
		_, err := c.GetLatestOptionQuotes(nil, GetLatestOptionQuoteRequest{})
		require.NoError(t, err)
	})

	t.Run("option latest trades", func(t *testing.T) {
		c := NewClient(ClientOpts{BaseURL: "https://compat.invalid"})
		c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
			assert.False(t, request.URL.Query().Has("symbols"))
			assert.False(t, request.URL.Query().Has("feed"))
			return mockResp(`{"trades":{}}`)(nil, request)
		}
		_, err := c.GetLatestOptionTrades(nil, GetLatestOptionTradeRequest{})
		require.NoError(t, err)
	})

	t.Run("fixed income latest prices", func(t *testing.T) {
		c := NewClient(ClientOpts{BaseURL: "https://compat.invalid"})
		c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
			assert.False(t, request.URL.Query().Has("isins"))
			return mockResp(`{"prices":{}}`)(nil, request)
		}
		_, err := c.GetFixedIncomeLatestPrices(nil)
		require.NoError(t, err)
	})

	t.Run("option snapshots empty symbols", func(t *testing.T) {
		c := NewClient(ClientOpts{BaseURL: "https://compat.invalid"})
		c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
			assert.Equal(t, "/v1beta1/options/snapshots", request.URL.Path)
			assert.False(t, request.URL.Query().Has("symbols"))
			assert.False(t, request.URL.Query().Has("feed"))
			assert.False(t, request.URL.Query().Has("limit"))
			return mockResp(`{"snapshots":{}}`)(nil, request)
		}
		_, err := c.GetOptionSnapshots(nil, GetOptionSnapshotRequest{})
		require.NoError(t, err)
	})
}

func TestOptionChainPreservesClientDefaults(t *testing.T) {
	c := NewClient(ClientOpts{
		BaseURL:  "https://compat.invalid",
		Feed:     Indicative,
		Currency: "JPY",
	})
	c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		assert.Equal(t, "/v1beta1/options/snapshots/AAPL", request.URL.Path)
		query := request.URL.Query()
		assert.Equal(t, "indicative", query.Get("feed"))
		assert.Equal(t, "JPY", query.Get("currency"))
		assert.False(t, query.Has("limit"))
		return mockResp(`{"snapshots":{}}`)(nil, request)
	}

	_, err := c.GetOptionChain("AAPL", GetOptionChainRequest{})
	require.NoError(t, err)
}

func TestOptionChainRequestFeedOverridesClientDefault(t *testing.T) {
	c := NewClient(ClientOpts{
		BaseURL: "https://compat.invalid",
		Feed:    Indicative,
	})
	c.do = func(_ *Client, request *http.Request) (*http.Response, error) {
		assert.Equal(t, "/v1beta1/options/snapshots/AAPL", request.URL.Path)
		assert.Equal(t, "opra", request.URL.Query().Get("feed"))
		return mockResp(`{"snapshots":{}}`)(nil, request)
	}

	_, err := c.GetOptionChain("AAPL", GetOptionChainRequest{Feed: OPRA})
	require.NoError(t, err)
}
