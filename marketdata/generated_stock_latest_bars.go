package marketdata

import (
	"context"
	"net/http"
	"strings"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/marketdata"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func (c *Client) getLatestBarsGenerated(
	symbols []string,
	request GetLatestBarRequest,
) (map[string]Bar, error) {
	feed, currency := c.resolveStockLatestOptions(request.Feed, request.Currency)
	response, err := c.invokeGeneratedMarketData(
		"StockLatestBars",
		omitEmptyQueryKey(len(symbols) == 0, "symbols"),
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			req := gen.StockAPI.StockLatestBars(ctx).Symbols(strings.Join(symbols, ","))
			if feed != "" {
				req = req.Feed(generated.StockLatestFeed(feed))
			}
			if currency != "" {
				req = req.Currency(currency)
			}
			return generatedruntime.Exec(req.Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	if response == nil {
		return nil, nil
	}
	var envelope latestBarsResponse
	if err := decodeGeneratedMarketDataResponse(response, &envelope); err != nil {
		return nil, err
	}
	return envelope.Bars, nil
}
