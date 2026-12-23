package alpaca

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetAssetUsesGeneratedRuntimeAndPublicConversion(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(
		writer http.ResponseWriter,
		request *http.Request,
	) {
		if request.Method != http.MethodGet ||
			request.URL.Path != "/v2/assets/AAPL" ||
			request.Header.Get("APCA-API-KEY-ID") != "key" ||
			request.Header.Get("APCA-API-SECRET-KEY") != "secret" ||
			request.Header.Get("User-Agent") != Version() {
			t.Errorf(
				"unexpected request: method=%s path=%s headers=%v",
				request.Method,
				request.URL.Path,
				request.Header,
			)
		}
		writer.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(writer).Encode(map[string]any{
			"id":                             "asset-id",
			"class":                          "us_equity",
			"exchange":                       "NASDAQ",
			"symbol":                         "AAPL",
			"name":                           "Apple Inc.",
			"status":                         "active",
			"tradable":                       true,
			"marginable":                     true,
			"maintenance_margin_requirement": 30,
			"shortable":                      true,
			"easy_to_borrow":                 true,
			"fractionable":                   true,
			"attributes":                     []string{"fractional_eh_enabled"},
		})
	}))
	defer server.Close()
	client := NewClient(ClientOpts{
		APIKey:     "key",
		APISecret:  "secret",
		BaseURL:    server.URL,
		RetryDelay: time.Nanosecond,
	})
	got, err := client.GetAsset("AAPL")
	require.NoError(t, err)
	assert.Equal(t, "asset-id", got.ID)
	assert.True(t, got.EasyToBorrow)
	assert.Equal(t, "NASDAQ", got.Exchange)
}

func TestGetAssetReturnsAPIError(t *testing.T) {
	rawErrorBody := `{"code":40410000,"message":"asset not found"}`
	server := httptest.NewServer(http.HandlerFunc(func(
		writer http.ResponseWriter,
		_ *http.Request,
	) {
		writer.Header().Set("X-Request-ID", "request-id")
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(http.StatusNotFound)
		_, _ = writer.Write([]byte(rawErrorBody))
	}))
	defer server.Close()
	client := NewClient(ClientOpts{
		BaseURL:    server.URL,
		RetryDelay: time.Nanosecond,
	})
	_, err := client.GetAsset("ABSENT")
	var apiError *APIError
	require.ErrorAs(t, err, &apiError)
	assert.Equal(t, http.StatusNotFound, apiError.StatusCode)
	assert.Equal(t, 40410000, apiError.Code)
	assert.Equal(t, "request-id", apiError.RequestID)
	assert.Equal(t, rawErrorBody, apiError.Body)
}

func TestGetAssetPreservesLegacySlashPath(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(
		writer http.ResponseWriter,
		request *http.Request,
	) {
		if request.RequestURI != "/v2/assets/BTC/USDT" {
			t.Errorf("request URI = %q, want legacy unescaped slash", request.RequestURI)
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{
			"class":"crypto",
			"exchange":"CRYPTO",
			"fractionable":true,
			"id":"asset-id",
			"marginable":false,
			"name":"Bitcoin / Tether",
			"shortable":false,
			"status":"active",
			"symbol":"BTC/USDT",
			"tradable":true
		}`))
	}))
	defer server.Close()
	client := NewClient(ClientOpts{
		BaseURL:    server.URL,
		RetryDelay: time.Nanosecond,
	})
	asset, err := client.GetAsset("BTC/USDT")
	require.NoError(t, err)
	assert.Equal(t, "BTC/USDT", asset.Symbol)
}

func TestLegacySymbolSlashesPreserveEncodedBasePathAndOtherSegments(t *testing.T) {
	for _, basePath := range []string{"", "/proxy%2Ftenant"} {
		name := "root-base-url"
		if basePath != "" {
			name = "encoded-base-path"
		}
		t.Run(name, func(t *testing.T) {
			var requestURIs []string
			server := httptest.NewServer(http.HandlerFunc(func(
				writer http.ResponseWriter,
				request *http.Request,
			) {
				requestURIs = append(requestURIs, request.RequestURI)
				writer.Header().Set("Content-Type", "application/json")
				if request.Method == http.MethodDelete &&
					!strings.Contains(request.URL.Path, "/v2/positions/") {
					writer.WriteHeader(http.StatusNoContent)
					return
				}
				_, _ = writer.Write([]byte(`{}`))
			}))
			defer server.Close()
			client := NewClient(ClientOpts{
				BaseURL:    server.URL + basePath,
				RetryLimit: -1,
			})

			_, err := client.GetAsset("BTC/USDT")
			require.NoError(t, err)
			_, err = client.GetAsset("BTC%2FUSDT")
			require.NoError(t, err)
			_, err = client.GetAsset("BTC%2fUSDT")
			require.NoError(t, err)
			_, err = client.GetPosition("BTC/USD")
			require.NoError(t, err)
			_, err = client.GetPosition("BTC%2FUSD")
			require.NoError(t, err)
			_, err = client.ClosePosition("BTC/USD", ClosePositionRequest{
				Qty: decimal.RequireFromString("0.125"),
			})
			require.NoError(t, err)
			_, err = client.ClosePosition("BTC%2FUSD", ClosePositionRequest{
				Qty: decimal.RequireFromString("0.125"),
			})
			require.NoError(t, err)
			_, err = client.ClosePosition("BTC%2fUSD", ClosePositionRequest{
				Qty: decimal.RequireFromString("0.125"),
			})
			require.NoError(t, err)
			require.NoError(t, client.RemoveSymbolFromWatchlist(
				"bad/id",
				RemoveSymbolFromWatchlistRequest{Symbol: "BTC/USD"},
			))
			require.NoError(t, client.RemoveSymbolFromWatchlist(
				"bad/id",
				RemoveSymbolFromWatchlistRequest{Symbol: "BTC%2FUSD"},
			))
			require.NoError(t, client.RemoveSymbolFromWatchlist(
				"bad/id",
				RemoveSymbolFromWatchlistRequest{Symbol: "BTC%2fUSD"},
			))

			assert.Equal(t, []string{
				basePath + "/v2/assets/BTC/USDT",
				basePath + "/v2/assets/BTC%2FUSDT",
				basePath + "/v2/assets/BTC%2fUSDT",
				basePath + "/v2/positions/BTC/USD?symbol=BTC%2FUSD",
				basePath + "/v2/positions/BTC%2FUSD?symbol=BTC%252FUSD",
				basePath + "/v2/positions/BTC/USD?qty=0.125",
				basePath + "/v2/positions/BTC%2FUSD?qty=0.125",
				basePath + "/v2/positions/BTC%2fUSD?qty=0.125",
				basePath + "/v2/watchlists/bad%2Fid/BTC/USD",
				basePath + "/v2/watchlists/bad%2Fid/BTC%2FUSD",
				basePath + "/v2/watchlists/bad%2Fid/BTC%2fUSD",
			}, requestURIs)
		})
	}
}
