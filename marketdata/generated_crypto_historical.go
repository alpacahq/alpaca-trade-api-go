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
	request GetCryptoBarsRequest,
) (map[string][]CryptoBar, error) {
	loc := generated.CryptoHistoricalLoc(c.cryptoFeed(request.CryptoFeed))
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
			setQueryCryptoBarRequest(query, symbols, request)
		},
		func(before func(*http.Request)) (*http.Response, error) {
			return c.invokeGeneratedMarketData(
				"CryptoBars",
				before,
				func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
					req := gen.CryptoAPI.CryptoBars(ctx, loc).
						Symbols(joinedSymbols).
						Timeframe(timeframeValue)
					return generatedruntime.Exec(req.Execute())
				},
			)
		},
		func(page *cryptoMultiBarResponse) (map[string][]CryptoBar, *string) {
			return page.Bars, page.NextPageToken
		},
	)
}

func (c *Client) getCryptoMultiQuotesGenerated(
	symbols []string,
	request GetCryptoQuotesRequest,
) (map[string][]CryptoQuote, error) {
	loc := generated.CryptoHistoricalLoc(c.cryptoFeed(request.CryptoFeed))
	joinedSymbols := strings.Join(symbols, ",")
	return paginateGeneratedMultiMap(
		len(symbols),
		request.TotalLimit,
		request.PageLimit,
		func(query url.Values) {
			setCryptoBaseQuery(query, cryptoBaseRequest{
				Symbols: symbols,
				Start:   request.Start,
				End:     request.End,
				Sort:    request.Sort,
			})
		},
		func(before func(*http.Request)) (*http.Response, error) {
			return c.invokeGeneratedMarketData(
				"CryptoQuotes",
				before,
				func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
					req := gen.CryptoAPI.CryptoQuotes(ctx, loc).Symbols(joinedSymbols)
					return generatedruntime.Exec(req.Execute())
				},
			)
		},
		func(page *cryptoMultiQuoteResponse) (map[string][]CryptoQuote, *string) {
			return page.Quotes, page.NextPageToken
		},
	)
}

func (c *Client) getCryptoMultiTradesGenerated(
	symbols []string,
	request GetCryptoTradesRequest,
) (map[string][]CryptoTrade, error) {
	loc := generated.CryptoHistoricalLoc(c.cryptoFeed(request.CryptoFeed))
	joinedSymbols := strings.Join(symbols, ",")
	return paginateGeneratedMultiMap(
		len(symbols),
		request.TotalLimit,
		request.PageLimit,
		func(query url.Values) {
			setCryptoBaseQuery(query, cryptoBaseRequest{
				Symbols: symbols,
				Start:   request.Start,
				End:     request.End,
				Sort:    request.Sort,
			})
		},
		func(before func(*http.Request)) (*http.Response, error) {
			return c.invokeGeneratedMarketData(
				"CryptoTrades",
				before,
				func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
					req := gen.CryptoAPI.CryptoTrades(ctx, loc).Symbols(joinedSymbols)
					return generatedruntime.Exec(req.Execute())
				},
			)
		},
		func(page *cryptoMultiTradeResponse) (map[string][]CryptoTrade, *string) {
			return page.Trades, page.NextPageToken
		},
	)
}
