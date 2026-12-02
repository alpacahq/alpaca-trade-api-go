package generatedruntime

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
)

type trackedBody struct {
	reader *strings.Reader
	closed bool
	closes int
	reads  int
}

func newTrackedBody(value string) *trackedBody {
	return &trackedBody{reader: strings.NewReader(value)}
}

func (body *trackedBody) Read(data []byte) (int, error) {
	body.reads++
	return body.reader.Read(data)
}

func (body *trackedBody) Close() error {
	body.closed = true
	body.closes++
	return nil
}

type fakeCustomParam string

type fakeGeneratedClient struct {
	DemoAPI *fakeDemoAPIService
}

type fakeDemoAPIService struct {
	httpClient *http.Client
}

type fakeThreeValRequest struct {
	ctx        context.Context
	httpClient *http.Client
	symbol     string
	filter     string
	panicValue any
	execErr    error
}

func (service *fakeDemoAPIService) BuildThree(
	ctx context.Context,
	symbol fakeCustomParam,
) fakeThreeValRequest {
	return fakeThreeValRequest{
		ctx:        ctx,
		httpClient: service.httpClient,
		symbol:     string(symbol),
	}
}

func (req fakeThreeValRequest) Filter(value string) fakeThreeValRequest {
	req.filter = value
	return req
}

func (req fakeThreeValRequest) WithPanic(value any) fakeThreeValRequest {
	req.panicValue = value
	return req
}

func (req fakeThreeValRequest) WithExecErr(err error) fakeThreeValRequest {
	req.execErr = err
	return req
}

func (req fakeThreeValRequest) Execute() (*string, *http.Response, error) {
	var resp *http.Response
	if req.httpClient != nil {
		outbound, err := http.NewRequestWithContext(
			req.ctx,
			http.MethodGet,
			"https://example.com/"+req.symbol,
			nil,
		)
		if err != nil {
			return nil, nil, err
		}
		resp, err = req.httpClient.Do(outbound)
		if err != nil {
			return nil, resp, err
		}
		// Simulate OpenAPI-generated Execute eagerly reading and closing the
		// response returned by callAPI before decoding.
		_, _ = io.ReadAll(resp.Body)
		_ = resp.Body.Close()
	} else {
		resp = &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}
	}
	if req.panicValue != nil {
		panic(req.panicValue)
	}
	if req.execErr != nil {
		return nil, resp, req.execErr
	}
	combined := req.symbol + ":" + req.filter
	return &combined, resp, nil
}

type fakeTwoValRequest struct {
	ctx        context.Context
	httpClient *http.Client
	id         string
}

func (service *fakeDemoAPIService) BuildTwo(ctx context.Context, id string) fakeTwoValRequest {
	return fakeTwoValRequest{
		ctx:        ctx,
		httpClient: service.httpClient,
		id:         id,
	}
}

func (req fakeTwoValRequest) Execute() (*http.Response, error) {
	if req.httpClient != nil {
		outbound, err := http.NewRequestWithContext(
			req.ctx,
			http.MethodDelete,
			"https://example.com/"+req.id,
			nil,
		)
		if err != nil {
			return nil, err
		}
		resp, err := req.httpClient.Do(outbound)
		if err != nil {
			return resp, err
		}
		_, _ = io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp, nil
	}
	return &http.Response{
		StatusCode: http.StatusNoContent,
		Header:     http.Header{"X-Deleted": {req.id}},
		Body:       http.NoBody,
	}, nil
}

type fakeScalarValRequest struct {
	symbol string
}

func (service *fakeDemoAPIService) BuildScalar(_ context.Context, symbol string) fakeScalarValRequest {
	return fakeScalarValRequest{symbol: symbol}
}

func (req fakeScalarValRequest) Execute() (string, *http.Response, error) {
	return "logo:" + req.symbol, &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
}

type onCloseBody struct {
	*trackedBody
	onClose func()
}

func (body *onCloseBody) Close() error {
	if body.onClose != nil {
		body.onClose()
	}
	return body.trackedBody.Close()
}

