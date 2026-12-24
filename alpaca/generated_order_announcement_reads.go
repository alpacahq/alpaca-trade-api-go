package alpaca

import (
	"context"
	"net/http"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func (c *Client) getOrderGenerated(orderID string) (*Order, error) {
	response, err := c.invokeGeneratedTrading(
		"getOrderByOrderID",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(gen.OrdersAPI.GetOrderByOrderID(ctx, orderID).Execute())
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

func (c *Client) getOrderByClientIDGenerated(clientOrderID string) (*Order, error) {
	response, err := c.invokeGeneratedTrading(
		"getOrderByClientOrderId",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(
				gen.OrdersAPI.GetOrderByClientOrderId(ctx).ClientOrderId(clientOrderID).Execute(),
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

func (c *Client) getAnnouncementGenerated(announcementID string) (*Announcement, error) {
	response, err := c.invokeGeneratedTrading(
		"get-v2-corporate_actions-announcements-id",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(
				gen.CorporateActionsAPI.GetV2CorporateActionsAnnouncementsId(ctx, announcementID).Execute(),
			)
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeGeneratedTradingValue[Announcement](response)
}
