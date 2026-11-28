package config

import (
	"strings"
	"testing"
)

// `telemetry.worker_metrics_addr` is read once, by `oto worker`, and a value it
// cannot listen on would only surface as a worker that exits at boot. So the
// shapes are settled here: empty (listen on nothing), or a host:port.

func TestWorkerMetricsAddrIsOffByDefault(t *testing.T) {
	t.Parallel()
	if got := Default().Telemetry.WorkerMetricsAddr; got != "" {
		t.Fatalf("a worker must listen on nothing unless asked to; the default is %q", got)
	}
}

func TestWorkerMetricsAddrMustBeAHostPort(t *testing.T) {
	t.Parallel()

	for _, ok := range []string{"", ":9090", "0.0.0.0:9090", "localhost:9090"} {
		cfg := Default()
		cfg.Telemetry.WorkerMetricsAddr = ok
		if err := Validate(cfg); err != nil {
			t.Errorf("%q must be accepted: %v", ok, err)
		}
	}
	for _, bad := range []string{"9090", "http://localhost:9090", ":metrics"} {
		cfg := Default()
		cfg.Telemetry.WorkerMetricsAddr = bad
		err := Validate(cfg)
		if err == nil || !strings.Contains(err.Error(), "WorkerMetricsAddr") {
			t.Errorf("%q must be refused naming the field, got %v", bad, err)
		}
	}
}
