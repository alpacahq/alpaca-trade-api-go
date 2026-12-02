package alpaca

import (
	"context"
	"net/http"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func (c *Client) getOrderGenerated(id string) (*Order, error) {
	response, err := c.invokeGeneratedTrading(
		"getOrderByOrderID",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(gen.OrdersAPI.GetOrderByOrderID(ctx, id).Execute())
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

func (c *Client) getOrderByClientIDGenerated(id string) (*Order, error) {
	response, err := c.invokeGeneratedTrading(
		"getOrderByClientOrderId",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(
				gen.OrdersAPI.GetOrderByClientOrderId(ctx).ClientOrderId(id).Execute(),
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

func (c *Client) getAnnouncementGenerated(id string) (*Announcement, error) {
	response, err := c.invokeGeneratedTrading(
		"get-v2-corporate_actions-announcements-id",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(
				gen.CorporateActionsAPI.GetV2CorporateActionsAnnouncementsId(ctx, id).Execute(),
			)
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeAnnouncementGeneratedResponse(response)
}

func decodeOrderGeneratedResponse(response *http.Response) (*Order, error) {
	if response == nil {
		return nil, nil
	}
	var result Order
	if err := decodeGeneratedTradingResponse(response, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func decodeAnnouncementGeneratedResponse(response *http.Response) (*Announcement, error) {
	if response == nil {
		return nil, nil
	}
	var announcement Announcement
	if err := decodeGeneratedTradingResponse(response, &announcement); err != nil {
		return nil, err
	}
	return &announcement, nil
}
