package alpaca

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/mailru/easyjson"

	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/trading"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

type generatedTradingCall = generatedruntime.CallFunc[*generated.APIClient]

func (c *Client) invokeGeneratedTrading(
	operation string,
	before func(*http.Request),
	call generatedTradingCall,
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
				if before != nil {
					before(request)
				}
				return c.do(c, request)
			},
		),
	}
	client := generated.NewAPIClient(configuration)
	ctx := generatedruntime.WithOperation(context.Background(), "trading:"+operation)
	response, err := generatedruntime.Invoke(ctx, client, call)
	if err != nil {
		return nil, tradingGeneratedError(response, err)
	}
	return response, nil
}

func decodeGeneratedTradingResponse(
	response *http.Response,
	target easyjson.Unmarshaler,
) error {
	if response == nil || response.Body == nil {
		return errors.New("generated trading response body is nil")
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	return unmarshal(response, target)
}

func preserveLegacySymbolSlashes(request *http.Request, symbol string) {
	if request == nil ||
		request.URL == nil ||
		!strings.Contains(symbol, "/") ||
		!hasSafeSlashSegments(symbol) {
		return
	}
	escapedSymbol := url.PathEscape(symbol)
	rawPath := request.URL.EscapedPath()
	suffix := "/" + escapedSymbol
	if !strings.HasSuffix(rawPath, suffix) {
		return
	}
	legacySymbol := strings.ReplaceAll(escapedSymbol, "%2F", "/")
	request.URL.RawPath = strings.TrimSuffix(rawPath, suffix) + "/" + legacySymbol
}

func hasSafeSlashSegments(symbol string) bool {
	for _, segment := range strings.Split(symbol, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

func tradingGeneratedError(response *http.Response, err error) error {
	var publicError *APIError
	if errors.As(err, &publicError) {
		if response != nil {
			_ = generatedruntime.DrainAndClose(response)
		}
		return publicError
	}
	err = generatedruntime.PreserveTransportError(err)
	if response == nil {
		return err
	}
	defer func() {
		_ = generatedruntime.DrainAndClose(response)
	}()
	if response.StatusCode < http.StatusMultipleChoices {
		return err
	}
	if response.Body != nil && response.Body != http.NoBody {
		return APIErrorFromResponse(response)
	}
	clone := *response
	var generatedError *generated.GenericOpenAPIError
	if errors.As(err, &generatedError) {
		clone.Body = io.NopCloser(bytes.NewReader(generatedError.Body()))
	} else {
		clone.Body = generatedruntime.ErrorBody(err)
	}
	return APIErrorFromResponse(&clone)
}
