package marketdata

import (
	"context"
	"errors"
	"net/http"

	"github.com/mailru/easyjson"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/marketdata"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

type generatedMarketDataCall = generatedruntime.CallFunc[*generated.APIClient]

func (c *Client) invokeGeneratedMarketData(
	operation string,
	before func(*http.Request),
	call generatedMarketDataCall,
) (*http.Response, error) {
	configuration := &generated.Configuration{
		Servers: generated.ServerConfigurations{{URL: c.opts.BaseURL}},
		HTTPClient: generatedruntime.NewDoClient(
			func(outbound generatedruntime.OutboundRequest) (*http.Response, error) {
				request := outbound.Raw
				// OpenAPI builders set Accept and User-Agent defaults; clear them so outbound
				// headers match existing v3 requests unless overridden in before/c.do.
				request.Header.Del("Accept")
				request.Header.Del("User-Agent")
				request.Header.Set("Accept-Encoding", "gzip")
				if before != nil {
					before(request)
				}
				return c.do(c, request)
			},
		),
	}
	client := generated.NewAPIClient(configuration)
	ctx := generatedruntime.WithOperation(context.Background(), "data:"+operation)
	response, err := generatedruntime.Invoke(ctx, client, call)
	if err != nil {
		return nil, marketDataGeneratedError(response, err)
	}
	return response, nil
}

func decodeGeneratedMarketDataResponse(
	response *http.Response,
	target easyjson.Unmarshaler,
) error {
	if response == nil || response.Body == nil {
		return errors.New("generated marketdata response body is nil")
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return unmarshal(response, target)
}
