package alpaca

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/mailru/easyjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
)

func TestGeneratedTradingSingularReadsPreservePublicBodySemantics(t *testing.T) {
	reads := []struct {
		name   string
		call   func(*Client) (any, error)
		decode func([]byte) error
	}{
		{
			name: "account",
			call: func(client *Client) (any, error) { return client.GetAccount() },
			decode: func(body []byte) error {
				var value Account
				return easyjson.Unmarshal(body, &value)
			},
		},
		{
			name: "account configurations",
			call: func(client *Client) (any, error) {
				return client.GetAccountConfigurations()
			},
			decode: func(body []byte) error {
				var value AccountConfigurations
				return easyjson.Unmarshal(body, &value)
			},
		},
		{
			name: "portfolio history",
			call: func(client *Client) (any, error) {
				return client.GetPortfolioHistory(GetPortfolioHistoryRequest{})
			},
			decode: func(body []byte) error {
				var value PortfolioHistory
				return easyjson.Unmarshal(body, &value)
			},
		},
		{
			name: "position",
			call: func(client *Client) (any, error) {
				return client.GetPosition("AAPL")
			},
			decode: func(body []byte) error {
				var value Position
				return easyjson.Unmarshal(body, &value)
			},
		},
		{
			name: "clock",
			call: func(client *Client) (any, error) {
				return client.GetClock()
			},
			decode: func(body []byte) error {
				var value Clock
				return easyjson.Unmarshal(body, &value)
			},
		},
		{
			name: "order",
			call: func(client *Client) (any, error) {
				return client.GetOrder("order-id")
			},
			decode: func(body []byte) error {
				var value Order
				return easyjson.Unmarshal(body, &value)
			},
		},
		{
			name: "order by client ID",
			call: func(client *Client) (any, error) {
				return client.GetOrderByClientOrderID("client-order-id")
			},
			decode: func(body []byte) error {
				var value Order
				return easyjson.Unmarshal(body, &value)
			},
		},
		{
			name: "asset",
			call: func(client *Client) (any, error) {
				return client.GetAsset("AAPL")
			},
			decode: func(body []byte) error {
				var value Asset
				return easyjson.Unmarshal(body, &value)
			},
		},
		{
			name: "option contract",
			call: func(client *Client) (any, error) {
				return client.GetOptionContract("AAPL271217C00150000")
			},
			decode: func(body []byte) error {
				var value OptionContract
				return easyjson.Unmarshal(body, &value)
			},
		},
		{
			name: "announcement",
			call: func(client *Client) (any, error) {
				return client.GetAnnouncement("announcement-id")
			},
			decode: func(body []byte) error {
				var value Announcement
				return easyjson.Unmarshal(body, &value)
			},
		},
		{
			name: "watchlist",
			call: func(client *Client) (any, error) {
				return client.GetWatchlist("watchlist-id")
			},
			decode: func(body []byte) error {
				var value Watchlist
				return easyjson.Unmarshal(body, &value)
			},
		},
	}
	responses := []struct {
		name       string
		status     int
		body       string
		wantError  bool
		wantNonNil bool
	}{
		{"empty 200", http.StatusOK, "", true, false},
		{"empty 204", http.StatusNoContent, "", true, false},
		{"null", http.StatusOK, "null", false, true},
		{"empty object", http.StatusOK, "{}", false, true},
		{"malformed", http.StatusOK, "{", true, false},
	}

	for _, read := range reads {
		for _, response := range responses {
			t.Run(read.name+"/"+response.name, func(t *testing.T) {
				transport := &scriptedTransport{
					t:        t,
					statuses: []int{response.status},
					bodies:   []string{response.body},
				}
				value, err := read.call(newScriptedClient(t, transport, -1))
				if response.wantError {
					require.Error(t, err)
					assert.Nil(t, value)
					expected := read.decode([]byte(response.body))
					require.Error(t, expected)
					assert.Equal(t, reflect.TypeOf(expected), reflect.TypeOf(err))
					assert.Equal(t, expected.Error(), err.Error())
					var generatedError *generated.GenericOpenAPIError
					assert.NotErrorAs(t, err, &generatedError,
						"public read leaked generated error identity")
				} else {
					require.NoError(t, err)
					if response.wantNonNil {
						require.NotNil(t, value)
					}
				}
				require.Len(t, transport.responses, 1)
				assertClosedAfterDrain(t, transport.responses[0])
			})
		}
	}
}