func TestDoClientNormalizesResponseAndSatisfiesIOTestReader(t *testing.T) {
	const payload = `{"ok":true}`
	body := newTrackedBody(payload)
	client := NewDoClient(
		func(OutboundRequest) (*http.Response, error) {
			return &http.Response{Body: body}, nil
		},
	)
	request, _ := http.NewRequest(http.MethodGet, "https://example.com", nil)
	got, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	if err := iotest.TestReader(got.Body, []byte(payload)); err != nil {
		t.Fatalf("iotest.TestReader failed: %v", err)
	}
	if err := got.Body.Close(); err != nil {
		t.Fatal(err)
	}
	if got.StatusCode != http.StatusOK || got.Header == nil || body.closes != 1 {
		t.Fatalf("response=%+v closes=%d", got, body.closes)
	}
}

func TestInvokeCapturesUnreadStreamingResponseWithoutEagerBuffering(t *testing.T) {
	const payload = `{"id":"streamed","nested":{"ok":true}}`
	streamBody := newTrackedBody(payload)
	doClient := NewDoClient(
		func(OutboundRequest) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"X-Request-Id": {"stream-1"}},
				Body:       streamBody,
			}, nil
		},
	)
	client := &fakeGeneratedClient{DemoAPI: &fakeDemoAPIService{httpClient: doClient}}

	resp, err := Invoke(
		context.Background(),
		client,
		func(gen *fakeGeneratedClient, ctx context.Context) (*http.Response, error) {
			return Exec(gen.DemoAPI.BuildThree(ctx, "AAPL").Filter("live").Execute())
		},
	)
	if err != nil {
		t.Fatalf("Invoke error: %v", err)
	}
	if streamBody.reads != 0 || streamBody.closes != 0 || streamBody.reader.Len() != len(payload) {
		t.Fatalf("expected unread unclosed stream before facade decode, got reads=%d closes=%d remaining=%d",
			streamBody.reads, streamBody.closes, streamBody.reader.Len())
	}
	if resp.Header.Get("Content-Type") != "" {
		t.Fatalf("expected captured response headers to remain unmutated, got %v", resp.Header)
	}
	readBack, err := io.ReadAll(resp.Body)
	if err != nil || string(readBack) != payload {
		t.Fatalf("readBack=%q err=%v", readBack, err)
	}
	if err := DrainAndClose(resp); err != nil {
		t.Fatalf("DrainAndClose: %v", err)
	}
	if streamBody.closes != 1 {
		t.Fatalf("closes = %d, want 1", streamBody.closes)
	}
}

func TestInvokePropagatesPanicsUnchangedAndClosesCapturedResponse(t *testing.T) {
	panicBody := newTrackedBody(`{"unconsumed":"payload"}`)
	doClient := NewDoClient(
		func(OutboundRequest) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       panicBody,
			}, nil
		},
	)
	client := &fakeGeneratedClient{DemoAPI: &fakeDemoAPIService{httpClient: doClient}}

	const postRoundTripSentinel = "post-roundtrip panic sentinel"
	var recovered any
	func() {
		defer func() {
			recovered = recover()
		}()
		_, _ = Invoke(
			context.Background(),
			client,
			func(gen *fakeGeneratedClient, ctx context.Context) (*http.Response, error) {
				return Exec(gen.DemoAPI.BuildThree(ctx, "AAPL").WithPanic(postRoundTripSentinel).Execute())
			},
		)
	}()
	if recovered != postRoundTripSentinel {
		t.Fatalf("recovered panic = %#v, want %q", recovered, postRoundTripSentinel)
	}
	if panicBody.reader.Len() != 0 || panicBody.closes != 1 {
		t.Fatalf("expected captured response body drained and closed once, remaining=%d closes=%d",
			panicBody.reader.Len(), panicBody.closes)
	}

	const transportSentinel = "transport roundtripper panic"
	panicTransportClient := NewDoClient(
		func(OutboundRequest) (*http.Response, error) {
			panic(transportSentinel)
		},
	)
	transportGenerated := &fakeGeneratedClient{DemoAPI: &fakeDemoAPIService{httpClient: panicTransportClient}}
	recovered = nil
	func() {
		defer func() {
			recovered = recover()
		}()
		_, _ = Invoke(
			context.Background(),
			transportGenerated,
			func(gen *fakeGeneratedClient, ctx context.Context) (*http.Response, error) {
				return Exec(gen.DemoAPI.BuildThree(ctx, "AAPL").Execute())
			},
		)
	}()
	if recovered != transportSentinel {
		t.Fatalf("recovered transport panic = %#v, want %q", recovered, transportSentinel)
	}
}

