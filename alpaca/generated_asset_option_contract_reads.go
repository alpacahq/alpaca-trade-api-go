package alpaca

import (
	"context"
	"net/http"
	"net/url"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func assetsQuery(req GetAssetsRequest) url.Values {
	query := url.Values{}
	if req.Status != "" {
		query.Set("status", req.Status)
	}
	if req.AssetClass != "" {
		query.Set("asset_class", req.AssetClass)
	}
	if req.Exchange != "" {
		query.Set("exchange", req.Exchange)
	}
	return query
}

func (c *Client) getAssetsGenerated(req GetAssetsRequest) ([]Asset, error) {
	response, err := c.invokeGeneratedTrading(
		"get-v2-assets",
		func(request *http.Request) {
			request.URL.RawQuery = assetsQuery(req).Encode()
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(gen.AssetsAPI.GetV2Assets(ctx).Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeGeneratedTradingSlice[assetSlice](response)
}

func (c *Client) getAssetGenerated(symbol string) (*Asset, error) {
	response, err := c.invokeGeneratedTrading(
		"get-v2-assets-symbol_or_asset_id",
		func(request *http.Request) {
			preserveLegacySymbolSlashes(request, symbol)
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(gen.AssetsAPI.GetV2AssetsSymbolOrAssetId(ctx, symbol).Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeGeneratedTradingValue[Asset](response)
}

func (c *Client) getOptionContractGenerated(symbolOrID string) (*OptionContract, error) {
	response, err := c.invokeGeneratedTrading(
		"get-option-contract-symbol_or_id",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(gen.AssetsAPI.GetOptionContractSymbolOrId(ctx, symbolOrID).Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeGeneratedTradingValue[OptionContract](response)
}
