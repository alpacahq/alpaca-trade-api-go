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
	return decodeAccountConfigurationsGeneratedResponse(response)
}

func (c *Client) createWatchlistGenerated(req CreateWatchlistRequest) (*Watchlist, error) {
	before, err := marshalGeneratedBody(req)
	if err != nil {
		return nil, err
	}
	response, err := c.invokeGeneratedTrading(
		"postWatchlist",
		before,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(
				gen.WatchlistsAPI.PostWatchlist(ctx).
					CreateWatchlistRequest(generated.CreateWatchlistRequest{}).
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
	return decodeWatchlistGeneratedResponse(response)
}

func (c *Client) updateWatchlistGenerated(
	id string,
	req UpdateWatchlistRequest,
) (*Watchlist, error) {
	before, err := marshalGeneratedBody(req)
	if err != nil {
		return nil, err
	}
	response, err := c.invokeGeneratedTrading(
		"updateWatchlistById",
		before,
		func(gen *generated.APIClient, ctx context.Context) (*http.Response, error) {
			return generatedruntime.Exec(
				gen.WatchlistsAPI.UpdateWatchlistById(ctx, id).
					UpdateWatchlistRequest(generated.UpdateWatchlistRequest{}).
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
	return decodeWatchlistGeneratedResponse(response)
}