func TestDoClientDoesNotFollowRedirects(t *testing.T) {
	var calls int
	client := NewDoClient(
		func(outbound OutboundRequest) (*http.Response, error) {
			calls++
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": {"/second"}},
				Body:       http.NoBody,
				Request:    outbound.Raw,
			}, nil
		},
	)
	request, _ := http.NewRequest(http.MethodGet, "https://example.com/first", nil)
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || response.StatusCode != http.StatusFound {
		t.Fatalf("calls=%d status=%d", calls, response.StatusCode)
	}
}

func TestDoClientClosesMalformedGzipSource(t *testing.T) {
	body := newTrackedBody("not gzip")
	client := NewDoClient(
		func(OutboundRequest) (*http.Response, error) {
			return &http.Response{
				Header: http.Header{"Content-Encoding": {"gzip"}},
				Body:   body,
			}, nil
		},
	)
	request, _ := http.NewRequest(http.MethodGet, "https://example.com", nil)
	_, err := client.Do(request)
	if err == nil {
		t.Fatal("expected malformed gzip error")
	}
	preserved := PreserveTransportError(err)
	var urlErr *url.Error
	if errors.As(preserved, &urlErr) {
		t.Fatalf("expected synthetic outer url.Error to be unwrapped, got %#v", preserved)
	}
	if body.closes != 1 {
		t.Fatalf("source closes = %d, want 1", body.closes)
	}
}

func TestDoClientNormalizesNilResponseBody(t *testing.T) {
	callerHeaders := http.Header{"X-Test": {"1"}}
	client := NewDoClient(
		func(OutboundRequest) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusNoContent,
				Header:     callerHeaders,
			}, nil
		},
	)
	request, _ := http.NewRequest(http.MethodDelete, "https://example.com", nil)
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	if response.Body != http.NoBody {
		t.Fatalf("expected http.NoBody for nil response body, got %#v", response.Body)
	}
	if callerHeaders.Get("Content-Type") != "" {
		t.Fatalf("caller header map was mutated: %v", callerHeaders)
	}
	if err := DrainAndClose(response); err != nil {
		t.Fatal(err)
	}

	explicitClient := NewDoClient(
		func(OutboundRequest) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusBadGateway,
				Header:     http.Header{"Content-Type": {"text/html; charset=utf-8"}},
				Body:       http.NoBody,
			}, nil
		},
	)
	errorResp, err := explicitClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	if got := errorResp.Header.Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Fatalf("Content-Type = %q, want text/html; charset=utf-8", got)
	}
	if err := DrainAndClose(errorResp); err != nil {
		t.Fatal(err)
	}

	onceBody := newTrackedBody("payload")
	onceResp := &http.Response{StatusCode: http.StatusOK, Body: onceBody}
	if err := DrainAndClose(onceResp); err != nil {
		t.Fatal(err)
	}
	if err := DrainAndClose(onceResp); err != nil {
		t.Fatal(err)
	}
	if onceBody.closes != 1 {
		t.Fatalf("DrainAndClose closes = %d, want 1", onceBody.closes)
	}
}

func TestPreserveTransportError(t *testing.T) {
	sentinel := errors.New("transport failure")
	inner := &url.Error{
		Op:  "Get",
		URL: "https://redirected.example.com",
		Err: sentinel,
	}
	outer := &url.Error{
		Op:  "Do",
		URL: "https://example.com",
		Err: inner,
	}
	got := PreserveTransportError(outer)
	var gotURL *url.Error
	if !errors.As(got, &gotURL) || gotURL != inner {
		t.Fatalf("got %#v, want inner pointer %#v", got, inner)
	}
	if !errors.Is(got, sentinel) {
		t.Fatal("preserved error does not unwrap to transport sentinel")
	}

	single := PreserveTransportError(inner)
	if !errors.As(single, &gotURL) || gotURL != inner {
		t.Fatalf("single url.Error changed: got %#v", single)
	}
}

func TestWithOperationCreatesUniqueObservableMarkers(t *testing.T) {
	first := WithOperation(context.Background(), "data:StockLatestQuotes")
	//nolint:staticcheck // exercise nil context fallback
	second := WithOperation(nil, "data:StockLatestQuotes")
	one, _ := first.Value(OperationContextKey).(string)
	two, _ := second.Value(OperationContextKey).(string)
	if !strings.HasPrefix(one, "data:StockLatestQuotes#") ||
		!strings.HasPrefix(two, "data:StockLatestQuotes#") ||
		one == two {
		t.Fatalf("markers = %q %q", one, two)
	}
}

