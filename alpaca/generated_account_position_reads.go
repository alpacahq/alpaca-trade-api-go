package alpaca

import (
	"context"
	"net/http"
	"net/url"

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
	return decodeGeneratedTradingValue[Account](response)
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
	return decodeGeneratedTradingValue[AccountConfigurations](response)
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
	return decodeGeneratedTradingSlice[positionSlice](response)
}

func (c *Client) getPositionGenerated(symbol string) (*Position, error) {
	response, err := c.invokeGeneratedTrading(
		"getOpenPosition",
		func(request *http.Request) {
			// Preserve existing v3 wire behavior, which sends ?symbol= alongside the path segment.
			query := url.Values{}
			query.Set("symbol", symbol)
			request.URL.RawQuery = query.Encode()
			preserveLegacySymbolSlashes(request, symbol)
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(gen.PositionsAPI.GetOpenPosition(ctx, symbol).Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeGeneratedTradingValue[Position](response)
}
