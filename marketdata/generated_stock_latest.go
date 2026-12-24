package marketdata

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/marketdata"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func (c *Client) latestQuery(symbols []string, feed, currency string) url.Values {
	if feed == "" {
		feed = c.opts.Feed
	}
	if currency == "" {
		currency = c.opts.Currency
	}
	query := url.Values{}
	if len(symbols) > 0 {
		query.Set("symbols", strings.Join(symbols, ","))
	}
	if feed != "" {
		query.Set("feed", feed)
	}
	if currency != "" {
		query.Set("currency", currency)
	}
	return query
}

func (c *Client) getLatestBarsGenerated(
	symbols []string,
	req GetLatestBarRequest,
) (map[string]Bar, error) {
	joinedSymbols := strings.Join(symbols, ",")
	response, err := c.invokeGeneratedMarketData(
		"StockLatestBars",
		func(raw *http.Request) {
			raw.URL.RawQuery = c.latestQuery(symbols, req.Feed, req.Currency).Encode()
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			apiReq := gen.StockAPI.StockLatestBars(ctx).Symbols(joinedSymbols)
			return generatedruntime.Exec(apiReq.Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	var envelope latestBarsResponse
	if err := decodeGeneratedMarketDataResponse(response, &envelope); err != nil {
		return nil, err
	}
	return envelope.Bars, nil
}

func (c *Client) getLatestQuotesGenerated(
	symbols []string,
	req GetLatestQuoteRequest,
) (map[string]Quote, error) {
	joinedSymbols := strings.Join(symbols, ",")
	response, err := c.invokeGeneratedMarketData(
		"StockLatestQuotes",
		func(raw *http.Request) {
			raw.URL.RawQuery = c.latestQuery(symbols, req.Feed, req.Currency).Encode()
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			apiReq := gen.StockAPI.StockLatestQuotes(ctx).Symbols(joinedSymbols)
			return generatedruntime.Exec(apiReq.Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	var envelope latestQuotesResponse
	if err := decodeGeneratedMarketDataResponse(response, &envelope); err != nil {
		return nil, err
	}
	return envelope.Quotes, nil
}

func (c *Client) getLatestTradesGenerated(
	symbols []string,
	req GetLatestTradeRequest,
) (map[string]Trade, error) {
	joinedSymbols := strings.Join(symbols, ",")
	response, err := c.invokeGeneratedMarketData(
		"StockLatestTrades",
		func(raw *http.Request) {
			raw.URL.RawQuery = c.latestQuery(symbols, req.Feed, req.Currency).Encode()
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			apiReq := gen.StockAPI.StockLatestTrades(ctx).Symbols(joinedSymbols)
			return generatedruntime.Exec(apiReq.Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	var envelope latestTradesResponse
	if err := decodeGeneratedMarketDataResponse(response, &envelope); err != nil {
		return nil, err
	}
	return envelope.Trades, nil
}

func (c *Client) getSnapshotsGenerated(
	symbols []string,
	req GetSnapshotRequest,
) (map[string]*Snapshot, error) {
	joinedSymbols := strings.Join(symbols, ",")
	response, err := c.invokeGeneratedMarketData(
		"StockSnapshots",
		func(raw *http.Request) {
			raw.URL.RawQuery = c.latestQuery(symbols, req.Feed, req.Currency).Encode()
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			apiReq := gen.StockAPI.StockSnapshots(ctx).Symbols(joinedSymbols)
			return generatedruntime.Exec(apiReq.Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	var snapshots snapshotsResponse
	if err := decodeGeneratedMarketDataResponse(response, &snapshots); err != nil {
		return nil, err
	}
	return snapshots, nil
}