func TestInvokeTwoValueAndNilTransportGuards(t *testing.T) {
	voidBody := newTrackedBody(`{"ignored":true}`)
	doClient := NewDoClient(
		func(OutboundRequest) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusNoContent,
				Header:     http.Header{"X-Deleted": {"ord-void"}},
				Body:       voidBody,
			}, nil
		},
	)
	client := &fakeGeneratedClient{DemoAPI: &fakeDemoAPIService{httpClient: doClient}}

	resp, err := Invoke(
		//nolint:staticcheck // exercise nil context fallback inside Invoke
		nil,
		client,
		func(gen *fakeGeneratedClient, ctx context.Context) (*http.Response, error) {
			return gen.DemoAPI.BuildTwo(ctx, "ord-void").Execute()
		},
	)
	if err != nil || resp == nil {
		t.Fatalf("two-value Invoke got resp=%+v err=%v", resp, err)
	}
	if voidBody.reads != 0 || voidBody.closes != 0 {
		t.Fatalf("expected captured response unread until caller drains, reads=%d closes=%d",
			voidBody.reads, voidBody.closes)
	}
	if err := DrainAndClose(resp); err != nil || voidBody.closes != 1 || voidBody.reader.Len() != 0 {
		t.Fatalf("DrainAndClose err=%v closes=%d remaining=%d", err, voidBody.closes, voidBody.reader.Len())
	}

	errorPayload := `{"code":42210000,"message":"cannot cancel"}`
	errorBody := newTrackedBody(errorPayload)
	errorClient := NewDoClient(
		func(OutboundRequest) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusUnprocessableEntity,
				Body:       errorBody,
			}, nil
		},
	)
	errorGen := &fakeGeneratedClient{DemoAPI: &fakeDemoAPIService{httpClient: errorClient}}
	httpErr := errors.New("422 Unprocessable Entity")
	errResp, gotErr := Invoke(
		context.Background(),
		errorGen,
		func(gen *fakeGeneratedClient, ctx context.Context) (*http.Response, error) {
			return Exec(gen.DemoAPI.BuildThree(ctx, "ALL").WithExecErr(httpErr).Execute())
		},
	)
	if !errors.Is(gotErr, httpErr) || errResp == nil {
		t.Fatalf("expected >= 300 error %v, got resp=%+v err=%v", httpErr, errResp, gotErr)
	}
	if errorBody.reads != 0 || errorBody.closes != 0 {
		t.Fatalf("expected >= 300 error body left unread for APIError decoding, reads=%d closes=%d",
			errorBody.reads, errorBody.closes)
	}
	if err := DrainAndClose(errResp); err != nil || errorBody.closes != 1 {
		t.Fatalf("DrainAndClose(errResp) err=%v closes=%d", err, errorBody.closes)
	}

	req, _ := http.NewRequest(http.MethodGet, "https://example.com", nil)
	nilCallbackClient := NewDoClient(nil)
	if _, doErr := nilCallbackClient.Do(req); doErr == nil ||
		!strings.Contains(PreserveTransportError(doErr).Error(), "do callback is nil") {
		t.Fatalf("expected nil do callback error, got %v", doErr)
	}

	nilRespClient := NewDoClient(
		func(OutboundRequest) (*http.Response, error) { return nil, nil },
	)
	_, nilRespErr := nilRespClient.Do(req)
	preserved := PreserveTransportError(nilRespErr)
	var urlErr *url.Error
	if preserved == nil ||
		errors.As(preserved, &urlErr) ||
		!strings.Contains(preserved.Error(), "nil response without error") {
		t.Fatalf("expected unwrapped nil-response transport error, got %#v", preserved)
	}
}

func TestInvokeSupportsNonCapturedBuildersAndScalarModels(t *testing.T) {
	client := &fakeGeneratedClient{DemoAPI: &fakeDemoAPIService{}}

	response, err := Invoke(
		context.Background(),
		client,
		func(gen *fakeGeneratedClient, ctx context.Context) (*http.Response, error) {
			return Exec(gen.DemoAPI.BuildThree(ctx, "AAPL").Filter("active").Execute())
		},
	)
	if err != nil || response == nil || DrainAndClose(response) != nil {
		t.Fatalf("non-captured BuildThree got response=%+v err=%v", response, err)
	}

	response, err = Invoke(
		context.Background(),
		client,
		func(gen *fakeGeneratedClient, ctx context.Context) (*http.Response, error) {
			return gen.DemoAPI.BuildTwo(ctx, "ord-1").Execute()
		},
	)
	if err != nil || response == nil || response.Header.Get("X-Deleted") != "ord-1" {
		t.Fatalf("non-captured BuildTwo got response=%+v err=%v", response, err)
	}
	_ = DrainAndClose(response)

	response, err = Invoke(
		context.Background(),
		client,
		func(gen *fakeGeneratedClient, ctx context.Context) (*http.Response, error) {
			return Exec(gen.DemoAPI.BuildScalar(ctx, "AAPL").Execute())
		},
	)
	if err != nil || response == nil || DrainAndClose(response) != nil {
		t.Fatalf("scalar BuildScalar got response=%+v err=%v", response, err)
	}
}

