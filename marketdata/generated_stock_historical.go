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
	req GetBarsRequest,
) (map[string][]Bar, error) {
	joinedSymbols := strings.Join(symbols, ",")
	timeframeValue := defaultBarTimeFrame(req.TimeFrame).String()
	return paginateGeneratedMultiMap(
		generatedMapPageConfig{
			initialCapacity: len(symbols),
			totalLimit:      req.TotalLimit,
			pageLimit:       req.PageLimit,
			setQuery: func(query url.Values) {
				c.setQueryBarRequest(query, symbols, req)
			},
			invokePage: func(before func(*http.Request)) (*http.Response, error) {
				return c.invokeGeneratedMarketData(
					"StockBars",
					before,
					func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
						apiReq := gen.StockAPI.StockBars(ctx).
							Symbols(joinedSymbols).
							Timeframe(timeframeValue)
						return generatedruntime.Exec(apiReq.Execute())
					},
				)
			},
		},
		func(page *multiBarResponse) (map[string][]Bar, *string) {
			return page.Bars, page.NextPageToken
		},
	)
}

func (c *Client) getMultiQuotesGenerated(
	symbols []string,
	req GetQuotesRequest,
) (map[string][]Quote, error) {
	joinedSymbols := strings.Join(symbols, ",")
	return paginateGeneratedMultiMap(
		generatedMapPageConfig{
			initialCapacity: len(symbols),
			totalLimit:      req.TotalLimit,
			pageLimit:       req.PageLimit,
			setQuery: func(query url.Values) {
				c.setBaseQuery(query, baseRequest{
					Symbols:  symbols,
					Start:    req.Start,
					End:      req.End,
					Feed:     req.Feed,
					AsOf:     req.AsOf,
					Currency: req.Currency,
					Sort:     req.Sort,
				})
			},
			invokePage: func(before func(*http.Request)) (*http.Response, error) {
				return c.invokeGeneratedMarketData(
					"StockQuotes",
					before,
					func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
						apiReq := gen.StockAPI.StockQuotes(ctx).Symbols(joinedSymbols)
						return generatedruntime.Exec(apiReq.Execute())
					},
				)
			},
		},
		func(page *multiQuoteResponse) (map[string][]Quote, *string) {
			return page.Quotes, page.NextPageToken
		},
	)
}

func (c *Client) getMultiTradesGenerated(
	symbols []string,
	req GetTradesRequest,
) (map[string][]Trade, error) {
	joinedSymbols := strings.Join(symbols, ",")
	return paginateGeneratedMultiMap(
		generatedMapPageConfig{
			initialCapacity: len(symbols),
			totalLimit:      req.TotalLimit,
			pageLimit:       req.PageLimit,
			setQuery: func(query url.Values) {
				c.setBaseQuery(query, baseRequest{
					Symbols:  symbols,
					Start:    req.Start,
					End:      req.End,
					Feed:     req.Feed,
					AsOf:     req.AsOf,
					Currency: req.Currency,
					Sort:     req.Sort,
				})
			},
			invokePage: func(before func(*http.Request)) (*http.Response, error) {
				return c.invokeGeneratedMarketData(
					"StockTrades",
					before,
					func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
						apiReq := gen.StockAPI.StockTrades(ctx).Symbols(joinedSymbols)
						return generatedruntime.Exec(apiReq.Execute())
					},
				)
			},
		},
		func(page *multiTradeResponse) (map[string][]Trade, *string) {
			return page.Trades, page.NextPageToken
		},
	)
}

func (c *Client) getMultiAuctionsGenerated(
	symbols []string,
	req GetAuctionsRequest,
) (map[string][]DailyAuctions, error) {
	joinedSymbols := strings.Join(symbols, ",")
	return paginateGeneratedMultiMap(
		generatedMapPageConfig{
			initialCapacity: len(symbols),
			totalLimit:      req.TotalLimit,
			pageLimit:       req.PageLimit,
			setQuery: func(query url.Values) {
				c.setBaseQuery(query, baseRequest{
					Symbols:  symbols,
					Start:    req.Start,
					End:      req.End,
					Feed:     SIP,
					AsOf:     req.AsOf,
					Currency: req.Currency,
					Sort:     req.Sort,
				})
			},
			invokePage: func(before func(*http.Request)) (*http.Response, error) {
				return c.invokeGeneratedMarketData(
					"StockAuctions",
					before,
					func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
						apiReq := gen.StockAPI.StockAuctions(ctx).Symbols(joinedSymbols)
						return generatedruntime.Exec(apiReq.Execute())
					},
				)
			},
		},
		func(page *multiAuctionsResponse) (map[string][]DailyAuctions, *string) {
			return page.Auctions, page.NextPageToken
		},
	)
}
