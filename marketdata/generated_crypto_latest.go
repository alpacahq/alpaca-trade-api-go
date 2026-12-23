package marketdata

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/marketdata"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func cryptoLatestQuery(joinedSymbols string) url.Values {
	return url.Values{"symbols": {joinedSymbols}}
}

func (c *Client) getLatestCryptoBarsGenerated(
	symbols []string,
	req GetLatestCryptoBarRequest,
) (map[string]CryptoBar, error) {
	loc := generated.CryptoLatestLoc(c.cryptoFeed(req.CryptoFeed))
	joinedSymbols := strings.Join(symbols, ",")
	response, err := c.invokeGeneratedMarketData(
		"CryptoLatestBars",
		func(raw *http.Request) {
			raw.URL.RawQuery = cryptoLatestQuery(joinedSymbols).Encode()
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			apiReq := gen.CryptoAPI.CryptoLatestBars(ctx, loc).Symbols(joinedSymbols)
			return generatedruntime.Exec(apiReq.Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	var envelope latestCryptoBarsResponse
	if err := decodeGeneratedMarketDataResponse(response, &envelope); err != nil {
		return nil, err
	}
	return envelope.Bars, nil
}

func (c *Client) getLatestCryptoTradesGenerated(
	symbols []string,
	req GetLatestCryptoTradeRequest,
) (map[string]CryptoTrade, error) {
	loc := generated.CryptoLatestLoc(c.cryptoFeed(req.CryptoFeed))
	joinedSymbols := strings.Join(symbols, ",")
	response, err := c.invokeGeneratedMarketData(
		"CryptoLatestTrades",
		func(raw *http.Request) {
			raw.URL.RawQuery = cryptoLatestQuery(joinedSymbols).Encode()
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			apiReq := gen.CryptoAPI.CryptoLatestTrades(ctx, loc).Symbols(joinedSymbols)
			return generatedruntime.Exec(apiReq.Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	var envelope latestCryptoTradesResponse
	if err := decodeGeneratedMarketDataResponse(response, &envelope); err != nil {
		return nil, err
	}
	return envelope.Trades, nil
}

func (c *Client) getLatestCryptoQuotesGenerated(
	symbols []string,
	req GetLatestCryptoQuoteRequest,
) (map[string]CryptoQuote, error) {
	loc := generated.CryptoLatestLoc(c.cryptoFeed(req.CryptoFeed))
	joinedSymbols := strings.Join(symbols, ",")
	response, err := c.invokeGeneratedMarketData(
		"CryptoLatestQuotes",
		func(raw *http.Request) {
			raw.URL.RawQuery = cryptoLatestQuery(joinedSymbols).Encode()
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			apiReq := gen.CryptoAPI.CryptoLatestQuotes(ctx, loc).Symbols(joinedSymbols)
			return generatedruntime.Exec(apiReq.Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	var envelope latestCryptoQuotesResponse
	if err := decodeGeneratedMarketDataResponse(response, &envelope); err != nil {
		return nil, err
	}
	return envelope.Quotes, nil
}

func (c *Client) getCryptoSnapshotsGenerated(
	symbols []string,
	req GetCryptoSnapshotRequest,
) (map[string]CryptoSnapshot, error) {
	loc := generated.CryptoLatestLoc(c.cryptoFeed(req.CryptoFeed))
	joinedSymbols := strings.Join(symbols, ",")
	response, err := c.invokeGeneratedMarketData(
		"CryptoSnapshots",
		func(raw *http.Request) {
			raw.URL.RawQuery = cryptoLatestQuery(joinedSymbols).Encode()
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			apiReq := gen.CryptoAPI.CryptoSnapshots(ctx, loc).Symbols(joinedSymbols)
			return generatedruntime.Exec(apiReq.Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	var envelope CryptoSnapshots
	if err := decodeGeneratedMarketDataResponse(response, &envelope); err != nil {
		return nil, err
	}
	return envelope.Snapshots, nil
}
