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
)

type Endpoint struct {
	URL    string
	Host   string
	Port   string
	Client *http.Client
}

type approvedEndpoint struct {
	host    string
	port    string
	address string
}

func NewEndpoint(raw string) (Endpoint, error) {
	approved, err := parseEndpoint(raw)
	if err != nil {
		return Endpoint{}, err
	}
	transport := newTransport(approved)
	client := &http.Client{
		Transport: transport,
		Timeout:   ExecutionTimeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return ErrRedirectForbidden
		},
	}
	return Endpoint{
		URL: "http://" + approved.address, Host: approved.host,
		Port: approved.port, Client: client,
	}, nil
}

func parseEndpoint(raw string) (approvedEndpoint, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return approvedEndpoint{}, fmt.Errorf("parse base URL: %w", err)
	}
	if u.Scheme != "http" {
		return approvedEndpoint{}, errors.New("base URL scheme must be http")
	}
	if u.User != nil {
		return approvedEndpoint{}, errors.New("base URL userinfo is forbidden")
	}
	if u.Fragment != "" || u.RawQuery != "" || (u.Path != "" && u.Path != "/") {
		return approvedEndpoint{}, errors.New(
			"base URL must not contain path, query, or fragment",
		)
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	if ip == nil {
		return approvedEndpoint{}, errors.New(
			"base URL host must be a loopback IP literal",
		)
	}
	if err := validateLoopbackHost(host, ip); err != nil {
		return approvedEndpoint{}, err
	}
	port := u.Port()
	if port == "" {
		return approvedEndpoint{}, errors.New(
			"base URL must include an explicit port",
		)
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return approvedEndpoint{}, errors.New("base URL port is invalid")
	}
	return approvedEndpoint{
		host: host, port: port, address: net.JoinHostPort(host, port),
	}, nil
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

func newTransport(approved approvedEndpoint) http.RoundTripper {
	ip := net.ParseIP(approved.host)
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
			if network != "tcp" && network != "tcp4" && network != "tcp6" {
				return nil, fmt.Errorf("network %q is forbidden", network)
			}
			requestHost, requestPort, err := net.SplitHostPort(address)
			if err != nil {
				return nil, fmt.Errorf("invalid dial address: %w", err)
			}
			requestIP := net.ParseIP(requestHost)
			if requestIP == nil ||
				!requestIP.Equal(ip) ||
				requestPort != approved.port {
				return nil, fmt.Errorf(
					"dial target %q differs from approved loopback endpoint",
					address,
				)
			}
			return dialer.DialContext(ctx, "tcp", approved.address)
		},
	}
	return &limitTransport{base: transport}
}

func ClearProxyEnvironment() {
	for _, name := range []string{
		"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY",
		"http_proxy", "https_proxy", "all_proxy", "no_proxy",
	} {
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
	if req.Body != nil && req.ContentLength < 0 {
		req.Body = &limitReadCloser{Reader: io.LimitReader(req.Body, MaxRequestBody+1), Closer: req.Body, max: MaxRequestBody}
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
