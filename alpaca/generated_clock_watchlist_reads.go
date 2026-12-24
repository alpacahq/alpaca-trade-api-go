package alpaca

import (
	"context"
	"net/http"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func (c *Client) getClockGenerated() (*Clock, error) {
	response, err := c.invokeGeneratedTrading(
		"LegacyClock",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(gen.ClockAPI.LegacyClock(ctx).Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeGeneratedTradingValue[Clock](response)
}

func (c *Client) getWatchlistGenerated(watchlistID string) (*Watchlist, error) {
	response, err := c.invokeGeneratedTrading(
		"getWatchlistById",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(gen.WatchlistsAPI.GetWatchlistById(ctx, watchlistID).Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeGeneratedTradingValue[Watchlist](response)
}

func (c *Client) getWatchlistsGenerated() ([]Watchlist, error) {
	response, err := c.invokeGeneratedTrading(
		"getWatchlists",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(gen.WatchlistsAPI.GetWatchlists(ctx).Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeGeneratedTradingSlice[watchlistSlice](response)
}
