package marketdata

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/marketdata"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func fixedIncomeLatestQuery(isins []string) url.Values {
	query := url.Values{}
	if len(isins) > 0 {
		query.Set("isins", strings.Join(isins, ","))
	}
	return query
}

func (c *Client) getLatestOptionQuotesGenerated(
	symbols []string,
	req GetLatestOptionQuoteRequest,
) (map[string]OptionQuote, error) {
	joinedSymbols := strings.Join(symbols, ",")
	response, err := c.invokeGeneratedMarketData(
		"OptionLatestQuotes",
		func(raw *http.Request) {
			raw.URL.RawQuery = c.latestQuery(symbols, req.Feed, c.opts.Currency).Encode()
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			apiReq := gen.OptionAPI.OptionLatestQuotes(ctx).Symbols(joinedSymbols)
			return generatedruntime.Exec(apiReq.Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	var envelope latestOptionQuotesResponse
	if err := decodeGeneratedMarketDataResponse(response, &envelope); err != nil {
		return nil, err
	}
	return envelope.Quotes, nil
}

func (c *Client) getLatestOptionTradesGenerated(
	symbols []string,
	req GetLatestOptionTradeRequest,
) (map[string]OptionTrade, error) {
	joinedSymbols := strings.Join(symbols, ",")
	response, err := c.invokeGeneratedMarketData(
		"OptionLatestTrades",
		func(raw *http.Request) {
			raw.URL.RawQuery = c.latestQuery(symbols, req.Feed, c.opts.Currency).Encode()
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			apiReq := gen.OptionAPI.OptionLatestTrades(ctx).Symbols(joinedSymbols)
			return generatedruntime.Exec(apiReq.Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	var envelope latestOptionTradesResponse
	if err := decodeGeneratedMarketDataResponse(response, &envelope); err != nil {
		return nil, err
	}
	return envelope.Trades, nil
}

func (c *Client) getFixedIncomeLatestPricesGenerated(
	isins []string,
) (map[string]FixedIncomePrice, error) {
	joinedIsins := strings.Join(isins, ",")
	response, err := c.invokeGeneratedMarketData(
		"FixedIncomeLatestPrices",
		func(raw *http.Request) {
			raw.URL.RawQuery = fixedIncomeLatestQuery(isins).Encode()
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			apiReq := gen.FixedIncomeAPI.FixedIncomeLatestPrices(ctx).Isins(joinedIsins)
			return generatedruntime.Exec(apiReq.Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	var envelope latestFixedIncomePricesResponse
	if err := decodeGeneratedMarketDataResponse(response, &envelope); err != nil {
		return nil, err
	}
	return envelope.Prices, nil
}
