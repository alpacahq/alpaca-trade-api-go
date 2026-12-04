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
	return decodeClockGeneratedResponse(response)
}

func (c *Client) getWatchlistGenerated(id string) (*Watchlist, error) {
	response, err := c.invokeGeneratedTrading(
		"getWatchlistById",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(gen.WatchlistsAPI.GetWatchlistById(ctx, id).Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeWatchlistGeneratedResponse(response)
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
	return decodeWatchlistsGeneratedResponse(response)
}

func decodeClockGeneratedResponse(response *http.Response) (*Clock, error) {
	if response == nil {
		return nil, nil
	}
	var result Clock
	if err := decodeGeneratedTradingResponse(response, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func decodeWatchlistGeneratedResponse(response *http.Response) (*Watchlist, error) {
	if response == nil {
		return nil, nil
	}
	var result Watchlist
	if err := decodeGeneratedTradingResponse(response, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func decodeWatchlistsGeneratedResponse(response *http.Response) ([]Watchlist, error) {
	if response == nil {
		return nil, nil
	}
	var result watchlistSlice
	if err := decodeGeneratedTradingResponse(response, &result); err != nil {
		return nil, err
	}
	return result, nil
}
