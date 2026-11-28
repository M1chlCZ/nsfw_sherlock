package netguard

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetcherGetsAPublicStyleURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("image-bytes"))
	}))
	defer server.Close()

	fetcher := New(1<<20, true)
	body, err := fetcher.Get(context.Background(), server.URL+"/pic.jpg")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if string(body) != "image-bytes" {
		t.Errorf("body = %q, want image-bytes", body)
	}
}

func TestFetcherRejectsPrivateTargetsByDefault(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("image-bytes"))
	}))
	defer server.Close()

	fetcher := New(1<<20, false)
	_, err := fetcher.Get(context.Background(), server.URL+"/pic.jpg")
	if !errors.Is(err, ErrBlockedTarget) {
		t.Fatalf("Get error = %v, want ErrBlockedTarget", err)
	}
}

func TestFetcherRejectsInvalidURLs(t *testing.T) {
	fetcher := New(1<<20, true)
	cases := []string{
		"",
		"ftp://example.com/image.jpg",
		"file:///etc/passwd",
		"https://user:secret@example.com/image.jpg",
		"https:///image.jpg",
		"https://example.com/" + strings.Repeat("a", maxURLLength),
	}
	for _, rawURL := range cases {
		if _, err := fetcher.Get(context.Background(), rawURL); !errors.Is(err, ErrInvalidURL) {
			t.Errorf("Get(%q) error = %v, want ErrInvalidURL", rawURL, err)
		}
	}
}

func TestFetcherEnforcesTheBodyLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(make([]byte, 64))
	}))
	defer server.Close()

	fetcher := New(16, true)
	if _, err := fetcher.Get(context.Background(), server.URL); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("Get error = %v, want ErrTooLarge", err)
	}
}

func TestFetcherRejectsErrorStatuses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "missing", http.StatusNotFound)
	}))
	defer server.Close()

	fetcher := New(1<<20, true)
	if _, err := fetcher.Get(context.Background(), server.URL); !errors.Is(err, ErrFetch) {
		t.Fatalf("Get error = %v, want ErrFetch", err)
	}
}

func TestBlockedAddresses(t *testing.T) {
	cases := []struct {
		address string
		blocked bool
	}{
		{"127.0.0.1", true},
		{"10.1.2.3", true},
		{"172.16.4.5", true},
		{"192.168.1.1", true},
		{"169.254.1.1", true},
		{"0.0.0.0", true},
		{"0.1.2.3", true},
		{"100.64.0.1", true},
		{"100.127.255.254", true},
		{"224.0.0.1", true},
		{"255.255.255.255", true},
		{"240.0.0.1", true},
		{"8.8.8.8", false},
		{"1.1.1.1", false},
		{"100.128.0.1", false},
		{"::1", true},
		{"fe80::1", true},
		{"fc00::1", true},
		{"ff02::1", true},
		{"2001:4860:4860::8888", false},
	}
	for _, testCase := range cases {
		ip := net.ParseIP(testCase.address)
		if ip == nil {
			t.Fatalf("ParseIP(%q) = nil", testCase.address)
		}
		if got := blocked(ip); got != testCase.blocked {
			t.Errorf("blocked(%s) = %v, want %v", testCase.address, got, testCase.blocked)
		}
	}
}

func TestDialGuardRejectsPrivateAddresses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer server.Close()

	fetcher := New(1<<20, false)
	host, port, err := net.SplitHostPort(strings.TrimPrefix(server.URL, "http://"))
	if err != nil {
		t.Fatalf("split host: %v", err)
	}
	if _, err := fetcher.dialContext(context.Background(), "tcp", net.JoinHostPort(host, port)); !errors.Is(
		err,
		ErrBlockedTarget,
	) {
		t.Fatalf("dial error = %v, want ErrBlockedTarget", err)
	}
}

func TestRedirectValidationRejectsPrivateTargets(t *testing.T) {
	fetcher := New(1<<20, false)
	request, err := http.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"http://127.0.0.1/image.jpg",
		nil,
	)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	via := make([]*http.Request, maxRedirects+1)
	if err := fetcher.checkRedirect(request, via); !errors.Is(err, ErrInvalidURL) {
		t.Fatalf("redirect error = %v, want ErrInvalidURL for too many redirects", err)
	}
	if err := fetcher.checkRedirect(request, nil); !errors.Is(err, ErrBlockedTarget) {
		t.Fatalf("redirect error = %v, want ErrBlockedTarget", err)
	}
}
