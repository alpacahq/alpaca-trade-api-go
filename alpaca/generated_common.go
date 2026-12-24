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

type generatedTradingTargetPtr[T any] interface {
	*T
	easyjson.Unmarshaler
}

func decodeGeneratedTradingValue[T any, PT generatedTradingTargetPtr[T]](
	response *http.Response,
) (*T, error) {
	var value T
	if err := decodeGeneratedTradingResponse(response, PT(&value)); err != nil {
		return nil, err
	}
	return &value, nil
}

func decodeGeneratedTradingSlice[S ~[]E, E any, PS generatedTradingTargetPtr[S]](
	response *http.Response,
) ([]E, error) {
	var values S
	if err := decodeGeneratedTradingResponse(response, PS(&values)); err != nil {
		return nil, err
	}
	return values, nil
}

var (
	legacySlashNormalizer = strings.NewReplacer(
		"%2F", "/",
		"%2f", "/",
	)
	legacyEscapedSlashRestorer = strings.NewReplacer(
		"%2F", "/",
		"%252F", "%2F",
		"%252f", "%2f",
	)
)

// preserveLegacySymbolSlashes restores literal '/' and pre-escaped '%2F'/'%2f'
// separators in the trailing path segment. Callers invoke it only for symbol
// path parameters that may carry slash-delimited crypto pairs; non-symbol
// resource identifiers (orderID, watchlistID, announcementID, and OCC
// symbolOrID) omit it and keep standard segment escaping.
func preserveLegacySymbolSlashes(request *http.Request, symbol string) {
	if request == nil || request.URL == nil {
		return
	}
	normalizedSymbol := legacySlashNormalizer.Replace(symbol)
	if !strings.Contains(normalizedSymbol, "/") ||
		!hasSafeSlashSegments(normalizedSymbol) {
		return
	}
	escapedSymbol := url.PathEscape(symbol)
	rawPath := request.URL.EscapedPath()
	rawSuffix := "/" + escapedSymbol
	pathSuffix := "/" + symbol
	if !strings.HasSuffix(rawPath, rawSuffix) ||
		!strings.HasSuffix(request.URL.Path, pathSuffix) {
		return
	}
	legacySymbol := legacyEscapedSlashRestorer.Replace(escapedSymbol)
	request.URL.Path = strings.TrimSuffix(request.URL.Path, pathSuffix) + "/" + normalizedSymbol
	request.URL.RawPath = strings.TrimSuffix(rawPath, rawSuffix) + "/" + legacySymbol
}

func hasSafeSlashSegments(symbol string) bool {
	for segment := range strings.SplitSeq(symbol, "/") {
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
