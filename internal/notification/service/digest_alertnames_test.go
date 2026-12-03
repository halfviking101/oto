package service_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thulasiram/oto/internal/notification/domain"
	"github.com/thulasiram/oto/internal/notification/repository"
)

// alertEpisode is one episode with a full label set, for a policy that selects on more
// than the namespace.
func alertEpisode(alertname, namespace, severity string, at time.Time, n int) repository.DigestCase {
	c := episode(namespace, at, n)
	c.Labels = map[string]string{"alertname": alertname, "namespace": namespace, "severity": severity}
	return c
}

// TestADigestStoresWhatItCountedByAlertName — ADR 0057: the digest row carries the
// Cases it counted, tallied by alert name, computed from the SAME matched set as the
// count — so an episode the policy did not select is in neither, and the listed counts
// add up to `digest_count`.
func TestADigestStoresWhatItCountedByAlertName(t *testing.T) {
	t.Parallel()

	at := newestClosed.Add(time.Minute)
	rows := []repository.DigestCase{
		alertEpisode("KubePodCrashLooping", "payments", "warning", at, 0),
		alertEpisode("KubePodCrashLooping", "web", "warning", at, 1),
		alertEpisode("KubePodCrashLooping", "payments", "warning", at, 2),
		alertEpisode("KubeJobFailed", "batch", "warning", at, 3),
		alertEpisode("NodeClockSkew", "", "warning", at, 4),
		// Not selected by `severity="warning"`: in neither the count nor the list.
		alertEpisode("KubePodCrashLooping", "payments", "critical", at, 5),
		alertEpisode("TargetDown", "monitoring", "critical", at, 6),
	}
	reads := &digestReads{coveredTo: coveredThrough1330, cases: sameEvery(rows...)}
	p := tickPolicy(10*time.Minute, 1,
		domain.Matcher{Name: "severity", Op: domain.OpEqual, Value: "warning"})
	rig := newDigestRig(t, tickNow, p, reads, &digestNotifications{})

	sent, err := rig.svc.SweepOrg(t.Context(), rig.scope)
	require.NoError(t, err)
	require.Equal(t, 1, sent)
	require.Len(t, rig.notifs.inserted, 1)
	n := rig.notifs.inserted[0]

	require.NotNil(t, n.DigestCount)
	require.NotNil(t, n.DigestAlertnames, "a digest sent at or after 00112 stores its tally")
	assert.Equal(t, 5, *n.DigestCount)
	assert.Equal(t, domain.DigestAlertnames{Top: []domain.DigestAlertname{
		{Alertname: "KubePodCrashLooping", Cases: 3, Namespaces: []string{"payments", "web"}},
		{Alertname: "KubeJobFailed", Cases: 1, Namespaces: []string{"batch"}},
		{Alertname: "NodeClockSkew", Cases: 1},
	}}, *n.DigestAlertnames)
}
