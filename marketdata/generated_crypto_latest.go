package marketdata

import (
	"context"
	"net/http"
	"strings"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/marketdata"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func (c *Client) getLatestCryptoBarsGenerated(
	symbols []string,
	request GetLatestCryptoBarRequest,
) (map[string]CryptoBar, error) {
	loc := generated.CryptoLatestLoc(c.cryptoFeed(request.CryptoFeed))
	joinedSymbols := strings.Join(symbols, ",")
	response, err := c.invokeGeneratedMarketData(
		"CryptoLatestBars",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			req := gen.CryptoAPI.CryptoLatestBars(ctx, loc).Symbols(joinedSymbols)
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
	var envelope latestCryptoBarsResponse
	if err := decodeGeneratedMarketDataResponse(response, &envelope); err != nil {
		return nil, err
	}
	return envelope.Bars, nil
}

func (c *Client) getLatestCryptoTradesGenerated(
	symbols []string,
	request GetLatestCryptoTradeRequest,
) (map[string]CryptoTrade, error) {
	loc := generated.CryptoLatestLoc(c.cryptoFeed(request.CryptoFeed))
	joinedSymbols := strings.Join(symbols, ",")
	response, err := c.invokeGeneratedMarketData(
		"CryptoLatestTrades",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			req := gen.CryptoAPI.CryptoLatestTrades(ctx, loc).Symbols(joinedSymbols)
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
	var envelope latestCryptoTradesResponse
	if err := decodeGeneratedMarketDataResponse(response, &envelope); err != nil {
		return nil, err
	}
	return envelope.Trades, nil
}

func (c *Client) getLatestCryptoQuotesGenerated(
	symbols []string,
	request GetLatestCryptoQuoteRequest,
) (map[string]CryptoQuote, error) {
	loc := generated.CryptoLatestLoc(c.cryptoFeed(request.CryptoFeed))
	joinedSymbols := strings.Join(symbols, ",")
	response, err := c.invokeGeneratedMarketData(
		"CryptoLatestQuotes",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			req := gen.CryptoAPI.CryptoLatestQuotes(ctx, loc).Symbols(joinedSymbols)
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
	var envelope latestCryptoQuotesResponse
	if err := decodeGeneratedMarketDataResponse(response, &envelope); err != nil {
		return nil, err
	}
	return envelope.Quotes, nil
}

func (c *Client) getCryptoSnapshotsGenerated(
	symbols []string,
	request GetCryptoSnapshotRequest,
) (map[string]CryptoSnapshot, error) {
	loc := generated.CryptoLatestLoc(c.cryptoFeed(request.CryptoFeed))
	joinedSymbols := strings.Join(symbols, ",")
	response, err := c.invokeGeneratedMarketData(
		"CryptoSnapshots",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			req := gen.CryptoAPI.CryptoSnapshots(ctx, loc).Symbols(joinedSymbols)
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
	var envelope CryptoSnapshots
	if err := decodeGeneratedMarketDataResponse(response, &envelope); err != nil {
		return nil, err
	}
	return envelope.Snapshots, nil
}
