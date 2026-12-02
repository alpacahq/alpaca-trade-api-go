package marketdata

import (
	"bytes"
	"errors"
	"io"
	"net/http"

	"github.com/alpacahq/alpaca-trade-api-go/v3/alpaca"
	generated "github.com/alpacahq/alpaca-trade-api-go/v3/internal/generated/marketdata"
	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/generatedruntime"
)

func marketDataGeneratedError(response *http.Response, err error) error {
	var publicError *alpaca.APIError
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
		return alpaca.APIErrorFromResponse(response)
	}
	clone := *response
	var generatedError *generated.GenericOpenAPIError
	if errors.As(err, &generatedError) {
		clone.Body = io.NopCloser(bytes.NewReader(generatedError.Body()))
	} else {
		clone.Body = generatedruntime.ErrorBody(err)
	}
	return alpaca.APIErrorFromResponse(&clone)
}
