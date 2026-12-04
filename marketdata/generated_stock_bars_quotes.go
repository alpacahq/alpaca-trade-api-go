package marketdata

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/marketdata"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func (c *Client) getMultiBarsGenerated(
	symbols []string,
	request GetBarsRequest,
) (map[string][]Bar, error) {
	timeframe := OneDay
	if request.TimeFrame.N != 0 {
		timeframe = request.TimeFrame
	}
	joinedSymbols := strings.Join(symbols, ",")
	timeframeValue := timeframe.String()
	return paginateGeneratedMultiMap(
		len(symbols),
		request.TotalLimit,
		request.PageLimit,
		func(query url.Values) {
			c.setQueryBarRequest(query, symbols, request)
		},
		func(before func(*http.Request)) (*http.Response, error) {
			return c.invokeGeneratedMarketData(
				"StockBars",
				before,
				func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
					req := gen.StockAPI.StockBars(ctx).
						Symbols(joinedSymbols).
						Timeframe(timeframeValue)
					return generatedruntime.Exec(req.Execute())
				},
			)
		},
		func(page *multiBarResponse) (map[string][]Bar, *string) {
			return page.Bars, page.NextPageToken
		},
	)
}

func (c *Client) getMultiQuotesGenerated(
	symbols []string,
	request GetQuotesRequest,
) (map[string][]Quote, error) {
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
				"StockQuotes",
				before,
				func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
					req := gen.StockAPI.StockQuotes(ctx).Symbols(joinedSymbols)
					return generatedruntime.Exec(req.Execute())
				},
			)
		},
		func(page *multiQuoteResponse) (map[string][]Quote, *string) {
			return page.Quotes, page.NextPageToken
		},
	)
}
