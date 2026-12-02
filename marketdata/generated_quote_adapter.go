package marketdata

import (
	"context"
	"net/http"
	"strings"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/marketdata"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func omitEmptyQueryKey(empty bool, key string) func(*http.Request) {
	if !empty {
		return nil
	}
	return func(raw *http.Request) {
		query := raw.URL.Query()
		query.Del(key)
		raw.URL.RawQuery = query.Encode()
	}
}

func (c *Client) resolveStockLatestOptions(feed Feed, currency string) (Feed, string) {
	if feed == "" {
		feed = c.opts.Feed
	}
	if currency == "" {
		currency = c.opts.Currency
	}
	return feed, currency
}

func (c *Client) getLatestQuotesGenerated(
	symbols []string,
	request GetLatestQuoteRequest,
) (map[string]Quote, error) {
	feed, currency := c.resolveStockLatestOptions(request.Feed, request.Currency)
	response, err := c.invokeGeneratedMarketData(
		"StockLatestQuotes",
		omitEmptyQueryKey(len(symbols) == 0, "symbols"),
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			req := gen.StockAPI.StockLatestQuotes(ctx).Symbols(strings.Join(symbols, ","))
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
	var result latestQuotesResponse
	if err := decodeGeneratedMarketDataResponse(response, &result); err != nil {
		return nil, err
	}
	return result.Quotes, nil
}
