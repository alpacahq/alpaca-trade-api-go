package alpaca

import (
	"context"
	"net/http"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func (c *Client) getAssetsGenerated(request GetAssetsRequest) ([]Asset, error) {
	response, err := c.invokeGeneratedTrading(
		"get-v2-assets",
		nil,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			req := gen.AssetsAPI.GetV2Assets(ctx)
			if request.Status != "" {
				req = req.Status(request.Status)
			}
			if request.AssetClass != "" {
				req = req.AssetClass(request.AssetClass)
			}
			if request.Exchange != "" {
				req = req.Exchange(request.Exchange)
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
	return decodeAssetsGeneratedResponse(response)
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
	return decodeOptionContractGeneratedResponse(response)
}

func decodeAssetsGeneratedResponse(response *http.Response) ([]Asset, error) {
	if response == nil {
		return nil, nil
	}
	var assets assetSlice
	if err := decodeGeneratedTradingResponse(response, &assets); err != nil {
		return nil, err
	}
	return assets, nil
}

func decodeOptionContractGeneratedResponse(response *http.Response) (*OptionContract, error) {
	if response == nil {
		return nil, nil
	}
	var contract OptionContract
	if err := decodeGeneratedTradingResponse(response, &contract); err != nil {
		return nil, err
	}
	return &contract, nil
}
