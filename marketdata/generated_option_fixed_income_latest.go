package marketdata

import (
	"context"
	"net/http"
	"strings"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/marketdata"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func (c *Client) resolveOptionLatestFeed(feed OptionFeed) OptionFeed {
	if feed == "" {
		return c.opts.Feed
	}
	return feed
}

func (c *Client) prepareOptionLatestRequest(
	raw *http.Request,
	symbols []string,
	requestFeed OptionFeed,
) {
	query := raw.URL.Query()
	if len(symbols) == 0 {
		query.Del("symbols")
	}
	if requestFeed == "" && c.opts.Feed == "" {
		query.Del("feed")
	}
	if c.opts.Currency != "" {
		query.Set("currency", c.opts.Currency)
	}
	raw.URL.RawQuery = query.Encode()
}

func (c *Client) getLatestOptionQuotesGenerated(
	symbols []string,
	request GetLatestOptionQuoteRequest,
) (map[string]OptionQuote, error) {
	feed := c.resolveOptionLatestFeed(request.Feed)
	response, err := c.invokeGeneratedMarketData(
		"OptionLatestQuotes",
		func(raw *http.Request) {
			c.prepareOptionLatestRequest(raw, symbols, request.Feed)
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			req := gen.OptionAPI.OptionLatestQuotes(ctx).Symbols(strings.Join(symbols, ","))
			if feed != "" {
				req = req.Feed(generated.OptionFeed(feed))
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
	var envelope latestOptionQuotesResponse
	if err := decodeGeneratedMarketDataResponse(response, &envelope); err != nil {
		return nil, err
	}
	return envelope.Quotes, nil
}

func (c *Client) getLatestOptionTradesGenerated(
	symbols []string,
	request GetLatestOptionTradeRequest,
) (map[string]OptionTrade, error) {
	feed := c.resolveOptionLatestFeed(request.Feed)
	response, err := c.invokeGeneratedMarketData(
		"OptionLatestTrades",
		func(raw *http.Request) {
			c.prepareOptionLatestRequest(raw, symbols, request.Feed)
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			req := gen.OptionAPI.OptionLatestTrades(ctx).Symbols(strings.Join(symbols, ","))
			if feed != "" {
				req = req.Feed(generated.OptionFeed(feed))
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
	var envelope latestOptionTradesResponse
	if err := decodeGeneratedMarketDataResponse(response, &envelope); err != nil {
		return nil, err
	}
	return envelope.Trades, nil
}

func (c *Client) getFixedIncomeLatestPricesGenerated(
	isins []string,
) (map[string]FixedIncomePrice, error) {
	response, err := c.invokeGeneratedMarketData(
		"FixedIncomeLatestPrices",
		omitEmptyQueryKey(len(isins) == 0, "isins"),
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			req := gen.FixedIncomeAPI.FixedIncomeLatestPrices(ctx).Isins(strings.Join(isins, ","))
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
	var envelope latestFixedIncomePricesResponse
	if err := decodeGeneratedMarketDataResponse(response, &envelope); err != nil {
		return nil, err
	}
	return envelope.Prices, nil
}
