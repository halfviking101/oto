package service_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	chdomain "github.com/thulasiram/oto/internal/channels/domain"
	"github.com/thulasiram/oto/internal/notification/domain"
	"github.com/thulasiram/oto/internal/notification/service"
)

// A delivery that dies is recorded inside a job that then reports success, so
// until `oto_delivery_dead_total` and its WARN line existed, a revoked token left
// no trace but `jobs: job succeeded`.

const deadMsg = "notification: a delivery is dead"

// deadLines decodes the dispatcher's JSON records and keeps the death lines.
func deadLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var rec map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &rec))
		if msg, _ := rec["msg"].(string); strings.HasPrefix(msg, deadMsg) {
			out = append(out, rec)
		}
	}
	return out
}

func deadRig(t *testing.T) (dispatchRig, *target, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	tgt := &target{caps: chdomain.Capability(domain.CapThreading | domain.CapAmend)}
	h := newDispatchRig(t, tgt, func(c *service.DispatchConfig) {
		c.Logger = slog.New(slog.NewJSONHandler(&buf, nil))
	})
	return h, tgt, &buf
}

func TestADeadTokenIsCountedAndLoggedOnce(t *testing.T) {
	t.Parallel()
	h, tgt, logs := deadRig(t)
	ctx := t.Context()

	tgt.deliverErr = &chdomain.Error{Class: chdomain.ClassAuthExpired, Provider: "webhook", Code: "invalid_auth"}
	rows := h.rowsFor(t, h.evaluate(t, domain.ReasonFired, 1))
	require.Len(t, rows, 1)
	require.NoError(t, h.dispatcher.Dispatch(ctx, h.fx.scope, rows[0].ID), "the job resolves the delivery and succeeds")
	// A redelivered job finds the row already resolved and must not count it again.
	require.NoError(t, h.dispatcher.Dispatch(ctx, h.fx.scope, rows[0].ID))

	dead, err := h.deliveries.Get(ctx, h.fx.scope, rows[0].ID)
	require.NoError(t, err)
	require.Equal(t, domain.DeliveryDead, dead.Status)
	require.Equal(t, 1.0, counterValue(t, h.metrics.DeliveryDead.WithLabelValues("webhook", "auth_expired")))

	lines := deadLines(t, logs)
	require.Len(t, lines, 1)
	rec := lines[0]
	require.Equal(t, "WARN", rec["level"])
	require.Equal(t, rows[0].ID.String(), rec["delivery_id"])
	require.Equal(t, h.fx.channel.ID.String(), rec["channel_id"])
	require.Equal(t, "webhook", rec["provider"])
	require.Equal(t, "auth_expired", rec["error_class"])
	require.Equal(t, "invalid_auth", rec["provider_code"])
	require.Equal(t, "auth_failed", rec["channel_health"])
	for _, k := range []string{"error", "message", "payload", "rendered", "token"} {
		require.NotContains(t, rec, k, "the stored error text and the message stay on the row")
	}
}

func TestASuccessfulSendCountsAndLogsNoDeath(t *testing.T) {
	t.Parallel()
	h, _, logs := deadRig(t)

	rows := h.rowsFor(t, h.evaluate(t, domain.ReasonFired, 1))
	require.Len(t, rows, 1)
	require.NoError(t, h.dispatcher.Dispatch(t.Context(), h.fx.scope, rows[0].ID))

	sent, err := h.deliveries.Get(t.Context(), h.fx.scope, rows[0].ID)
	require.NoError(t, err)
	require.Equal(t, domain.DeliverySent, sent.Status)
	for _, class := range []string{"retryable", "rate_limited", "permanent", "config_invalid", "auth_expired"} {
		require.Zero(t, counterValue(t, h.metrics.DeliveryDead.WithLabelValues("webhook", class)), class)
	}
	require.Empty(t, deadLines(t, logs))
}
