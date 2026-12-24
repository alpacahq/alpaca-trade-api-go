package alpaca

import (
	"context"
	"net/http"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func (c *Client) placeOrderGenerated(req PlaceOrderRequest) (*Order, error) {
	before, err := marshalGeneratedBody(req)
	if err != nil {
		return nil, err
	}
	response, err := c.invokeGeneratedTrading(
		"postOrder",
		before,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(
				gen.OrdersAPI.PostOrder(ctx).
					CreateOrderRequest(generated.CreateOrderRequest{}).
					Execute(),
			)
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeGeneratedTradingValue[Order](response)
}

func (c *Client) replaceOrderGenerated(orderID string, req ReplaceOrderRequest) (*Order, error) {
	before, err := marshalGeneratedBody(req)
	if err != nil {
		return nil, err
	}
	response, err := c.invokeGeneratedTrading(
		"patchOrderByOrderId",
		before,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(
				gen.OrdersAPI.PatchOrderByOrderId(ctx, orderID).
					PatchOrderRequest(generated.PatchOrderRequest{}).
					Execute(),
			)
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeGeneratedTradingValue[Order](response)
}
