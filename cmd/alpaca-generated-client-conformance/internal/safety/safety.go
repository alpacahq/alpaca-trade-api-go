package safety

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	MaxRequestBody   = 1 << 20
	MaxResponseBody  = 8 << 20
	ExecutionTimeout = 5 * time.Second
)

var (
	ErrRedirectForbidden = errors.New("redirects are forbidden")
	ErrBodyLimit         = errors.New("body size limit exceeded")
	allowedDialNetworks  = []string{"tcp", "tcp4", "tcp6"}
)

type Endpoint struct {
	URL    string
	Client *http.Client
}

func NewEndpoint(raw string) (Endpoint, error) {
	host, port, err := parseEndpoint(raw)
	if err != nil {
		return Endpoint{}, err
	}
	address := net.JoinHostPort(host, port)
	transport := newTransport(host, port, address)
	client := &http.Client{
		Transport: transport,
		Timeout:   ExecutionTimeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return ErrRedirectForbidden
		},
	}
	return Endpoint{
		URL:    "http://" + address,
		Client: client,
	}, nil
}

func parseEndpoint(raw string) (string, string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", "", fmt.Errorf("parse base URL: %w", err)
	}
	if u.Scheme != "http" {
		return "", "", errors.New("base URL scheme must be http")
	}
	if u.User != nil {
		return "", "", errors.New("base URL userinfo is forbidden")
	}
	if u.Fragment != "" || u.RawQuery != "" || (u.Path != "" && u.Path != "/") {
		return "", "", errors.New(
			"base URL must not contain path, query, or fragment",
		)
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	if ip == nil {
		return "", "", errors.New(
			"base URL host must be a loopback IP literal",
		)
	}
	if err := validateLoopbackHost(host, ip); err != nil {
		return "", "", err
	}
	port := u.Port()
	if port == "" {
		return "", "", errors.New(
			"base URL must include an explicit port",
		)
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return "", "", errors.New("base URL port is invalid")
	}
	return host, port, nil
}

func validateLoopbackHost(host string, ip net.IP) error {
	if ip4 := ip.To4(); ip4 != nil {
		if strings.HasPrefix(host, "127.") && ip4[0] == 127 {
			return nil
		}
		return errors.New("base URL IPv4 host must be in 127.0.0.0/8")
	}
	if host != "::1" {
		return errors.New("base URL IPv6 host must be ::1")
	}
	return nil
}

func newTransport(host, port, approvedAddress string) http.RoundTripper {
	ip := net.ParseIP(host)
	dialer := &net.Dialer{Timeout: time.Second, KeepAlive: -1}
	transport := &http.Transport{
		Proxy:                 nil,
		DisableKeepAlives:     true,
		DisableCompression:    true,
		ForceAttemptHTTP2:     false,
		MaxIdleConns:          0,
		ResponseHeaderTimeout: 2 * time.Second,
		ExpectContinueTimeout: time.Second,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			if !slices.Contains(allowedDialNetworks, network) {
				return nil, fmt.Errorf("network %q is forbidden", network)
			}
			requestHost, requestPort, err := net.SplitHostPort(address)
			if err != nil {
				return nil, fmt.Errorf("invalid dial address: %w", err)
			}
			requestIP := net.ParseIP(requestHost)
			if requestIP == nil ||
				!requestIP.Equal(ip) ||
				requestPort != port {
				return nil, fmt.Errorf(
					"dial target %q differs from approved loopback endpoint",
					address,
				)
			}
			return dialer.DialContext(ctx, "tcp", approvedAddress)
		},
	}
	return &limitTransport{base: transport}
}

func ClearProxyEnvironment() {
	for _, name := range []string{
		"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY",
		"http_proxy", "https_proxy", "all_proxy", "no_proxy",
	} {
		// Fixed non-empty ASCII names cannot fail os.Unsetenv on supported platforms.
		_ = os.Unsetenv(name)
	}
}

type limitTransport struct {
	base http.RoundTripper
}

func (t *limitTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "http" {
		return nil, errors.New("transport rejected non-http request")
	}
	if req.ContentLength > MaxRequestBody {
		return nil, fmt.Errorf("%w: request body exceeds %d bytes", ErrBodyLimit, MaxRequestBody)
	}
	if req.Body != nil && req.Body != http.NoBody {
		cloned := req.Clone(req.Context())
		cloned.GetBody = nil
		cloned.Body = &limitReadCloser{
			Reader: io.LimitReader(req.Body, MaxRequestBody+1),
			Closer: req.Body,
			max:    MaxRequestBody,
		}
		req = cloned
	}
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	resp.Body = &limitReadCloser{
		Reader: io.LimitReader(resp.Body, MaxResponseBody+1),
		Closer: resp.Body,
		max:    MaxResponseBody,
	}
	return resp, nil
}

type limitReadCloser struct {
	io.Reader
	io.Closer
	max  int64
	read int64
}

func (r *limitReadCloser) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.read += int64(n)
	if r.read > r.max {
		return n, fmt.Errorf("%w: body exceeds %d bytes", ErrBodyLimit, r.max)
	}
	return n, err
}
