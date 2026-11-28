package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thulasiram/oto/internal/app"
	"github.com/thulasiram/oto/internal/platform/config"
	"github.com/thulasiram/oto/internal/platform/telemetry"
)

// `oto worker` holds every job, delivery and thread-ordering collector, and in a
// deployment that runs it apart from the API it used to listen on nothing — so
// none of those series could be scraped and none of their alerts could fire.
// These tests pin the listener that fixes that, and how little it serves.

// workerContainer builds a container the way `oto worker` does, minus the
// database: the metrics listener needs only the config and the registry.
func workerContainer(t *testing.T, addr string) *app.Container {
	t.Helper()
	cfg := config.Default()
	cfg.Telemetry.WorkerMetricsAddr = addr
	tel, err := telemetry.Setup(t.Context(), cfg)
	require.NoError(t, err)
	c, err := app.New(t.Context(), app.Options{
		Config: cfg, Telemetry: tel, Logger: slog.New(slog.DiscardHandler),
	})
	require.NoError(t, err)
	return c
}

// freeAddr reserves a loopback port and releases it for the listener under test.
func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := l.Addr().String()
	require.NoError(t, l.Close())
	return addr
}

func TestWorkerServesOnlyItsMetrics(t *testing.T) {
	t.Parallel()

	addr := freeAddr(t)
	c := workerContainer(t, addr)

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- serveWorkerMetrics(ctx, c) }()

	get := func(path string) (int, string) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+path, nil)
		require.NoError(t, err)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0, err.Error()
		}
		defer func() { _ = resp.Body.Close() }()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}

	require.Eventually(t, func() bool {
		status, _ := get("/metrics")
		return status == http.StatusOK
	}, 5*time.Second, 20*time.Millisecond, "the worker never started serving its registry")

	status, body := get("/metrics")
	require.Equal(t, http.StatusOK, status)
	require.True(t, strings.Contains(body, "go_goroutines"),
		"the worker's own registry is what this port serves")

	// Nothing but the registry: a probe here would claim a liveness the listener
	// cannot see, and an API route would be a second front door.
	for _, path := range []string{"/healthz", "/readyz", "/api/v1/stats/overview", "/openapi.json"} {
		status, _ := get(path)
		require.Equal(t, http.StatusNotFound, status, path)
	}

	cancel()
	select {
	case err := <-done:
		require.NoError(t, err, "a signal is a clean shutdown, not a failure")
	case <-time.After(10 * time.Second):
		t.Fatal("the metrics listener did not stop on cancellation")
	}
}

func TestWorkerWithNoMetricsAddrListensOnNothing(t *testing.T) {
	t.Parallel()

	c := workerContainer(t, "")
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- serveWorkerMetrics(ctx, c) }()

	select {
	case err := <-done:
		t.Fatalf("with no address the worker must block until a signal, and it returned %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	cancel()
	require.NoError(t, <-done)
}