func TestGeneratedTradingCollectionReadsPreserveNilAndEmptySlices(t *testing.T) {
	reads := []struct {
		name string
		call func(*Client) (bool, int, error)
	}{
		{
			name: "account activities",
			call: func(client *Client) (bool, int, error) {
				values, err := client.GetAccountActivities(GetAccountActivitiesRequest{})
				return values == nil, len(values), err
			},
		},
		{
			name: "positions",
			call: func(client *Client) (bool, int, error) {
				values, err := client.GetPositions()
				return values == nil, len(values), err
			},
		},
		{
			name: "calendar",
			call: func(client *Client) (bool, int, error) {
				values, err := client.GetCalendar(GetCalendarRequest{})
				return values == nil, len(values), err
			},
		},
		{
			name: "orders",
			call: func(client *Client) (bool, int, error) {
				values, err := client.GetOrders(GetOrdersRequest{})
				return values == nil, len(values), err
			},
		},
		{
			name: "assets",
			call: func(client *Client) (bool, int, error) {
				values, err := client.GetAssets(GetAssetsRequest{})
				return values == nil, len(values), err
			},
		},
		{
			name: "announcements",
			call: func(client *Client) (bool, int, error) {
				values, err := client.GetAnnouncements(GetAnnouncementsRequest{})
				return values == nil, len(values), err
			},
		},
		{
			name: "watchlists",
			call: func(client *Client) (bool, int, error) {
				values, err := client.GetWatchlists()
				return values == nil, len(values), err
			},
		},
	}
	for _, read := range reads {
		for _, response := range []struct {
			name    string
			body    string
			wantNil bool
		}{
			{"null", "null", true},
			{"empty array", "[]", false},
		} {
			t.Run(read.name+"/"+response.name, func(t *testing.T) {
				transport := &scriptedTransport{
					t:        t,
					statuses: []int{http.StatusOK},
					bodies:   []string{response.body},
				}
				nilSlice, length, err := read.call(newScriptedClient(t, transport, -1))
				require.NoError(t, err)
				assert.Equal(t, response.wantNil, nilSlice)
				assert.Zero(t, length)
				require.Len(t, transport.responses, 1)
				assertClosedAfterDrain(t, transport.responses[0])
			})
		}
	}
}

func TestGeneratedTradingReadsAcceptPublicNumericDecimals(t *testing.T) {
	t.Run("position", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK},
			bodies: []string{`{
				"qty":1.25,
				"qty_available":2.5,
				"avg_entry_price":3.75,
				"cost_basis":4.5,
				"market_value":5.25
			}`},
		}
		position, err := newScriptedClient(t, transport, -1).GetPosition("AAPL")
		require.NoError(t, err)
		assert.Equal(t, "1.25", position.Qty.String())
		assert.Equal(t, "2.5", position.QtyAvailable.String())
		assert.Equal(t, "3.75", position.AvgEntryPrice.String())
		assert.Equal(t, "4.5", position.CostBasis.String())
		require.NotNil(t, position.MarketValue)
		assert.Equal(t, "5.25", position.MarketValue.String())
	})

	t.Run("order", func(t *testing.T) {
		transport := &scriptedTransport{
			t:        t,
			statuses: []int{http.StatusOK},
			bodies: []string{`{
				"qty":1.25,
				"filled_qty":2.5,
				"filled_avg_price":3.75,
				"limit_price":4.5,
				"stop_price":5.25
			}`},
		}
		order, err := newScriptedClient(t, transport, -1).GetOrder("order-id")
		require.NoError(t, err)
		require.NotNil(t, order.Qty)
		assert.Equal(t, "1.25", order.Qty.String())
		assert.Equal(t, "2.5", order.FilledQty.String())
		require.NotNil(t, order.FilledAvgPrice)
		assert.Equal(t, "3.75", order.FilledAvgPrice.String())
		require.NotNil(t, order.LimitPrice)
		assert.Equal(t, "4.5", order.LimitPrice.String())
		require.NotNil(t, order.StopPrice)
		assert.Equal(t, "5.25", order.StopPrice.String())
	})
}

func TestGeneratedAssetReadPreservesMaintenanceMarginPrecision(t *testing.T) {
	for _, value := range []uint{16_777_215, 16_777_216, 16_777_217} {
		t.Run(strconv.FormatUint(uint64(value), 10), func(t *testing.T) {
			transport := &scriptedTransport{
				t:        t,
				statuses: []int{http.StatusOK},
				bodies: []string{fmt.Sprintf(
					`{"maintenance_margin_requirement":%d}`,
					value,
				)},
			}
			asset, err := newScriptedClient(t, transport, -1).GetAsset("AAPL")
			require.NoError(t, err)
			assert.Equal(t, value, asset.MaintenanceMarginRequirement)
		})
	}
}