func TestErrorBodyAndInvokeGuardErrors(t *testing.T) {
	client := &fakeGeneratedClient{DemoAPI: &fakeDemoAPIService{}}
	sentinel := errors.New("synthetic body read error")
	errBody := ErrorBody(sentinel)
	if _, readErr := io.ReadAll(errBody); !errors.Is(readErr, sentinel) {
		t.Fatalf("ErrorBody read error = %v, want %v", readErr, sentinel)
	}
	if closeErr := errBody.Close(); closeErr != nil {
		t.Fatalf("ErrorBody close error = %v", closeErr)
	}
	nilErrBody := ErrorBody(nil)
	if nilErrBody != http.NoBody {
		t.Fatalf("ErrorBody(nil) = %#v, want http.NoBody", nilErrBody)
	}
	if data, readErr := io.ReadAll(nilErrBody); readErr != nil || len(data) != 0 {
		t.Fatalf("ReadAll(ErrorBody(nil)) = %q, %v; want empty, nil", data, readErr)
	}
	if n, readErr := (errorBodyReadCloser{}).Read(make([]byte, 8)); n != 0 || !errors.Is(readErr, io.EOF) {
		t.Fatalf("zero errorBodyReadCloser.Read = (%d, %v), want (0, io.EOF)", n, readErr)
	}

	partialBody := newTrackedBody("ignored on error")
	errClient := NewDoClient(
		func(OutboundRequest) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: partialBody}, sentinel
		},
	)
	req, _ := http.NewRequest(http.MethodGet, "https://example.com", nil)
	_, doErr := errClient.Do(req)
	if doErr == nil || !strings.Contains(doErr.Error(), sentinel.Error()) || !errors.Is(doErr, sentinel) {
		t.Fatalf("expected wrapped transport error %v, got %v", sentinel, doErr)
	}
	if !errors.Is(PreserveTransportError(doErr), sentinel) {
		t.Fatalf("expected preserved transport error %v, got %v", sentinel, doErr)
	}
	if !errors.Is(PreserveTransportError(sentinel), sentinel) {
		t.Fatalf("expected plain error unchanged")
	}
	if partialBody.closes != 1 {
		t.Fatalf("partialBody closes = %d, want 1", partialBody.closes)
	}

	if resp, callErr := Invoke(context.Background(), client, nil); callErr == nil || resp != nil {
		t.Fatalf("expected nil call callback error, got resp=%+v err=%v", resp, callErr)
	}
}

func TestResponseCaptureStoreAndNilReceiverSafety(t *testing.T) {
	nilCaptureBody := newTrackedBody("nil receiver")
	var nilCapture *ResponseCapture
	nilCapture.store(&http.Response{StatusCode: http.StatusOK, Body: nilCaptureBody})
	if nilCaptureBody.closes != 1 || nilCaptureBody.reader.Len() != 0 {
		t.Fatalf("nil capture store closes=%d remaining=%d, want 1 / 0",
			nilCaptureBody.closes, nilCaptureBody.reader.Len())
	}
	if got := nilCapture.Take(); got != nil {
		t.Fatalf("nil capture Take = %#v, want nil", got)
	}
	nilCapture.closeAndClear()

	_, capture := WithResponseCapture(context.Background())
	var takenDuringClose *http.Response
	secondBody := newTrackedBody("second")
	secondResp := &http.Response{StatusCode: http.StatusOK, Body: secondBody}
	firstBody := &onCloseBody{
		trackedBody: newTrackedBody("first"),
		onClose: func() {
			// Take acquires capture.mu, so completing here proves store unlocked
			// capture.mu before draining the replaced response.
			takenDuringClose = capture.Take()
		},
	}
	capture.store(&http.Response{StatusCode: http.StatusOK, Body: firstBody})
	capture.store(secondResp)
	if firstBody.closes != 1 || firstBody.reader.Len() != 0 {
		t.Fatalf("replaced body closes=%d remaining=%d, want 1 / 0",
			firstBody.closes, firstBody.reader.Len())
	}
	if takenDuringClose != secondResp {
		t.Fatalf("Take inside replaced Close = %#v, want secondResp", takenDuringClose)
	}
	if err := DrainAndClose(takenDuringClose); err != nil || secondBody.closes != 1 {
		t.Fatalf("second body DrainAndClose err=%v closes=%d, want nil / 1", err, secondBody.closes)
	}
}

