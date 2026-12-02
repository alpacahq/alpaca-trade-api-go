package alpaca

import (
	"context"
	"net/http"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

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
	return decodeAssetGeneratedResponse(response)
}

func decodeAssetGeneratedResponse(response *http.Response) (*Asset, error) {
	if response == nil {
		return nil, nil
	}
	var asset Asset
	if err := decodeGeneratedTradingResponse(response, &asset); err != nil {
		return nil, err
	}
	return &asset, nil
}
