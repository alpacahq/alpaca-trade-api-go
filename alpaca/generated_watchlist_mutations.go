package alpaca

import (
	"context"
	"net/http"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func (c *Client) addSymbolToWatchlistGenerated(
	id string,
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
				gen.WatchlistsAPI.AddAssetToWatchlist(ctx, id).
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
	return decodeWatchlistGeneratedResponse(response)
}