func TestGeneratedTradingReadPreservesRedirectedTransportError(t *testing.T) {
	sentinel := errors.New("transport failure")
	calls := 0
	client := NewClient(ClientOpts{
		BaseURL: "https://origin.example",
		HTTPClient: &http.Client{Transport: alpacaRoundTripperFunc(
			func(request *http.Request) (*http.Response, error) {
				calls++
				if calls == 1 {
					return &http.Response{
						StatusCode: http.StatusFound,
						Header: http.Header{
							"Location": {"/redirected"},
						},
						Body:    http.NoBody,
						Request: request,
					}, nil
				}
				return nil, sentinel
			},
		)},
		RetryLimit: -1,
	})

	_, err := client.GetAccount()
	require.Error(t, err)
	var transportError *url.Error
	require.ErrorAs(t, err, &transportError)
	assert.Equal(t, "https://origin.example/redirected", transportError.URL)
	require.ErrorIs(t, transportError, sentinel)
	assert.Same(t, sentinel, transportError.Err)
	assert.Equal(t, 2, calls)
}

func TestGeneratedTradingReadClosesRateLimitedBodiesAcrossRetries(t *testing.T) {
	t.Run("recovers after 429 and closes every response once", func(t *testing.T) {
		transport := &scriptedTransport{
			t: t,
			statuses: []int{
				http.StatusTooManyRequests,
				http.StatusTooManyRequests,
				http.StatusOK,
			},
			bodies: []string{
				"rate limited 1",
				"rate limited 2",
				`{"id":"acct-retry","status":"ACTIVE"}`,
			},
		}
		account, err := newScriptedClient(t, transport, 3).GetAccount()
		require.NoError(t, err)
		require.NotNil(t, account)
		assert.Equal(t, "acct-retry", account.ID)

		require.Len(t, transport.responses, 3)
		assert.True(t, transport.closedBeforeCall[1],
			"first 429 response body must close before second attempt")
		assert.True(t, transport.closedBeforeCall[2],
			"second 429 response body must close before third attempt")
		for index, response := range transport.responses {
			assertClosedAfterDrain(t, response, "attempt %d", index)
		}
	})

	t.Run("exhausts retry limit and returns APIError with all bodies closed once", func(t *testing.T) {
		transport := &scriptedTransport{
			t: t,
			statuses: []int{
				http.StatusTooManyRequests,
				http.StatusTooManyRequests,
				http.StatusTooManyRequests,
			},
			bodies: []string{
				"rate limited 1",
				"rate limited 2",
				`{"code":42910000,"message":"rate limit exceeded"}`,
			},
		}
		_, err := newScriptedClient(t, transport, 2).GetOrders(GetOrdersRequest{})
		require.Error(t, err)
		var apiErr *APIError
		require.ErrorAs(t, err, &apiErr)
		assert.Equal(t, http.StatusTooManyRequests, apiErr.StatusCode)
		assert.Equal(t, 42910000, apiErr.Code)
		assert.Equal(t, "rate limit exceeded", apiErr.Message)

		var generatedError *generated.GenericOpenAPIError
		assert.NotErrorAs(t, err, &generatedError)

		require.Len(t, transport.responses, 3)
		assert.True(t, transport.closedBeforeCall[1])
		assert.True(t, transport.closedBeforeCall[2])
		for index, response := range transport.responses {
			assertClosedAfterDrain(t, response, "attempt %d", index)
		}
	})
}

func TestGeneratedTradingReadPreservesNonJSONGatewayErrorVerbatim(t *testing.T) {
	htmlBody := "<html>\n<head><title>403 Forbidden</title></head>\n<body><h1>403 Forbidden</h1></body>\n</html>\n"
	tracked := &trackingBody{r: strings.NewReader(htmlBody)}
	client := NewClient(ClientOpts{
		BaseURL: "https://origin.example",
		HTTPClient: &http.Client{Transport: alpacaRoundTripperFunc(
			func(request *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusForbidden,
					Status:     http.StatusText(http.StatusForbidden),
					Header: http.Header{
						"Content-Type": {"text/html"},
						"X-Request-Id": {"req-gateway-403"},
					},
					Body:    tracked,
					Request: request,
				}, nil
			},
		)},
		RetryLimit: -1,
	})

	_, err := client.GetPosition("AAPL")
	require.Error(t, err)
	var apiErr *APIError
	require.ErrorAs(t, err, &apiErr)
	assert.Equal(t, http.StatusForbidden, apiErr.StatusCode)
	assert.Zero(t, apiErr.Code)
	assert.Equal(t, htmlBody, apiErr.Message)
	assert.Equal(t, "req-gateway-403", apiErr.RequestID)

	var generatedError *generated.GenericOpenAPIError
	assert.NotErrorAs(t, err, &generatedError)
	assertClosedAfterDrain(t, tracked)
}

