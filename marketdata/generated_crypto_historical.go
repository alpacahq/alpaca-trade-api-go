package marketdata

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/marketdata"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func (c *Client) getCryptoMultiBarsGenerated(
	symbols []string,
	req GetCryptoBarsRequest,
) (map[string][]CryptoBar, error) {
	loc := generated.CryptoHistoricalLoc(c.cryptoFeed(req.CryptoFeed))
	joinedSymbols := strings.Join(symbols, ",")
	timeframeValue := defaultBarTimeFrame(req.TimeFrame).String()
	return paginateGeneratedMultiMap(
		generatedMapPageConfig{
			initialCapacity: len(symbols),
			totalLimit:      req.TotalLimit,
			pageLimit:       req.PageLimit,
			setQuery: func(query url.Values) {
				setQueryCryptoBarRequest(query, symbols, req)
			},
			invokePage: func(before func(*http.Request)) (*http.Response, error) {
				return c.invokeGeneratedMarketData(
					"CryptoBars",
					before,
					func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
						apiReq := gen.CryptoAPI.CryptoBars(ctx, loc).
							Symbols(joinedSymbols).
							Timeframe(timeframeValue)
						return generatedruntime.Exec(apiReq.Execute())
					},
				)
			},
		},
		func(page *cryptoMultiBarResponse) (map[string][]CryptoBar, *string) {
			return page.Bars, page.NextPageToken
		},
	)
}

func (c *Client) getCryptoMultiQuotesGenerated(
	symbols []string,
	req GetCryptoQuotesRequest,
) (map[string][]CryptoQuote, error) {
	loc := generated.CryptoHistoricalLoc(c.cryptoFeed(req.CryptoFeed))
	joinedSymbols := strings.Join(symbols, ",")
	return paginateGeneratedMultiMap(
		generatedMapPageConfig{
			initialCapacity: len(symbols),
			totalLimit:      req.TotalLimit,
			pageLimit:       req.PageLimit,
			setQuery: func(query url.Values) {
				setCryptoBaseQuery(query, cryptoBaseRequest{
					Symbols: symbols,
					Start:   req.Start,
					End:     req.End,
					Sort:    req.Sort,
				})
			},
			invokePage: func(before func(*http.Request)) (*http.Response, error) {
				return c.invokeGeneratedMarketData(
					"CryptoQuotes",
					before,
					func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
						apiReq := gen.CryptoAPI.CryptoQuotes(ctx, loc).Symbols(joinedSymbols)
						return generatedruntime.Exec(apiReq.Execute())
					},
				)
			},
		},
		func(page *cryptoMultiQuoteResponse) (map[string][]CryptoQuote, *string) {
			return page.Quotes, page.NextPageToken
		},
	)
}

func (c *Client) getCryptoMultiTradesGenerated(
	symbols []string,
	req GetCryptoTradesRequest,
) (map[string][]CryptoTrade, error) {
	loc := generated.CryptoHistoricalLoc(c.cryptoFeed(req.CryptoFeed))
	joinedSymbols := strings.Join(symbols, ",")
	return paginateGeneratedMultiMap(
		generatedMapPageConfig{
			initialCapacity: len(symbols),
			totalLimit:      req.TotalLimit,
			pageLimit:       req.PageLimit,
			setQuery: func(query url.Values) {
				setCryptoBaseQuery(query, cryptoBaseRequest{
					Symbols: symbols,
					Start:   req.Start,
					End:     req.End,
					Sort:    req.Sort,
				})
			},
			invokePage: func(before func(*http.Request)) (*http.Response, error) {
				return c.invokeGeneratedMarketData(
					"CryptoTrades",
					before,
					func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
						apiReq := gen.CryptoAPI.CryptoTrades(ctx, loc).Symbols(joinedSymbols)
						return generatedruntime.Exec(apiReq.Execute())
					},
				)
			},
		},
		func(page *cryptoMultiTradeResponse) (map[string][]CryptoTrade, *string) {
			return page.Trades, page.NextPageToken
		},
	)
}
