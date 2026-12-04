package marketdata

import (
	"context"
	"net/http"
	"strings"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/marketdata"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func (c *Client) getLatestTradesGenerated(
	symbols []string,
	request GetLatestTradeRequest,
) (map[string]Trade, error) {
	feed, currency := c.resolveStockLatestOptions(request.Feed, request.Currency)
	response, err := c.invokeGeneratedMarketData(
		"StockLatestTrades",
		omitEmptyQueryKey(len(symbols) == 0, "symbols"),
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			req := gen.StockAPI.StockLatestTrades(ctx).Symbols(strings.Join(symbols, ","))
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
	var result latestTradesResponse
	if err := decodeGeneratedMarketDataResponse(response, &result); err != nil {
		return nil, err
	}
	return result.Trades, nil
}

func (c *Client) getSnapshotsGenerated(
	symbols []string,
	request GetSnapshotRequest,
) (map[string]*Snapshot, error) {
	feed, currency := c.resolveStockLatestOptions(request.Feed, request.Currency)
	response, err := c.invokeGeneratedMarketData(
		"StockSnapshots",
		omitEmptyQueryKey(len(symbols) == 0, "symbols"),
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			req := gen.StockAPI.StockSnapshots(ctx).Symbols(strings.Join(symbols, ","))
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
	var result snapshotsResponse
	if err := decodeGeneratedMarketDataResponse(response, &result); err != nil {
		return nil, err
	}
	return result, nil
}
