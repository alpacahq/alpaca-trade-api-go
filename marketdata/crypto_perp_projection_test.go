package marketdata

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLatestCryptoPerpSingleProjectionsHandleMissingSymbol(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		callTrade bool
	}{
		{name: "empty trades", body: `{"trades":{}}`, callTrade: true},
		{name: "null trades", body: `{"trades":null}`, callTrade: true},
		{name: "absent trade symbol", body: `{"trades":{"ETH/USD":{}}}`, callTrade: true},
		{name: "empty quotes", body: `{"quotes":{}}`},
		{name: "null quotes", body: `{"quotes":null}`},
		{name: "absent quote symbol", body: `{"quotes":{"ETH/USD":{}}}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := NewClient(ClientOpts{BaseURL: "https://compat.invalid"})
			client.do = func(_ *Client, request *http.Request) (*http.Response, error) {
				assert.Contains(t, request.URL.Path, "/v1beta1/crypto-perps/global/latest/")
				return mockResp(test.body)(nil, request)
			}
			if test.callTrade {
				value, err := client.GetLatestCryptoPerpTrade(
					"BTC/USD",
					GetLatestCryptoTradeRequest{},
				)
				require.NoError(t, err)
				assert.Nil(t, value)
				return
			}
			value, err := client.GetLatestCryptoPerpQuote(
				"BTC/USD",
				GetLatestCryptoQuoteRequest{},
			)
			require.NoError(t, err)
			assert.Nil(t, value)
		})
	}
}
