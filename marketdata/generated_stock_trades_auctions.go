package marketdata

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/marketdata"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func (c *Client) getMultiTradesGenerated(
	symbols []string,
	request GetTradesRequest,
) (map[string][]Trade, error) {
	joinedSymbols := strings.Join(symbols, ",")
	return paginateGeneratedMultiMap(
		len(symbols),
		request.TotalLimit,
		request.PageLimit,
		func(query url.Values) {
			c.setBaseQuery(query, baseRequest{
				Symbols:  symbols,
				Start:    request.Start,
				End:      request.End,
				Feed:     request.Feed,
				AsOf:     request.AsOf,
				Currency: request.Currency,
				Sort:     request.Sort,
			})
		},
		func(before func(*http.Request)) (*http.Response, error) {
			return c.invokeGeneratedMarketData(
				"StockTrades",
				before,
				func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
					req := gen.StockAPI.StockTrades(ctx).Symbols(joinedSymbols)
					return generatedruntime.Exec(req.Execute())
				},
			)
		},
		func(page *multiTradeResponse) (map[string][]Trade, *string) {
			return page.Trades, page.NextPageToken
		},
	)
}

func (c *Client) getMultiAuctionsGenerated(
	symbols []string,
	request GetAuctionsRequest,
) (map[string][]DailyAuctions, error) {
	joinedSymbols := strings.Join(symbols, ",")
	return paginateGeneratedMultiMap(
		len(symbols),
		request.TotalLimit,
		request.PageLimit,
		func(query url.Values) {
			c.setBaseQuery(query, baseRequest{
				Symbols:  symbols,
				Start:    request.Start,
				End:      request.End,
				Feed:     SIP,
				AsOf:     request.AsOf,
				Currency: request.Currency,
				Sort:     request.Sort,
			})
		},
		func(before func(*http.Request)) (*http.Response, error) {
			return c.invokeGeneratedMarketData(
				"StockAuctions",
				before,
				func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
					req := gen.StockAPI.StockAuctions(ctx).Symbols(joinedSymbols)
					return generatedruntime.Exec(req.Execute())
				},
			)
		},
		func(page *multiAuctionsResponse) (map[string][]DailyAuctions, *string) {
			return page.Auctions, page.NextPageToken
		},
	)
}
