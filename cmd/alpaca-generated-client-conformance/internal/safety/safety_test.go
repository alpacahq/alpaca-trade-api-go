package safety

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRejectsUnsafeBaseURLs(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{
		"https://127.0.0.1:4010",
		"http://localhost:4010",
		"http://192.0.2.1:4010",
		"http://127.0.0.1",
		"http://user@127.0.0.1:4010",
		"http://127.0.0.1:4010/path",
		"http://127.0.0.1:4010?q=1",
		"http://127.0.0.1:4010/#fragment",
		"http://[::2]:4010",
	} {
		if _, err := NewEndpoint(raw); err == nil {
			t.Errorf("accepted unsafe URL %q", raw)
		}
	}
	for _, raw := range []string{"http://127.0.0.1:4010", "http://127.255.1.2:4010", "http://[::1]:4010"} {
		if _, err := NewEndpoint(raw); err != nil {
			t.Errorf("rejected loopback URL %q: %v", raw, err)
		}
	}
}

func TestTransportRejectsRedirectAndHonorsContext(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "http://192.0.2.1/escape", http.StatusFound)
		default:
			<-r.Context().Done()
		}
	}))
	defer server.Close()
	endpoint, err := NewEndpoint(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	_, redirectErr := endpoint.Client.Get(server.URL + "/redirect")
	if redirectErr == nil ||
		!strings.Contains(redirectErr.Error(), "redirects are forbidden") {
		t.Fatalf("redirect result: %v", redirectErr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/wait", nil)
	if _, err := endpoint.Client.Do(req); err == nil {
		t.Fatal("timeout was not enforced")
	}
}

func TestResponseAndRequestBodyLimits(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.Copy(w, io.LimitReader(strings.NewReader(strings.Repeat("x", MaxResponseBody+2)), MaxResponseBody+2))
	}))
	defer server.Close()
	endpoint, err := NewEndpoint(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := endpoint.Client.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if _, err := io.ReadAll(resp.Body); err == nil || !strings.Contains(err.Error(), "body exceeds") {
		t.Fatalf("oversized response result: %v", err)
	}
	req, _ := http.NewRequest(http.MethodPost, server.URL, strings.NewReader(strings.Repeat("x", MaxRequestBody+1)))
	if _, err := endpoint.Client.Do(req); err == nil || !strings.Contains(err.Error(), "request body exceeds") {
		t.Fatalf("oversized request result: %v", err)
	}
}

func TestDialerRejectsPerConnectionTargetMutation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	endpoint, err := NewEndpoint(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	mutated := strings.Replace(server.URL, "127.0.0.1", "127.0.0.2", 1)
	if _, err := endpoint.Client.Get(mutated); err == nil || !strings.Contains(err.Error(), "differs from approved") {
		t.Fatalf("per-connection target mutation result: %v", err)
	}
}
