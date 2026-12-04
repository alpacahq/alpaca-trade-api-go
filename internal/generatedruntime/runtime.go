// Package generatedruntime provides private HTTP primitives for generated facade adapters.
package generatedruntime

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/alpacahq/alpaca-trade-api-go/v3/internal/httptransport"
)

const OperationContextKey = "alpaca.generated-sdk.operation"

var operationSequence atomic.Uint64

// OutboundRequest wraps the SDK-constructed HTTP request passed to a facade
// DoFunc callback so static taint analyzers do not mistake the internal client
// transport hook for an inbound HTTP handler parameter.
type OutboundRequest struct {
	Raw *http.Request
}

type DoFunc func(OutboundRequest) (*http.Response, error)

type doTransport struct {
	do DoFunc
}

type doTransportError struct {
	err error
}

func (e doTransportError) Error() string {
	return e.err.Error()
}

func (e doTransportError) Unwrap() error {
	return e.err
}

type errorBodyReadCloser struct {
	err error
}

func (body errorBodyReadCloser) Read([]byte) (int, error) {
	if body.err == nil {
		return 0, io.EOF
	}
	return 0, body.err
}

func (body errorBodyReadCloser) Close() error {
	return nil
}

// ResponseCapture holds the live normalized HTTP response captured during a
// generated client RoundTrip so facade callers can stream-decode response.Body
// directly with easyjson instead of letting OpenAPI-generated Execute methods
// buffer the entire payload with io.ReadAll and unmarshal it a first time with
// encoding/json.
type ResponseCapture struct {
	mu       sync.Mutex
	response *http.Response
}

type responseCaptureKey struct{}

// WithResponseCapture attaches a fresh per-call ResponseCapture slot to ctx so
// NewDoClient hands OpenAPI Execute an empty http.NoBody stub while preserving
// the live unread *http.Response for the facade caller.
func WithResponseCapture(ctx context.Context) (context.Context, *ResponseCapture) {
	if ctx == nil {
		ctx = context.Background()
	}
	capture := &ResponseCapture{}
	return context.WithValue(ctx, responseCaptureKey{}, capture), capture
}

func (capture *ResponseCapture) store(response *http.Response) {
	if capture == nil {
		_ = DrainAndClose(response)
		return
	}
	capture.mu.Lock()
	var previous *http.Response
	if capture.response != nil && capture.response != response {
		previous = capture.response
	}
	capture.response = response
	capture.mu.Unlock()
	_ = DrainAndClose(previous)
}

// Take returns and clears the captured *http.Response, if any.
func (capture *ResponseCapture) Take() *http.Response {
	if capture == nil {
		return nil
	}
	capture.mu.Lock()
	defer capture.mu.Unlock()
	response := capture.response
	capture.response = nil
	return response
}

func (capture *ResponseCapture) closeAndClear() {
	if capture == nil {
		return
	}
	capture.mu.Lock()
	response := capture.response
	capture.response = nil
	capture.mu.Unlock()
	_ = closeResponse(response)
}

func WithOperation(ctx context.Context, operation string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	marker := operation + "#" + strconv.FormatUint(operationSequence.Add(1), 10)
	//nolint:staticcheck,revive // string key lets transport wrappers read operation tags
	return context.WithValue(ctx, OperationContextKey, marker)
}

func noFollowRedirect(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}

// NewDoClient wraps do as an *http.Client for generated OpenAPI callAPI callers.
// The facade do callback owns timeout, redirects, cookies, and retries, so the
// outer client disables redirect following and leaves Timeout and Jar zero.
func NewDoClient(do DoFunc) *http.Client {
	return &http.Client{
		Transport:     doTransport{do: do},
		CheckRedirect: noFollowRedirect,
	}
}

func (transport doTransport) RoundTrip(
	request *http.Request,
) (*http.Response, error) {
	if transport.do == nil {
		return nil, doTransportError{err: errors.New("generated transport do callback is nil")}
	}
	response, err := transport.do(OutboundRequest{Raw: request})
	if err != nil {
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		return nil, doTransportError{err: err}
	}
	if response == nil {
		return nil, doTransportError{
			err: errors.New("generated transport returned nil response without error"),
		}
	}
	normalizeResponseMetadata(response)
	if encodingErr := httptransport.NormalizeResponseEncoding(response); encodingErr != nil &&
		response.StatusCode < http.StatusMultipleChoices {
		_ = response.Body.Close()
		return nil, doTransportError{err: encodingErr}
	}
	if capture, ok := request.Context().Value(responseCaptureKey{}).(*ResponseCapture); ok && capture != nil {
		capture.store(response)
		return &http.Response{
			StatusCode: response.StatusCode,
			Status:     response.Status,
			Header:     http.Header{},
			Body:       http.NoBody,
			Request:    request,
		}, nil
	}
	return response, nil
}

func normalizeResponseMetadata(response *http.Response) {
	if response.StatusCode == 0 {
		response.StatusCode = http.StatusOK
	}
	if response.Status == "" {
		response.Status = http.StatusText(response.StatusCode)
	}
	if response.Header == nil {
		response.Header = http.Header{}
	}
	if response.Body == nil {
		response.Body = http.NoBody
	}
}

func DrainAndClose(response *http.Response) error {
	return closeResponse(response)
}

func closeResponse(response *http.Response) error {
	if response == nil || response.Body == nil || response.Body == http.NoBody {
		return nil
	}
	body := response.Body
	response.Body = http.NoBody
	_, readErr := io.Copy(io.Discard, body)
	closeErr := body.Close()
	return errors.Join(readErr, closeErr)
}

// ErrorBody returns a ReadCloser whose Read reports err and whose Close is a no-op.
// When err is nil, it returns http.NoBody so readers observe immediate EOF.
func ErrorBody(err error) io.ReadCloser {
	if err == nil {
		return http.NoBody
	}
	return errorBodyReadCloser{err: err}
}

func PreserveTransportError(err error) error {
	var transportErr doTransportError
	if errors.As(err, &transportErr) {
		return transportErr.err
	}
	var outer *url.Error
	if !errors.As(err, &outer) {
		return err
	}
	var inner *url.Error
	if !errors.As(outer.Err, &inner) {
		return err
	}
	return inner
}
