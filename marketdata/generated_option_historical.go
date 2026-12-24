package marketdata

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/marketdata"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func (c *Client) getOptionMultiTradesGenerated(
	symbols []string,
	req GetOptionTradesRequest,
) (map[string][]OptionTrade, error) {
	joinedSymbols := strings.Join(symbols, ",")
	return paginateGeneratedMultiMap(
		generatedMapPageConfig{
			initialCapacity: len(symbols),
			totalLimit:      req.TotalLimit,
			pageLimit:       req.PageLimit,
			setQuery: func(query url.Values) {
				c.setBaseQuery(query, baseRequest{
					Symbols: symbols,
					Start:   req.Start,
					End:     req.End,
					Sort:    req.Sort,
				})
			},
			invokePage: func(before func(*http.Request)) (*http.Response, error) {
				return c.invokeGeneratedMarketData(
					"OptionTrades",
					before,
					func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
						apiReq := gen.OptionAPI.OptionTrades(ctx).Symbols(joinedSymbols)
						return generatedruntime.Exec(apiReq.Execute())
					},
				)
			},
		},
		func(page *multiOptionTradeResponse) (map[string][]OptionTrade, *string) {
			return page.Trades, page.NextPageToken
		},
	)
}

func (c *Client) getMultiOptionBarsGenerated(
	symbols []string,
	req GetOptionBarsRequest,
) (map[string][]OptionBar, error) {
	joinedSymbols := strings.Join(symbols, ",")
	timeframeValue := defaultBarTimeFrame(req.TimeFrame).String()
	return paginateGeneratedMultiMap(
		generatedMapPageConfig{
			initialCapacity: len(symbols),
			totalLimit:      req.TotalLimit,
			pageLimit:       req.PageLimit,
			setQuery: func(query url.Values) {
				c.setBaseQuery(query, baseRequest{
					Symbols: symbols,
					Start:   req.Start,
					End:     req.End,
					Sort:    req.Sort,
				})
				query.Set("timeframe", timeframeValue)
			},
			invokePage: func(before func(*http.Request)) (*http.Response, error) {
				return c.invokeGeneratedMarketData(
					"optionBars",
					before,
					func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
						apiReq := gen.OptionAPI.OptionBars(ctx).
							Symbols(joinedSymbols).
							Timeframe(timeframeValue)
						return generatedruntime.Exec(apiReq.Execute())
					},
				)
			},
		},
		func(page *multiOptionBarResponse) (map[string][]OptionBar, *string) {
			return page.Bars, page.NextPageToken
		},
	)
}

func (c *Client) getOptionSnapshotsGenerated(
	symbols []string,
	req GetOptionSnapshotRequest,
) (map[string]OptionSnapshot, error) {
	joinedSymbols := strings.Join(symbols, ",")
	return paginateGeneratedSnapshotMap(
		generatedMapPageConfig{
			initialCapacity: len(symbols),
			totalLimit:      req.TotalLimit,
			pageLimit:       req.PageLimit,
			setQuery: func(query url.Values) {
				c.setBaseQuery(query, baseRequest{
					Symbols: symbols,
					Feed:    req.Feed,
				})
			},
			invokePage: func(before func(*http.Request)) (*http.Response, error) {
				return c.invokeGeneratedMarketData(
					"OptionSnapshots",
					before,
					func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
						apiReq := gen.OptionAPI.OptionSnapshots(ctx).Symbols(joinedSymbols)
						return generatedruntime.Exec(apiReq.Execute())
					},
				)
			},
		},
		func(page *optionSnapshotsResponse) (map[string]OptionSnapshot, *string) {
			return page.Snapshots, page.NextPageToken
		},
	)
}

func (c *Client) getOptionChainGenerated(
	underlyingSymbol string,
	req GetOptionChainRequest,
) (map[string]OptionSnapshot, error) {
	return paginateGeneratedSnapshotMap(
		generatedMapPageConfig{
			totalLimit: req.TotalLimit,
			pageLimit:  req.PageLimit,
			setQuery: func(query url.Values) {
				c.setOptionChainQuery(query, req)
			},
			invokePage: func(before func(*http.Request)) (*http.Response, error) {
				return c.invokeGeneratedMarketData(
					"OptionChain",
					before,
					func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
						apiReq := gen.OptionAPI.OptionChain(ctx, underlyingSymbol)
						return generatedruntime.Exec(apiReq.Execute())
					},
				)
			},
		},
		func(page *optionSnapshotsResponse) (map[string]OptionSnapshot, *string) {
			return page.Snapshots, page.NextPageToken
		},
	)
}

func (c *Client) setOptionChainQuery(query url.Values, req GetOptionChainRequest) {
	c.setBaseQuery(query, baseRequest{
		Feed: req.Feed,
	})
	if req.Type != "" {
		query.Set("type", req.Type)
	}
	if req.StrikePriceGte != 0 {
		query.Set("strike_price_gte", strconv.FormatFloat(req.StrikePriceGte, 'f', -1, 64))
	}
	if req.StrikePriceLte != 0 {
		query.Set("strike_price_lte", strconv.FormatFloat(req.StrikePriceLte, 'f', -1, 64))
	}
	if !req.ExpirationDate.IsZero() {
		query.Set("expiration_date", req.ExpirationDate.String())
	}
	if !req.ExpirationDateLte.IsZero() {
		query.Set("expiration_date_lte", req.ExpirationDateLte.String())
	}
	if !req.ExpirationDateGte.IsZero() {
		query.Set("expiration_date_gte", req.ExpirationDateGte.String())
	}
	if req.RootSymbol != "" {
		query.Set("root_symbol", req.RootSymbol)
	}
}
