package alpaca

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/mailru/easyjson"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
)

type typedTradingMutationCase struct {
	name   string
	call   func(*Client) (any, error)
	decode func([]byte) error
}

func typedTradingMutationCases() []typedTradingMutationCase {
	decodeConfigurations := func(body []byte) error {
		var value AccountConfigurations
		return easyjson.Unmarshal(body, &value)
	}
	decodeOrder := func(body []byte) error {
		var value Order
		return easyjson.Unmarshal(body, &value)
	}
	decodeWatchlist := func(body []byte) error {
		var value Watchlist
		return easyjson.Unmarshal(body, &value)
	}
	return []typedTradingMutationCase{
		{
			name: "account configurations",
			call: func(client *Client) (any, error) {
				return client.UpdateAccountConfigurations(
					UpdateAccountConfigurationsRequest{},
				)
			},
			decode: decodeConfigurations,
		},
		{
			name: "place order",
			call: func(client *Client) (any, error) {
				return client.PlaceOrder(PlaceOrderRequest{})
			},
			decode: decodeOrder,
		},
		{
			name: "replace order",
			call: func(client *Client) (any, error) {
				return client.ReplaceOrder("order-id", ReplaceOrderRequest{})
			},
			decode: decodeOrder,
		},
		{
			name: "close position",
			call: func(client *Client) (any, error) {
				return client.ClosePosition("AAPL", ClosePositionRequest{})
			},
			decode: decodeOrder,
		},
		{
			name: "create watchlist",
			call: func(client *Client) (any, error) {
				return client.CreateWatchlist(CreateWatchlistRequest{})
			},
			decode: decodeWatchlist,
		},
		{
			name: "update watchlist",
			call: func(client *Client) (any, error) {
				return client.UpdateWatchlist("watchlist-id", UpdateWatchlistRequest{})
			},
			decode: decodeWatchlist,
		},
		{
			name: "add watchlist symbol",
			call: func(client *Client) (any, error) {
				return client.AddSymbolToWatchlist(
					"watchlist-id",
					AddSymbolToWatchlistRequest{Symbol: "AAPL"},
				)
			},
			decode: decodeWatchlist,
		},
	}
}

func TestGeneratedTradingMutationRequestBodiesPreservePublicJSON(t *testing.T) {
	tests := []struct {
		name     string
		method   string
		path     string
		wantBody string
		response string
		call     func(*Client) error
	}{
		{
			name:   "account configurations",
			method: http.MethodPatch,
			path:   "/v2/account/configurations",
			wantBody: `{"dtbp_check":"both","trade_confirm_email":"none",` +
				`"suspend_trade":false,"no_shorting":true,"fractional_trading":false}`,
			response: `{}`,
			call: func(client *Client) error {
				_, err := client.UpdateAccountConfigurations(
					UpdateAccountConfigurationsRequest{
						DtbpCheck:         "both",
						TradeConfirmEmail: "none",
						NoShorting:        true,
					},
				)
				return err
			},
		},
		{
			name:   "replace order",
			method: http.MethodPatch,
			path:   "/v2/orders/order-id",
			wantBody: `{"qty":"0.123456789123456789","limit_price":"123.456789123456789",` +
				`"stop_price":null,"trail":null,"time_in_force":"day","client_order_id":"replacement"}`,
			response: `{"qty":0.123456789123456789,"limit_price":123.456789123456789}`,
			call: func(client *Client) error {
				qty := decimal.RequireFromString("0.123456789123456789")
				limit := decimal.RequireFromString("123.456789123456789")
				order, err := client.ReplaceOrder("order-id", ReplaceOrderRequest{
					Qty:           &qty,
					LimitPrice:    &limit,
					TimeInForce:   Day,
					ClientOrderID: "replacement",
				})
				if err == nil {
					require.Equal(t, qty.String(), order.Qty.String())
					require.Equal(t, limit.String(), order.LimitPrice.String())
				}
				return err
			},
		},
		{
			name:     "create watchlist nil symbols",
			method:   http.MethodPost,
			path:     "/v2/watchlists",
			wantBody: `{"name":"empty","symbols":null}`,
			response: `{}`,
			call: func(client *Client) error {
				_, err := client.CreateWatchlist(CreateWatchlistRequest{Name: "empty"})
				return err
			},
		},
		{
			name:     "update watchlist empty symbols",
			method:   http.MethodPut,
			path:     "/v2/watchlists/watchlist-id",
			wantBody: `{"name":"empty","symbols":[]}`,
			response: `{}`,
			call: func(client *Client) error {
				_, err := client.UpdateWatchlist(
					"watchlist-id",
					UpdateWatchlistRequest{Name: "empty", Symbols: []string{}},
				)
				return err
			},
		},
		{
			name:     "add watchlist symbol",
			method:   http.MethodPost,
			path:     "/v2/watchlists/watchlist-id",
			wantBody: `{"symbol":"BTC/USD"}`,
			response: `{}`,
			call: func(client *Client) error {
				_, err := client.AddSymbolToWatchlist(
					"watchlist-id",
					AddSymbolToWatchlistRequest{Symbol: "BTC/USD"},
				)
				return err
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(
				writer http.ResponseWriter,
				request *http.Request,
			) {
				assert.Equal(t, test.method, request.Method)
				assert.Equal(t, test.path, request.RequestURI)
				assert.Empty(t, request.Header.Get("Content-Type"))
				body, err := io.ReadAll(request.Body)
				if assert.NoError(t, err) {
					assert.Equal(t, int64(len(body)), request.ContentLength)
					assert.JSONEq(t, test.wantBody, string(body))
				}
				writer.Header().Set("Content-Type", "application/json")
				_, _ = writer.Write([]byte(test.response))
			}))
			defer server.Close()

			client := NewClient(ClientOpts{BaseURL: server.URL, RetryLimit: -1})
			require.NoError(t, test.call(client))
		})
	}
}

