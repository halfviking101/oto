package repository_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thulasiram/oto/internal/notification/domain"
	"github.com/thulasiram/oto/internal/notification/repository"
	"github.com/thulasiram/oto/test/harness"
)

// ⭐⭐ A DIGEST SELECTS WITH THE SAME LABELS THE NOTIFICATION PATH DOES.
//
// The digest read used to hand the fold only ADR 0038's two axes, `alertname` and
// `namespace`, while the notification path evaluated the same policy against the
// alert's FULL label set (`snapshot.go`: `GroupLabels = a.Labels`). So a policy
// matching `severity="warning"` routed warnings one at a time and, given a digest
// window, counted zero of them in every window — with no error, because an empty
// window simply never sends.
//
// ⛔ THIS IS AN INTEGRATION TEST AGAINST A REAL POSTGRES ON PURPOSE. The defect was
// which expression a `SELECT` built, and the service tests hand the fold a fixture
// map, so they could not see it. Here the rows come from `DigestRepository.Cases`
// and the selection is `domain.Policy.Matches` — the same call `foldDigest` makes.
func TestADigestPolicySelectsOnTheAlertsFullLabelSet(t *testing.T) {
	t.Parallel()

	h := harness.New(t)
	org := h.Org()
	cl := h.Cluster(org)
	repo := repository.NewDigestRepository(h.Pool)

	// Each seed is one Alert with one open Case. `alerts.namespace` is written from the
	// label, as ingest promotes it, so the pre-change read (which built its map from
	// that column) would have seen the same namespaces the label set carries.
	seed := func(kv map[string]string) uuid.UUID {
		a := h.AlertWith(org, cl, kv)
		h.Exec(`UPDATE alerts SET namespace = labels->>'namespace' WHERE id = $1`, a.ID)
		return h.Case(a).ID
	}
	diskWarn := seed(map[string]string{
		"alertname": "DiskFilling", "severity": "warning", "namespace": "payments", "pod": "db-0",
	})
	latencyWarn := seed(map[string]string{
		"alertname": "EnvoyHighLatencyP99", "severity": "warning", "namespace": "web",
	})
	// No namespace at all: the label must stay ABSENT, so `namespace != "payments"`
	// holds for it under Alertmanager's missing-label rule.
	clusterWarn := seed(map[string]string{
		"alertname": "NodeClockSkew", "severity": "warning",
	})
	crashCrit := seed(map[string]string{
		"alertname": "PodCrashLooping", "severity": "critical", "namespace": "payments",
	})

	now := h.Now()
	rows, err := repo.Cases(h.Ctx, org.Scope, now.Add(-time.Hour), now.Add(time.Second), 100)
	require.NoError(t, err)
	require.Len(t, rows, 4, "every non-synthetic Case that opened in the span is listed")

	for _, r := range rows {
		if r.ID == clusterWarn {
			require.NotContains(t, r.Labels, "namespace",
				"an alert with no namespace must not gain an empty one")
			require.Equal(t, "warning", r.Labels["severity"])
		}
		if r.ID == diskWarn {
			require.Equal(t, "db-0", r.Labels["pod"], "the labels are the full set, not the axes")
		}
	}

	selected := func(ms ...domain.Matcher) []uuid.UUID {
		p := domain.Policy{Matchers: ms}
		out := []uuid.UUID{}
		for _, r := range rows {
			ok, err := p.Matches(r.Labels)
			require.NoError(t, err)
			if ok {
				out = append(out, r.ID)
			}
		}
		return out
	}

	cases := []struct {
		name     string
		matchers []domain.Matcher
		want     []uuid.UUID
	}{
		{
			// The defect: before, this selected nothing.
			name:     `severity="warning" counts the warnings and ignores the critical`,
			matchers: []domain.Matcher{{Name: "severity", Op: domain.OpEqual, Value: "warning"}},
			want:     []uuid.UUID{diskWarn, latencyWarn, clusterWarn},
		},
		{
			name:     `severity!="warning" (a catch-all's exclusion) leaves only the critical`,
			matchers: []domain.Matcher{{Name: "severity", Op: domain.OpNotEqual, Value: "warning"}},
			want:     []uuid.UUID{crashCrit},
		},
		{
			name: `severity and namespace together intersect`,
			matchers: []domain.Matcher{
				{Name: "severity", Op: domain.OpEqual, Value: "warning"},
				{Name: "namespace", Op: domain.OpEqual, Value: "payments"},
			},
			want: []uuid.UUID{diskWarn},
		},
		// The two axes a digest could already see select exactly what they did before.
		{
			name:     `namespace="payments" is unchanged`,
			matchers: []domain.Matcher{{Name: "namespace", Op: domain.OpEqual, Value: "payments"}},
			want:     []uuid.UUID{diskWarn, crashCrit},
		},
		{
			name:     `namespace!="payments" still holds for an alert with no namespace`,
			matchers: []domain.Matcher{{Name: "namespace", Op: domain.OpNotEqual, Value: "payments"}},
			want:     []uuid.UUID{latencyWarn, clusterWarn},
		},
		{
			name:     `alertname=~ is unchanged`,
			matchers: []domain.Matcher{{Name: "alertname", Op: domain.OpMatch, Value: "Disk.*|PodCrash.*"}},
			want:     []uuid.UUID{diskWarn, crashCrit},
		},
		{
			name: `no matchers digests the whole tenant`,
			want: []uuid.UUID{diskWarn, latencyWarn, clusterWarn, crashCrit},
		},
	}
	for _, tc := range cases {
		require.ElementsMatch(t, tc.want, selected(tc.matchers...), tc.name)
	}
}
