package alpaca

import (
	"context"
	"net/http"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func (c *Client) getPositionGenerated(symbol string) (*Position, error) {
	response, err := c.invokeGeneratedTrading(
		"getOpenPosition",
		func(request *http.Request) {
			query := request.URL.Query()
			query.Set("symbol", symbol)
			request.URL.RawQuery = query.Encode()
			preserveLegacySymbolSlashes(request, symbol)
		},
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(gen.PositionsAPI.GetOpenPosition(ctx, symbol).Execute())
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodePositionGeneratedResponse(response)
}

func decodePositionGeneratedResponse(response *http.Response) (*Position, error) {
	if response == nil {
		return nil, nil
	}
	var position Position
	if err := decodeGeneratedTradingResponse(response, &position); err != nil {
		return nil, err
	}
	return &position, nil
}