func TestGeneratedTradingReadsFailClosedOnNilTransportResponseAndBody(t *testing.T) {
	reads := []struct {
		name string
		call func(*Client) (bool, error)
	}{
		{
			name: "account",
			call: func(client *Client) (bool, error) {
				v, err := client.GetAccount()
				return v == nil, err
			},
		},
		{
			name: "account configurations",
			call: func(client *Client) (bool, error) {
				v, err := client.GetAccountConfigurations()
				return v == nil, err
			},
		},
		{
			name: "account activities",
			call: func(client *Client) (bool, error) {
				v, err := client.GetAccountActivities(GetAccountActivitiesRequest{})
				return v == nil, err
			},
		},
		{
			name: "portfolio history",
			call: func(client *Client) (bool, error) {
				v, err := client.GetPortfolioHistory(GetPortfolioHistoryRequest{})
				return v == nil, err
			},
		},
		{
			name: "positions",
			call: func(client *Client) (bool, error) {
				v, err := client.GetPositions()
				return v == nil, err
			},
		},
		{
			name: "position",
			call: func(client *Client) (bool, error) {
				v, err := client.GetPosition("AAPL")
				return v == nil, err
			},
		},
		{
			name: "clock",
			call: func(client *Client) (bool, error) {
				v, err := client.GetClock()
				return v == nil, err
			},
		},
		{
			name: "calendar",
			call: func(client *Client) (bool, error) {
				v, err := client.GetCalendar(GetCalendarRequest{})
				return v == nil, err
			},
		},
		{
			name: "orders",
			call: func(client *Client) (bool, error) {
				v, err := client.GetOrders(GetOrdersRequest{})
				return v == nil, err
			},
		},
		{
			name: "order",
			call: func(client *Client) (bool, error) {
				v, err := client.GetOrder("order-id")
				return v == nil, err
			},
		},
		{
			name: "order by client ID",
			call: func(client *Client) (bool, error) {
				v, err := client.GetOrderByClientOrderID("client-order-id")
				return v == nil, err
			},
		},
		{
			name: "assets",
			call: func(client *Client) (bool, error) {
				v, err := client.GetAssets(GetAssetsRequest{})
				return v == nil, err
			},
		},
		{
			name: "asset",
			call: func(client *Client) (bool, error) {
				v, err := client.GetAsset("AAPL")
				return v == nil, err
			},
		},
		{
			name: "option contract",
			call: func(client *Client) (bool, error) {
				v, err := client.GetOptionContract("AAPL271217C00150000")
				return v == nil, err
			},
		},
		{
			name: "announcements",
			call: func(client *Client) (bool, error) {
				v, err := client.GetAnnouncements(GetAnnouncementsRequest{})
				return v == nil, err
			},
		},
		{
			name: "announcement",
			call: func(client *Client) (bool, error) {
				v, err := client.GetAnnouncement("announcement-id")
				return v == nil, err
			},
		},
		{
			name: "watchlists",
			call: func(client *Client) (bool, error) {
				v, err := client.GetWatchlists()
				return v == nil, err
			},
		},
		{
			name: "watchlist",
			call: func(client *Client) (bool, error) {
				v, err := client.GetWatchlist("watchlist-id")
				return v == nil, err
			},
		},
	}

	cases := []struct {
		name string
		do   func(*Client, *http.Request) (*http.Response, error)
	}{
		{
			name: "nil response",
			do: func(*Client, *http.Request) (*http.Response, error) {
				return nil, nil
			},
		},
		{
			name: "nil body",
			do: func(_ *Client, request *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       nil,
					Request:    request,
				}, nil
			},
		},
	}

	for _, read := range reads {
		for _, tc := range cases {
			t.Run(read.name+"/"+tc.name, func(t *testing.T) {
				client := NewClient(ClientOpts{BaseURL: "https://example.com"})
				client.do = tc.do
				isNil, err := read.call(client)
				require.Error(t, err)
				assert.True(t, isNil)
			})
		}
	}
}
