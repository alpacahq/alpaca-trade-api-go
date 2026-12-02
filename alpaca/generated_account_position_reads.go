package alpaca

import (
	"context"
	"net/http"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func (c *Client) getAccountGenerated() (*Account, error) {
	response, err := c.invokeGeneratedTrading(
		"getAccount",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(gen.AccountsAPI.GetAccount(ctx).Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeAccountGeneratedResponse(response)
}

func (c *Client) getAccountConfigurationsGenerated() (*AccountConfigurations, error) {
	response, err := c.invokeGeneratedTrading(
		"getAccountConfig",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(gen.AccountConfigurationsAPI.GetAccountConfig(ctx).Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeAccountConfigurationsGeneratedResponse(response)
}

func (c *Client) getPositionsGenerated() ([]Position, error) {
	response, err := c.invokeGeneratedTrading(
		"getAllOpenPositions",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(gen.PositionsAPI.GetAllOpenPositions(ctx).Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodePositionsGeneratedResponse(response)
}

func decodeAccountGeneratedResponse(response *http.Response) (*Account, error) {
	if response == nil {
		return nil, nil
	}
	var account Account
	if err := decodeGeneratedTradingResponse(response, &account); err != nil {
		return nil, err
	}
	return &account, nil
}

func decodeAccountConfigurationsGeneratedResponse(
	response *http.Response,
) (*AccountConfigurations, error) {
	if response == nil {
		return nil, nil
	}
	var configurations AccountConfigurations
	if err := decodeGeneratedTradingResponse(response, &configurations); err != nil {
		return nil, err
	}
	return &configurations, nil
}

func decodePositionsGeneratedResponse(response *http.Response) ([]Position, error) {
	if response == nil {
		return nil, nil
	}
	var positions positionSlice
	if err := decodeGeneratedTradingResponse(response, &positions); err != nil {
		return nil, err
	}
	return positions, nil
}