func TestInvokeIsolatesConcurrentCallsSharingParentCaptureContext(t *testing.T) {
	var mu sync.Mutex
	bodies := make(map[string]*trackedBody, 16)

	doClient := NewDoClient(
		func(outbound OutboundRequest) (*http.Response, error) {
			symbol := strings.TrimPrefix(outbound.Raw.URL.Path, "/")
			body := newTrackedBody(`{"symbol":"` + symbol + `"}`)
			mu.Lock()
			bodies[symbol] = body
			mu.Unlock()
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"X-Symbol": {symbol}},
				Body:       body,
			}, nil
		},
	)
	generated := &fakeGeneratedClient{DemoAPI: &fakeDemoAPIService{httpClient: doClient}}
	parentCtx, outer := WithResponseCapture(context.Background())

	var wg sync.WaitGroup
	for index := range 16 {
		symbol := "SYM-" + strconv.Itoa(index)
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := Invoke(
				parentCtx,
				generated,
				func(gen *fakeGeneratedClient, ctx context.Context) (*http.Response, error) {
					return Exec(gen.DemoAPI.BuildThree(ctx, fakeCustomParam(symbol)).Filter("isolated").Execute())
				},
			)
			if err != nil {
				t.Errorf("Invoke(%s): %v", symbol, err)
				return
			}
			data, readErr := io.ReadAll(resp.Body)
			if readErr != nil {
				t.Errorf("ReadAll(%s): %v", symbol, readErr)
			}
			if closeErr := DrainAndClose(resp); closeErr != nil {
				t.Errorf("DrainAndClose(%s): %v", symbol, closeErr)
			}
			want := `{"symbol":"` + symbol + `"}`
			if string(data) != want || resp.Header.Get("X-Symbol") != symbol {
				t.Errorf("got body=%q header=%q, want %q / %q", data, resp.Header.Get("X-Symbol"), want, symbol)
			}
		}()
	}
	wg.Wait()

	if leaked := outer.Take(); leaked != nil {
		t.Fatalf("expected parent capture to remain empty, got %+v", leaked)
	}
	mu.Lock()
	defer mu.Unlock()
	for symbol, body := range bodies {
		if body.closes != 1 {
			t.Fatalf("body %s closes = %d, want 1", symbol, body.closes)
		}
	}
}

func TestDoClientAndInvokeConcurrentSharedClient(t *testing.T) {
	doClient := NewDoClient(
		func(outbound OutboundRequest) (*http.Response, error) {
			marker, _ := outbound.Raw.Context().Value(OperationContextKey).(string)
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"X-Marker": {marker}},
				Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
			}, nil
		},
	)
	generated := &fakeGeneratedClient{DemoAPI: &fakeDemoAPIService{}}

	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx := WithOperation(context.Background(), "trading:getAccount")
			req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, "https://example.com", nil)
			if reqErr != nil {
				t.Errorf("NewRequestWithContext: %v", reqErr)
				return
			}
			resp, doErr := doClient.Do(req)
			if doErr != nil {
				t.Errorf("doClient.Do: %v", doErr)
				return
			}
			if closeErr := DrainAndClose(resp); closeErr != nil {
				t.Errorf("DrainAndClose: %v", closeErr)
				return
			}
			if invokeResp, invokeErr := Invoke(
				ctx,
				generated,
				func(gen *fakeGeneratedClient, callCtx context.Context) (*http.Response, error) {
					return Exec(gen.DemoAPI.BuildThree(callCtx, "MSFT").Filter("ok").Execute())
				},
			); invokeErr != nil {
				t.Errorf("Invoke: %v", invokeErr)
			} else {
				_ = DrainAndClose(invokeResp)
			}
		}()
	}
	wg.Wait()
}
