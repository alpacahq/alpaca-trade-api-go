package generatedruntime

import (
	"context"
	"errors"
	"net/http"
)

// CallFunc executes a typed generated API request using the per-call captured
// context prepared by Invoke.
type CallFunc[C any] func(client C, ctx context.Context) (*http.Response, error)

// Exec adapts a 3-value OpenAPI Execute() (T, *http.Response, error) return
// tuple into (*http.Response, error) for Invoke callbacks.
func Exec[T any](_ T, response *http.Response, err error) (*http.Response, error) {
	return response, err
}

// Invoke attaches an isolated per-call ResponseCapture to ctx, runs call, and
// returns the captured unread HTTP response. If call panics (for example from
// an uninitialized facade client or a custom RoundTripper), any captured
// response stream is closed before the original panic propagates unchanged.
func Invoke[C any](
	ctx context.Context,
	client C,
	call CallFunc[C],
) (*http.Response, error) {
	if call == nil {
		return nil, errors.New("generated call callback is nil")
	}
	capturedCtx, capture := WithResponseCapture(ctx)
	panicked := true
	defer func() {
		if panicked {
			capture.closeAndClear()
		}
	}()
	directResp, err := call(client, capturedCtx)
	panicked = false
	return finalizeResponse(capture, directResp), err
}

func finalizeResponse(
	capture *ResponseCapture,
	directResp *http.Response,
) *http.Response {
	if captured := capture.Take(); captured != nil {
		if directResp != nil && directResp != captured {
			_ = DrainAndClose(directResp)
		}
		return captured
	}
	return directResp
}