func TestGeneratedPlaceOrderRequestBodiesPreservePublicJSON(t *testing.T) {
	qty := decimal.RequireFromString("0.123456789123456789")
	notional := decimal.RequireFromString("250.75")
	limit := decimal.RequireFromString("123.456789123456789")
	takeProfitLimit := decimal.RequireFromString("150.5")
	stopLossStop := decimal.RequireFromString("110.25")
	stopLossLimit := decimal.RequireFromString("109.75")
	trailPrice := decimal.RequireFromString("2.5")
	trailPercent := decimal.RequireFromString("1.25")

	tests := []struct {
		name     string
		req      PlaceOrderRequest
		wantBody string
	}{
		{
			name: "qty limit extended hours omits empty position intent",
			req: PlaceOrderRequest{
				Symbol:        "AAPL",
				Qty:           &qty,
				Side:          Buy,
				Type:          Limit,
				TimeInForce:   Day,
				LimitPrice:    &limit,
				ExtendedHours: true,
				ClientOrderID: "limit-order",
			},
			wantBody: `{"symbol":"AAPL","qty":"0.123456789123456789","notional":null,` +
				`"side":"buy","type":"limit","time_in_force":"day",` +
				`"limit_price":"123.456789123456789","extended_hours":true,"stop_price":null,` +
				`"client_order_id":"limit-order","order_class":"","take_profit":null,` +
				`"stop_loss":null,"trail_price":null,"trail_percent":null,"legs":null}`,
		},
		{
			name: "notional order with position intent",
			req: PlaceOrderRequest{
				Symbol:         "MSFT",
				Notional:       &notional,
				Side:           Buy,
				Type:           Market,
				TimeInForce:    Day,
				PositionIntent: BuyToOpen,
			},
			wantBody: `{"symbol":"MSFT","qty":null,"notional":"250.75",` +
				`"side":"buy","type":"market","time_in_force":"day","limit_price":null,` +
				`"extended_hours":false,"stop_price":null,"client_order_id":"","order_class":"",` +
				`"take_profit":null,"stop_loss":null,"trail_price":null,"trail_percent":null,` +
				`"position_intent":"buy_to_open","legs":null}`,
		},
		{
			name: "bracket take profit and stop loss",
			req: PlaceOrderRequest{
				Symbol:      "AAPL",
				Qty:         &qty,
				Side:        Buy,
				Type:        Market,
				TimeInForce: GTC,
				OrderClass:  Bracket,
				TakeProfit:  &TakeProfit{LimitPrice: &takeProfitLimit},
				StopLoss: &StopLoss{
					StopPrice:  &stopLossStop,
					LimitPrice: &stopLossLimit,
				},
			},
			wantBody: `{"symbol":"AAPL","qty":"0.123456789123456789","notional":null,` +
				`"side":"buy","type":"market","time_in_force":"gtc","limit_price":null,` +
				`"extended_hours":false,"stop_price":null,"client_order_id":"",` +
				`"order_class":"bracket","take_profit":{"limit_price":"150.5"},` +
				`"stop_loss":{"limit_price":"109.75","stop_price":"110.25"},` +
				`"trail_price":null,"trail_percent":null,"legs":null}`,
		},
		{
			name: "trailing stop price and percent",
			req: PlaceOrderRequest{
				Symbol:       "NVDA",
				Qty:          &qty,
				Side:         Sell,
				Type:         TrailingStop,
				TimeInForce:  Day,
				TrailPrice:   &trailPrice,
				TrailPercent: &trailPercent,
			},
			wantBody: `{"symbol":"NVDA","qty":"0.123456789123456789","notional":null,` +
				`"side":"sell","type":"trailing_stop","time_in_force":"day","limit_price":null,` +
				`"extended_hours":false,"stop_price":null,"client_order_id":"","order_class":"",` +
				`"take_profit":null,"stop_loss":null,"trail_price":"2.5","trail_percent":"1.25",` +
				`"legs":null}`,
		},
		{
			name: "mleg option legs",
			req: PlaceOrderRequest{
				Qty:         &qty,
				Type:        Limit,
				TimeInForce: Day,
				LimitPrice:  &limit,
				OrderClass:  MLeg,
				Legs: []Leg{
					{
						Side:           Buy,
						PositionIntent: BuyToOpen,
						Symbol:         "AAPL271217C00150000",
						RatioQty:       decimal.NewFromInt(1),
					},
					{
						Side:           Sell,
						PositionIntent: SellToOpen,
						Symbol:         "AAPL271217C00160000",
						RatioQty:       decimal.NewFromInt(2),
					},
				},
			},
			wantBody: `{"symbol":"","qty":"0.123456789123456789","notional":null,` +
				`"side":"","type":"limit","time_in_force":"day",` +
				`"limit_price":"123.456789123456789","extended_hours":false,"stop_price":null,` +
				`"client_order_id":"","order_class":"mleg","take_profit":null,"stop_loss":null,` +
				`"trail_price":null,"trail_percent":null,"legs":[` +
				`{"side":"buy","position_intent":"buy_to_open",` +
				`"symbol":"AAPL271217C00150000","ratio_qty":"1"},` +
				`{"side":"sell","position_intent":"sell_to_open",` +
				`"symbol":"AAPL271217C00160000","ratio_qty":"2"}]}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(
				writer http.ResponseWriter,
				request *http.Request,
			) {
				assert.Equal(t, http.MethodPost, request.Method)
				assert.Equal(t, "/v2/orders", request.RequestURI)
				assert.Empty(t, request.Header.Get("Content-Type"))
				body, err := io.ReadAll(request.Body)
				if assert.NoError(t, err) {
					assert.Equal(t, int64(len(body)), request.ContentLength)
					assert.JSONEq(t, test.wantBody, string(body))
				}
				writer.Header().Set("Content-Type", "application/json")
				_, _ = writer.Write([]byte(`{"id":"order-1","qty":0.123456789123456789}`))
			}))
			defer server.Close()

			client := NewClient(ClientOpts{BaseURL: server.URL, RetryLimit: -1})
			order, err := client.PlaceOrder(test.req)
			require.NoError(t, err)
			require.NotNil(t, order)
			assert.Equal(t, "order-1", order.ID)
			assert.Equal(t, qty.String(), order.Qty.String())
		})
	}
}

func TestGeneratedTradingMutationsSetReplayableOutboundRequestBody(t *testing.T) {
	cases := []struct {
		name string
		call func(*Client) (any, error)
	}{
		{
			name: "account configurations",
			call: func(client *Client) (any, error) {
				return client.UpdateAccountConfigurations(UpdateAccountConfigurationsRequest{})
			},
		},
		{
			name: "place order",
			call: func(client *Client) (any, error) {
				return client.PlaceOrder(PlaceOrderRequest{})
			},
		},
		{
			name: "replace order",
			call: func(client *Client) (any, error) {
				return client.ReplaceOrder("order-id", ReplaceOrderRequest{})
			},
		},
		{
			name: "create watchlist",
			call: func(client *Client) (any, error) {
				return client.CreateWatchlist(CreateWatchlistRequest{})
			},
		},
		{
			name: "update watchlist",
			call: func(client *Client) (any, error) {
				return client.UpdateWatchlist("watchlist-id", UpdateWatchlistRequest{})
			},
		},
		{
			name: "add watchlist symbol",
			call: func(client *Client) (any, error) {
				return client.AddSymbolToWatchlist(
					"watchlist-id",
					AddSymbolToWatchlistRequest{Symbol: "AAPL"},
				)
			},
		},
	}

	for _, mutation := range cases {
		t.Run(mutation.name, func(t *testing.T) {
			called := false
			client := NewClient(ClientOpts{
				BaseURL: "https://example.com",
				HTTPClient: &http.Client{Transport: alpacaRoundTripperFunc(
					func(request *http.Request) (*http.Response, error) {
						called = true
						assert.Empty(t, request.Header.Get("Content-Type"))
						require.NotNil(t, request.Body)
						body, err := io.ReadAll(request.Body)
						require.NoError(t, err)
						assert.NotEmpty(t, body)
						assert.Equal(t, int64(len(body)), request.ContentLength)
						require.NotNil(t, request.GetBody)
						for range 2 {
							replay, replayErr := request.GetBody()
							require.NoError(t, replayErr)
							replayed, readErr := io.ReadAll(replay)
							require.NoError(t, readErr)
							require.NoError(t, replay.Close())
							assert.Equal(t, body, replayed)
						}
						return &http.Response{
							StatusCode: http.StatusOK,
							Status:     http.StatusText(http.StatusOK),
							Header:     http.Header{"Content-Type": {"application/json"}},
							Body:       io.NopCloser(strings.NewReader(`{}`)),
							Request:    request,
						}, nil
					},
				)},
				RetryLimit: -1,
			})

			value, err := mutation.call(client)
			require.NoError(t, err)
			require.NotNil(t, value)
			assert.True(t, called)
		})
	}
}

func TestGeneratedAddSymbolToWatchlistValidatesEmptySymbol(t *testing.T) {
	transport := &scriptedTransport{t: t}
	watchlist, err := newScriptedClient(t, transport, -1).AddSymbolToWatchlist(
		"watchlist-id",
		AddSymbolToWatchlistRequest{},
	)
	require.ErrorIs(t, err, ErrSymbolMissing)
	assert.Nil(t, watchlist)
	assert.Empty(t, transport.responses)
}

func TestGeneratedRemoveSymbolFromWatchlistValidatesEmptySymbol(t *testing.T) {
	transport := &scriptedTransport{t: t}
	err := newScriptedClient(t, transport, -1).RemoveSymbolFromWatchlist(
		"watchlist-id",
		RemoveSymbolFromWatchlistRequest{},
	)
	require.ErrorIs(t, err, ErrSymbolMissing)
	assert.Empty(t, transport.responses)
}

func TestGeneratedTradingTypedMutationsPreservePublicResponseSemantics(t *testing.T) {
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
	for _, mutation := range typedTradingMutationCases() {
		for _, response := range responses {
			t.Run(mutation.name+"/"+response.name, func(t *testing.T) {
				transport := &scriptedTransport{
					t:        t,
					statuses: []int{response.status},
					bodies:   []string{response.body},
				}
				value, err := mutation.call(newScriptedClient(t, transport, -1))
				if response.wantError {
					require.Error(t, err)
					assert.Nil(t, value)
					expected := mutation.decode([]byte(response.body))
					require.Error(t, expected)
					assert.Equal(t, reflect.TypeOf(expected), reflect.TypeOf(err))
					assert.Equal(t, expected.Error(), err.Error())
					var generatedError *generated.GenericOpenAPIError
					assert.NotErrorAs(t, err, &generatedError)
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

func TestGeneratedTradingMutationsDoNotRetryRateLimitedRequests(t *testing.T) {
	type rateLimitCase struct {
		name        string
		successBody string
		call        func(*Client) error
	}
	typedCases := typedTradingMutationCases()
	cases := make([]rateLimitCase, 0, len(typedCases)+5)
	for _, mutation := range typedCases {
		cases = append(cases, rateLimitCase{
			name:        mutation.name,
			successBody: `{}`,
			call: func(client *Client) error {
				value, err := mutation.call(client)
				assert.Nil(t, value)
				return err
			},
		})
	}
	cases = append(cases,
		rateLimitCase{
			name: "cancel order",
			call: func(client *Client) error {
				return client.CancelOrder("order-id")
			},
		},
		rateLimitCase{
			name:        "cancel all orders",
			successBody: `[]`,
			call: func(client *Client) error {
				return client.CancelAllOrders()
			},
		},
		rateLimitCase{
			name:        "close all positions",
			successBody: `[]`,
			call: func(client *Client) error {
				orders, err := client.CloseAllPositions(CloseAllPositionsRequest{})
				assert.Nil(t, orders)
				return err
			},
		},
		rateLimitCase{
			name: "remove watchlist symbol",
			call: func(client *Client) error {
				return client.RemoveSymbolFromWatchlist(
					"watchlist-id",
					RemoveSymbolFromWatchlistRequest{Symbol: "AAPL"},
				)
			},
		},
		rateLimitCase{
			name: "delete watchlist",
			call: func(client *Client) error {
				return client.DeleteWatchlist("watchlist-id")
			},
		},
	)

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			transport := &scriptedTransport{
				t:        t,
				statuses: []int{http.StatusTooManyRequests, http.StatusOK},
				bodies: []string{
					`{"code":42910000,"message":"rate limit exceeded"}`,
					test.successBody,
				},
			}
			err := test.call(newScriptedClient(t, transport, 3))
			var apiError *APIError
			require.ErrorAs(t, err, &apiError)
			assert.Equal(t, http.StatusTooManyRequests, apiError.StatusCode)
			assert.Equal(t, 42910000, apiError.Code)
			assert.Equal(t, "rate limit exceeded", apiError.Message)
			var generatedError *generated.GenericOpenAPIError
			assert.NotErrorAs(t, err, &generatedError)
			require.Len(t, transport.responses, 1,
				"non-safe mutation must not retry on 429")
			assertClosedAfterDrain(t, transport.responses[0])
		})
	}
}

func TestGeneratedTradingMutationAPIErrorsRemainPublic(t *testing.T) {
	transport := &scriptedTransport{
		t:        t,
		statuses: []int{http.StatusUnprocessableEntity},
		bodies:   []string{`{"code":42210000,"message":"rejected"}`},
	}
	_, err := newScriptedClient(t, transport, -1).ReplaceOrder(
		"order-id",
		ReplaceOrderRequest{},
	)
	var apiError *APIError
	require.ErrorAs(t, err, &apiError)
	assert.Equal(t, 42210000, apiError.Code)
	assert.Equal(t, "rejected", apiError.Message)
	assert.Equal(t, reflect.TypeOf((*APIError)(nil)), reflect.TypeOf(err))
	require.Len(t, transport.responses, 1)
	assertClosedAfterDrain(t, transport.responses[0])
}

func TestGeneratedTradingMutationsFailClosedOnNilResponse(t *testing.T) {
	newClient := func(resp *http.Response) *Client {
		c := NewClient(ClientOpts{BaseURL: "https://example.com"})
		c.do = func(_ *Client, _ *http.Request) (*http.Response, error) {
			return resp, nil
		}
		return c
	}

	for _, mutation := range typedTradingMutationCases() {
		t.Run(mutation.name+"/nil-response", func(t *testing.T) {
			value, err := mutation.call(newClient(nil))
			assert.Nil(t, value)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "nil response")
			var generatedError *generated.GenericOpenAPIError
			assert.NotErrorAs(t, err, &generatedError)
		})
		t.Run(mutation.name+"/nil-body", func(t *testing.T) {
			value, err := mutation.call(newClient(&http.Response{StatusCode: http.StatusOK}))
			assert.Nil(t, value)
			require.ErrorIs(t, err, io.EOF)
			var generatedError *generated.GenericOpenAPIError
			assert.NotErrorAs(t, err, &generatedError)
		})
	}

	t.Run("close all positions/nil-response", func(t *testing.T) {
		orders, err := newClient(nil).CloseAllPositions(CloseAllPositionsRequest{})
		assert.Nil(t, orders)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "nil response")
		var generatedError *generated.GenericOpenAPIError
		assert.NotErrorAs(t, err, &generatedError)
	})
	t.Run("close all positions/nil-body", func(t *testing.T) {
		orders, err := newClient(&http.Response{StatusCode: http.StatusOK}).
			CloseAllPositions(CloseAllPositionsRequest{})
		assert.Nil(t, orders)
		require.Error(t, err)
		var generatedError *generated.GenericOpenAPIError
		assert.NotErrorAs(t, err, &generatedError)
	})
}

func TestGeneratedTradingMutationsPreserveLegacySlashPaths(t *testing.T) {
	tests := []struct {
		name     string
		wantURI  string
		response string
		call     func(*Client) error
	}{
		{
			name:     "close position",
			wantURI:  "/v2/positions/BTC/USD?qty=0.125",
			response: `{}`,
			call: func(client *Client) error {
				_, err := client.ClosePosition("BTC/USD", ClosePositionRequest{
					Qty: decimal.RequireFromString("0.125"),
				})
				return err
			},
		},
		{
			name:    "remove watchlist symbol",
			wantURI: "/v2/watchlists/watchlist-id/BTC/USD",
			call: func(client *Client) error {
				return client.RemoveSymbolFromWatchlist(
					"watchlist-id",
					RemoveSymbolFromWatchlistRequest{Symbol: "BTC/USD"},
				)
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(
				writer http.ResponseWriter,
				request *http.Request,
			) {
				assert.Equal(t, test.wantURI, request.RequestURI)
				writer.Header().Set("Content-Type", "application/json")
				if test.response == "" {
					writer.WriteHeader(http.StatusNoContent)
					return
				}
				_, _ = writer.Write([]byte(test.response))
			}))
			defer server.Close()
			client := NewClient(ClientOpts{BaseURL: server.URL, RetryLimit: -1})
			require.NoError(t, test.call(client))
		})
	}
}

func TestGeneratedPositionMutationsPreserveLegacyQueries(t *testing.T) {
	tests := []struct {
		name     string
		wantURI  string
		response string
		call     func(*Client) error
	}{
		{
			name:     "close position qty and percentage",
			wantURI:  "/v2/positions/AAPL?percentage=12.3456789123456789&qty=0.123456789123456789",
			response: `{}`,
			call: func(client *Client) error {
				_, err := client.ClosePosition("AAPL", ClosePositionRequest{
					Qty:        decimal.RequireFromString("0.123456789123456789"),
					Percentage: decimal.RequireFromString("12.3456789123456789"),
				})
				return err
			},
		},
		{
			name:     "close all positions false",
			wantURI:  "/v2/positions?cancel_orders=false",
			response: `[]`,
			call: func(client *Client) error {
				orders, err := client.CloseAllPositions(
					CloseAllPositionsRequest{CancelOrders: false},
				)
				if err == nil {
					require.NotNil(t, orders)
					require.Empty(t, orders)
				}
				return err
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(
				writer http.ResponseWriter,
				request *http.Request,
			) {
				assert.Equal(t, http.MethodDelete, request.Method)
				assert.Equal(t, test.wantURI, request.RequestURI)
				writer.Header().Set("Content-Type", "application/json")
				_, _ = writer.Write([]byte(test.response))
			}))
			defer server.Close()
			client := NewClient(ClientOpts{BaseURL: server.URL, RetryLimit: -1})
			require.NoError(t, test.call(client))
		})
	}
}

func TestGeneratedOrderDeletesPreserveRoutesAndMultiStatusDrain(t *testing.T) {
	tests := []struct {
		name     string
		wantURI  string
		status   int
		response string
		call     func(*Client) error
	}{
		{
			name:    "cancel order escapes id and handles 204",
			wantURI: "/v2/orders/order%2F1",
			status:  http.StatusNoContent,
			call: func(client *Client) error {
				return client.CancelOrder("order/1")
			},
		},
		{
			name:     "cancel all orders drains 207 multi-status",
			wantURI:  "/v2/orders",
			status:   http.StatusMultiStatus,
			response: `[{"id":"ord-1","status":200},{"id":"ord-2","status":500}]`,
			call: func(client *Client) error {
				return client.CancelAllOrders()
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(
				writer http.ResponseWriter,
				request *http.Request,
			) {
				assert.Equal(t, http.MethodDelete, request.Method)
				assert.Equal(t, test.wantURI, request.RequestURI)
				if test.response != "" {
					writer.Header().Set("Content-Type", "application/json")
				}
				writer.WriteHeader(test.status)
				if test.response != "" {
					_, _ = writer.Write([]byte(test.response))
				}
			}))
			defer server.Close()

			client := NewClient(ClientOpts{BaseURL: server.URL, RetryLimit: -1})
			require.NoError(t, test.call(client))
		})
	}
}

func TestGeneratedCloseAllPositionsMultiStatusJoinsErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(
		writer http.ResponseWriter,
		request *http.Request,
	) {
		assert.Equal(t, http.MethodDelete, request.Method)
		assert.Equal(t, "/v2/positions?cancel_orders=true", request.RequestURI)
		writer.Header().Set("Content-Type", "application/json")
		writer.Header().Set("X-Request-ID", "req-multi-207")
		writer.WriteHeader(http.StatusMultiStatus)
		_, _ = writer.Write([]byte(
			`[{"symbol":"AAPL","status":200,"body":{"id":"order-1","symbol":"AAPL"}},` +
				`{"symbol":"MSFT","status":422,"body":{"code":42210000,"message":"insufficient qty"}},` +
				`{"symbol":"NVDA","status":500,"body":{"code":50010000,"message":"internal failure"}}]`,
		))
	}))
	defer server.Close()

	client := NewClient(ClientOpts{BaseURL: server.URL, RetryLimit: -1})
	orders, err := client.CloseAllPositions(CloseAllPositionsRequest{CancelOrders: true})
	require.Len(t, orders, 1)
	assert.Equal(t, "order-1", orders[0].ID)
	assert.Equal(t, "AAPL", orders[0].Symbol)

	var joined interface{ Unwrap() []error }
	require.ErrorAs(t, err, &joined)
	joinedErrs := joined.Unwrap()
	require.Len(t, joinedErrs, 2)

	var firstErr *APIError
	require.ErrorAs(t, joinedErrs[0], &firstErr)
	assert.Equal(t, http.StatusUnprocessableEntity, firstErr.StatusCode)
	assert.Equal(t, 42210000, firstErr.Code)
	assert.Equal(t, "insufficient qty", firstErr.Message)
	assert.Equal(t, "req-multi-207", firstErr.RequestID)

	var secondErr *APIError
	require.ErrorAs(t, joinedErrs[1], &secondErr)
	assert.Equal(t, http.StatusInternalServerError, secondErr.StatusCode)
	assert.Equal(t, 50010000, secondErr.Code)
	assert.Equal(t, "internal failure", secondErr.Message)
	assert.Equal(t, "req-multi-207", secondErr.RequestID)
}

func TestDeleteWatchlistIgnoresSuccessfulResponseReadError(t *testing.T) {
	tests := []struct {
		name   string
		status int
		call   func(*Client) error
	}{
		{
			name:   "delete watchlist 204",
			status: http.StatusNoContent,
			call: func(client *Client) error {
				return client.DeleteWatchlist("watchlist-id")
			},
		},
		{
			name:   "remove watchlist symbol 200",
			status: http.StatusOK,
			call: func(client *Client) error {
				return client.RemoveSymbolFromWatchlist(
					"watchlist-id",
					RemoveSymbolFromWatchlistRequest{Symbol: "AAPL"},
				)
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			body := &mutationReadErrorBody{}
			client := NewClient(ClientOpts{
				BaseURL: "http://alpaca.test",
				HTTPClient: &http.Client{Transport: alpacaRoundTripperFunc(
					func(request *http.Request) (*http.Response, error) {
						return &http.Response{
							StatusCode: test.status,
							Status:     http.StatusText(test.status),
							Header:     http.Header{},
							Body:       body,
							Request:    request,
						}, nil
					},
				)},
				RetryLimit: -1,
			})

			require.NoError(t, test.call(client))
			assert.True(t, body.closed)
			assert.Equal(t, 1, body.closeCalls)
		})
	}
}

type mutationReadErrorBody struct {
	closed     bool
	closeCalls int
}

func (*mutationReadErrorBody) Read([]byte) (int, error) {
	return 0, errors.New("terminal read failure")
}

func (body *mutationReadErrorBody) Close() error {
	body.closed = true
	body.closeCalls++
	return nil
}
