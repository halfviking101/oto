package app

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thulasiram/oto/internal/platform/config"
	"github.com/thulasiram/oto/internal/platform/db"
	"github.com/thulasiram/oto/internal/platform/telemetry"
	"github.com/thulasiram/oto/test/harness"
)

// `oto_delivery_dead_total` starts every series at zero, so a process that
// delivers nothing must not register it: an API-only scrape would see it flat
// at zero, which looks healthy and never fires. Where deliveries are worked —
// `oto worker` and the single-process `oto` — it is there from boot.
func TestOnlyADeliveringProcessExportsDeadDeliveries(t *testing.T) {
	t.Parallel()
	h := harness.New(t)

	deadSeries := func(runWorkers bool) int {
		cfg := config.Default()
		cfg.DB.URL = h.DSN
		tel, err := telemetry.Setup(t.Context(), cfg)
		require.NoError(t, err)
		pools, err := db.Open(t.Context(), cfg.DB)
		require.NoError(t, err)
		c, err := New(t.Context(), Options{
			Config: cfg, Telemetry: tel, Pools: pools, RunWorkers: runWorkers, Logger: quietLogger(),
		})
		require.NoError(t, err)
		t.Cleanup(func() { _ = c.Close(context.Background()) })

		families, err := tel.Registry.Gather()
		require.NoError(t, err)
		for _, f := range families {
			if f.GetName() == "oto_delivery_dead_total" {
				return len(f.GetMetric())
			}
		}
		return 0
	}

	require.Zero(t, deadSeries(false), "an API-only process runs no deliveries")
	require.Equal(t, 10, deadSeries(true), "2 providers x 5 error classes, all at zero")
}
