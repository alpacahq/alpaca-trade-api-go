package alpaca

import (
	"context"
	"net/http"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func (c *Client) createWatchlistGenerated(req CreateWatchlistRequest) (*Watchlist, error) {
	before, err := marshalGeneratedBody(req)
	if err != nil {
		return nil, err
	}
	response, err := c.invokeGeneratedTrading(
		"postWatchlist",
		before,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(
				gen.WatchlistsAPI.PostWatchlist(ctx).
					CreateWatchlistRequest(generated.CreateWatchlistRequest{}).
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
	return decodeGeneratedTradingValue[Watchlist](response)
}

func (c *Client) updateWatchlistGenerated(
	watchlistID string,
	req UpdateWatchlistRequest,
) (*Watchlist, error) {
	before, err := marshalGeneratedBody(req)
	if err != nil {
		return nil, err
	}
	response, err := c.invokeGeneratedTrading(
		"updateWatchlistById",
		before,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(
				gen.WatchlistsAPI.UpdateWatchlistById(ctx, watchlistID).
					UpdateWatchlistRequest(generated.UpdateWatchlistRequest{}).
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
	return decodeGeneratedTradingValue[Watchlist](response)
}

func (c *Client) addSymbolToWatchlistGenerated(
	watchlistID string,
	req AddSymbolToWatchlistRequest,
) (*Watchlist, error) {
	if req.Symbol == "" {
		return nil, ErrSymbolMissing
	}
	before, err := marshalGeneratedBody(req)
	if err != nil {
		return nil, err
	}
	response, err := c.invokeGeneratedTrading(
		"addAssetToWatchlist",
		before,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(
				gen.WatchlistsAPI.AddAssetToWatchlist(ctx, watchlistID).
					AddAssetToWatchlistRequest(generated.AddAssetToWatchlistRequest{}).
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
	return decodeGeneratedTradingValue[Watchlist](response)
}

func (c *Client) removeSymbolFromWatchlistGenerated(
	watchlistID string,
	req RemoveSymbolFromWatchlistRequest,
) error {
	if req.Symbol == "" {
		return ErrSymbolMissing
	}
	response, err := c.invokeGeneratedTrading(
		"removeAssetFromWatchlist",
		func(request *http.Request) {
			preserveLegacySymbolSlashes(request, req.Symbol)
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(
				gen.WatchlistsAPI.RemoveAssetFromWatchlist(ctx, watchlistID, req.Symbol).Execute(),
			)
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

func (c *Client) deleteWatchlistGenerated(watchlistID string) error {
	response, err := c.invokeGeneratedTrading(
		"deleteWatchlistById",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return gen.WatchlistsAPI.DeleteWatchlistById(ctx, watchlistID).Execute()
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
