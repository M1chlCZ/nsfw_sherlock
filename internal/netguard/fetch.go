// Package netguard fetches remote resources without reaching private
// networks, loopback, link-local or other reserved addresses.
package netguard

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Errors returned by the fetcher.
var (
	ErrInvalidURL    = errors.New("netguard: invalid URL")
	ErrBlockedTarget = errors.New("netguard: target address is not public")
	ErrTooLarge      = errors.New("netguard: response is too large")
	ErrFetch         = errors.New("netguard: fetch failed")
)

const (
	defaultTimeout     = 10 * time.Second
	defaultMaxBytes    = 20 << 20
	dialTimeout        = 5 * time.Second
	maxRedirects       = 3
	maxURLLength       = 2048
	responseHeaderTime = 10 * time.Second
)

// Fetcher downloads images from public URLs.
type Fetcher struct {
	client       *http.Client
	maxBytes     int64
	allowPrivate bool
}

// New creates a Fetcher. maxBytes caps a response body; a value at or below
// zero uses 20 MiB. allowPrivate disables the private-address guard and is
// intended for deployments whose image store runs on the local network.
func New(maxBytes int64, allowPrivate bool) *Fetcher {
	if maxBytes <= 0 {
		maxBytes = defaultMaxBytes
	}
	fetcher := &Fetcher{maxBytes: maxBytes, allowPrivate: allowPrivate}
	fetcher.client = &http.Client{
		Transport:     fetcher.transport(),
		Timeout:       defaultTimeout,
		CheckRedirect: fetcher.checkRedirect,
	}
	return fetcher
}

// NewTransport returns an HTTP transport that checks resolved addresses when dialing.
func NewTransport(allowPrivate bool) *http.Transport {
	return (&Fetcher{allowPrivate: allowPrivate}).transport()
}

func (f *Fetcher) transport() *http.Transport {
	return &http.Transport{
		DialContext:           f.dialContext,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   dialTimeout,
		ResponseHeaderTimeout: responseHeaderTime,
		MaxIdleConns:          4,
		IdleConnTimeout:       30 * time.Second,
	}
}

// Get downloads an image. The result is at most the configured byte limit.
func (f *Fetcher) Get(ctx context.Context, rawURL string) ([]byte, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" || len(rawURL) > maxURLLength {
		return nil, fmt.Errorf("%w: the URL is empty or longer than %d bytes", ErrInvalidURL, maxURLLength)
	}
	target, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidURL, err)
	}
	if err := f.validate(ctx, target); err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidURL, err)
	}
	request.Header.Set("Accept", "image/*")
	request.Header.Set("User-Agent", "nsfw-sherlock")
	response, err := f.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrFetch, err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: the server answered HTTP %d", ErrFetch, response.StatusCode)
	}
	if response.ContentLength > f.maxBytes {
		return nil, fmt.Errorf("%w: %d bytes", ErrTooLarge, response.ContentLength)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, f.maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrFetch, err)
	}
	if int64(len(body)) > f.maxBytes {
		return nil, fmt.Errorf("%w: the body exceeds %d bytes", ErrTooLarge, f.maxBytes)
	}
	if len(body) == 0 {
		return nil, fmt.Errorf("%w: the response is empty", ErrFetch)
	}
	return body, nil
}

func (f *Fetcher) validate(ctx context.Context, target *url.URL) error {
	if target == nil || target.Host == "" {
		return fmt.Errorf("%w: the URL has no host", ErrInvalidURL)
	}
	if target.Scheme != "http" && target.Scheme != "https" {
		return fmt.Errorf("%w: only http and https are allowed", ErrInvalidURL)
	}
	if target.User != nil {
		return fmt.Errorf("%w: credentials in the URL are not allowed", ErrInvalidURL)
	}
	if f.allowPrivate {
		return nil
	}
	_, err := f.resolve(ctx, target.Hostname())
	return err
}

func (f *Fetcher) resolve(ctx context.Context, host string) ([]net.IPAddr, error) {
	addresses, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("%w: cannot resolve %q", ErrInvalidURL, host)
	}
	if len(addresses) == 0 {
		return nil, fmt.Errorf("%w: %q has no addresses", ErrInvalidURL, host)
	}
	for _, address := range addresses {
		if blocked(address.IP) {
			return nil, fmt.Errorf("%w: %s", ErrBlockedTarget, address.IP)
		}
	}
	return addresses, nil
}

func blocked(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsMulticast() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return true
	}
	if ipv4 := ip.To4(); ipv4 != nil {
		if ipv4[0] == 0 || ipv4[0] >= 240 || ipv4.Equal(net.IPv4bcast) {
			return true
		}
		if ipv4[0] == 100 && ipv4[1] >= 64 && ipv4[1] <= 127 {
			return true
		}
	}
	return false
}

func (f *Fetcher) dialContext(ctx context.Context, network, address string) (net.Conn, error) {
	if f.allowPrivate {
		return (&net.Dialer{Timeout: dialTimeout}).DialContext(ctx, network, address)
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidURL, err)
	}
	addresses, err := f.resolve(ctx, host)
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Timeout: dialTimeout}
	var lastErr error
	for _, resolved := range addresses {
		connection, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(resolved.IP.String(), port))
		if dialErr == nil {
			return connection, nil
		}
		lastErr = dialErr
	}
	if lastErr == nil {
		lastErr = ErrBlockedTarget
	}
	return nil, fmt.Errorf("%w: %w", ErrFetch, lastErr)
}

func (f *Fetcher) checkRedirect(request *http.Request, via []*http.Request) error {
	if len(via) > maxRedirects {
		return fmt.Errorf("%w: more than %d redirects", ErrInvalidURL, maxRedirects)
	}
	return f.validate(request.Context(), request.URL)
}
