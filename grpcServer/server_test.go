package grpcserver

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"nsfw_sherlock/config"
	"nsfw_sherlock/engine"
	"nsfw_sherlock/grpcModels"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
)

func TestRPCTimeout(t *testing.T) {
	override(t, &rpcTimeout, 20*time.Millisecond)
	analyzer := &fakeAnalyzer{fn: func(context.Context, []byte) (engine.Analysis, error) {
		time.Sleep(200 * time.Millisecond)
		return engine.Analysis{}, nil
	}}
	client := newTestClient(t, analyzer, nil)

	start := time.Now()
	_, err := client.Detect(context.Background(), &grpcModels.NSFWRequest{Base64: encodePayload(t)})
	assertCode(t, err, codes.DeadlineExceeded)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("RPC took %s, want near the 20ms timeout", elapsed)
	}
}

func TestRPCConcurrencyLimiter(t *testing.T) {
	override(t, &rpcConcurrency, 1)

	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()

	analyzer := &fakeAnalyzer{fn: func(context.Context, []byte) (engine.Analysis, error) {
		entered <- struct{}{}
		<-release
		return engine.Analysis{}, nil
	}}
	client := newTestClient(t, analyzer, nil)
	payload := encodePayload(t)

	firstErr := make(chan error, 1)
	go func() {
		_, err := client.Detect(context.Background(), &grpcModels.NSFWRequest{Base64: payload})
		firstErr <- err
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("first RPC did not reach the analyzer")
	}

	_, err := client.Detect(context.Background(), &grpcModels.NSFWRequest{Base64: payload})
	assertCode(t, err, codes.ResourceExhausted)

	unblock()
	if err := <-firstErr; err != nil {
		t.Fatalf("first RPC error = %v, want nil", err)
	}
}

func TestAPIKeyInterceptor(t *testing.T) {
	analyzer := &fakeAnalyzer{}
	client := newTestClientWithAPIKeys(t, analyzer, nil, []string{"secret"})
	payload := encodePayload(t)

	_, err := client.Detect(context.Background(), &grpcModels.NSFWRequest{Base64: payload})
	assertCode(t, err, codes.Unauthenticated)
	if calls, _ := analyzer.snapshot(); calls != 0 {
		t.Fatalf("analyzer calls after missing key = %d, want 0", calls)
	}

	wrongKey := metadata.AppendToOutgoingContext(context.Background(), "x-api-key", "wrong")
	_, err = client.Detect(wrongKey, &grpcModels.NSFWRequest{Base64: payload})
	assertCode(t, err, codes.Unauthenticated)
	if calls, _ := analyzer.snapshot(); calls != 0 {
		t.Fatalf("analyzer calls after wrong key = %d, want 0", calls)
	}

	validKey := metadata.AppendToOutgoingContext(context.Background(), "x-api-key", "secret")
	if _, err := client.Detect(validKey, &grpcModels.NSFWRequest{Base64: payload}); err != nil {
		t.Fatalf("Detect() with valid key error = %v", err)
	}
	if calls, _ := analyzer.snapshot(); calls != 1 {
		t.Fatalf("analyzer calls after valid key = %d, want 1", calls)
	}
}

func TestStartGrpcServerRejectsRateLimit(t *testing.T) {
	err := StartGrpcServer(
		context.Background(),
		config.Config{RateLimitRPM: 1},
		&fakeAnalyzer{},
		nil,
		testLogger(),
	)
	if err == nil || !strings.Contains(err.Error(), "RATE_LIMIT_RPM") {
		t.Fatalf("StartGrpcServer() error = %v, want RATE_LIMIT_RPM error", err)
	}
}
