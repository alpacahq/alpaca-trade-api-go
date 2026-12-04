package alpaca

import (
	"context"
	"errors"
	"net/http"

	"github.com/mailru/easyjson"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func (c *Client) cancelOrderGenerated(id string) error {
	response, err := c.invokeGeneratedTrading(
		"deleteOrderByOrderID",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return gen.OrdersAPI.DeleteOrderByOrderID(ctx, id).Execute()
		},
	)
	if err != nil {
		return err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return nil
}

func (c *Client) cancelAllOrdersGenerated() error {
	response, err := c.invokeGeneratedTrading(
		"deleteAllOrders",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(gen.OrdersAPI.DeleteAllOrders(ctx).Execute())
		},
	)
	if err != nil {
		return err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return nil
}

func (c *Client) closePositionGenerated(
	symbol string,
	req ClosePositionRequest,
) (*Order, error) {
	response, err := c.invokeGeneratedTrading(
		"deleteOpenPosition",
		func(request *http.Request) {
			query := request.URL.Query()
			if !req.Qty.IsZero() {
				query.Set("qty", req.Qty.String())
			}
			if !req.Percentage.IsZero() {
				query.Set("percentage", req.Percentage.String())
			}
			request.URL.RawQuery = query.Encode()
			preserveLegacySymbolSlashes(request, symbol)
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(
				gen.PositionsAPI.DeleteOpenPosition(ctx, symbol).Execute(),
			)
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeOrderGeneratedResponse(response)
}

func (c *Client) closeAllPositionsGenerated(
	req CloseAllPositionsRequest,
) ([]Order, error) {
	response, err := c.invokeGeneratedTrading(
		"deleteAllOpenPositions",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(
				gen.PositionsAPI.DeleteAllOpenPositions(ctx).
					CancelOrders(req.CancelOrders).
					Execute(),
			)
		},
	)
	if err != nil {
		return nil, err
	}
	if response == nil {
		return nil, nil
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeCloseAllPositionsResponse(response)
}

func decodeCloseAllPositionsResponse(response *http.Response) ([]Order, error) {
	requestID := response.Header.Get("X-Request-ID")
	var values closeAllPositionsSlice
	if err := decodeGeneratedTradingResponse(response, &values); err != nil {
		return nil, err
	}
	orders := make([]Order, 0, len(values))
	errs := make([]error, 0, len(values))
	for _, value := range values {
		if value.Status == http.StatusOK {
			var order Order
			if err := easyjson.Unmarshal(value.Body, &order); err != nil {
				return nil, err
			}
			orders = append(orders, order)
			continue
		}
		var apiErr APIError
		if err := easyjson.Unmarshal(value.Body, &apiErr); err != nil {
			return nil, err
		}
		apiErr.StatusCode = value.Status
		apiErr.RequestID = requestID
		errs = append(errs, &apiErr)
	}
	return orders, errors.Join(errs...)
}
