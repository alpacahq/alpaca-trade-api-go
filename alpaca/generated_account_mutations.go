package alpaca

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func marshalGeneratedBody(value any) (func(*http.Request), error) {
	body, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return preserveGeneratedBody(body), nil
}

// preserveGeneratedBody replaces the placeholder OpenAPI builder body and default Content-Type header
// with the exact json.Marshal payload and a replayable GetBody for 307/308 redirects or keep-alive replay.
func preserveGeneratedBody(body []byte) func(*http.Request) {
	return func(request *http.Request) {
		request.Header.Del("Content-Type")
		request.Body = io.NopCloser(bytes.NewReader(body))
		request.ContentLength = int64(len(body))
		request.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(body)), nil
		}
	}
}

func (c *Client) updateAccountConfigurationsGenerated(
	req UpdateAccountConfigurationsRequest,
) (*AccountConfigurations, error) {
	before, err := marshalGeneratedBody(req)
	if err != nil {
		return nil, err
	}
	response, err := c.invokeGeneratedTrading(
		"patchAccountConfig",
		before,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(
				gen.AccountConfigurationsAPI.PatchAccountConfig(ctx).
					AccountConfigurations(generated.AccountConfigurations{}).
					Execute(),
			)
		},
	)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return decodeGeneratedTradingValue[AccountConfigurations](response)
}
