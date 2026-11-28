package main

import (
	"context"
	"log/slog"

	"github.com/thulasiram/oto/internal/app"
	"github.com/thulasiram/oto/internal/platform/httpx"
)

// serve runs the HTTP surface until ctx ends, then drains in-flight requests.
//
// The route table, the middleware order and every security grouping belong to
// `internal/app` — the composition root is the one place allowed to know which
// routes must sit outside the timeout, outside the authenticator and outside
// anything that touches the request body. This function is deliberately four
// lines long: a router assembled here would be a second place those rules could
// be written differently.
func serve(ctx context.Context, c *app.Container) error {
	cfg := c.Config.HTTP
	srv := httpx.NewServer(cfg, c.Router())

	c.Logger.Info("listening",
		slog.String("addr", cfg.Addr),
		slog.Bool("metrics", c.Config.Telemetry.MetricsEnabled),
		slog.Bool("db", c.Pools != nil),
		slog.Bool("workers", c.WorkersEnabled))

	// Serve returns only after the server has stopped accepting and drained; the
	// worker pool is drained afterwards, by the container's own Close.
	return httpx.Serve(ctx, srv, cfg)
}

// serveWorkerMetrics runs `oto worker`'s metrics-only listener until ctx ends.
//
// ⭐ IT EXISTS BECAUSE EVERY JOB, DELIVERY AND THREAD-ORDERING COLLECTOR LIVES IN
// THE WORKER. A deployment that runs `oto api` and `oto worker` apart scrapes the
// API, whose registry holds none of them — so `oto_jobs_dead_total`,
// `oto_delivery_claim_lost_total` and the rest of their alerts could never fire
// there.
// With no address configured it blocks on ctx exactly as the worker always has.
func serveWorkerMetrics(ctx context.Context, c *app.Container) error {
	h := c.MetricsRouter()
	addr := c.Config.Telemetry.WorkerMetricsAddr
	if addr == "" || h == nil {
		<-ctx.Done()
		return nil
	}
	cfg := c.Config.HTTP
	cfg.Addr = addr
	c.Logger.Info("worker metrics listening",
		slog.String("addr", addr), slog.String("path", c.Config.Telemetry.MetricsPath))
	return httpx.Serve(ctx, httpx.NewServer(cfg, h), cfg)
}
