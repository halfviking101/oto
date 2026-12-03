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

// TestADigestsAlertNameTallyRoundTripsThroughItsRow — migration 00112, ADR 0057: the tally
// a digest is sent with is the tally every later read of the row returns, field for field,
// and a digest sent without one (a row older than 00112) reads back as nil, not as an
// empty list the card would draw a heading for.
func TestADigestsAlertNameTallyRoundTripsThroughItsRow(t *testing.T) {
	t.Parallel()

	h := harness.New(t)
	org := h.Org()
	repo := repository.NewNotificationRepository(h.Pool)

	insert := func(a *domain.DigestAlertnames, window int) domain.Notification {
		t.Helper()
		policyID := uuid.New()
		start := h.Now().UTC().Truncate(5 * time.Minute).Add(time.Duration(window) * 5 * time.Minute)
		from, to, count := start, start.Add(5*time.Minute), 4
		n := domain.Notification{
			ID: uuid.New(), OrgID: org.ID, SubjectKind: domain.SubjectDigest, SubjectID: policyID,
			ConversationKind: domain.ConversationDigest, ConversationID: policyID,
			Reason: domain.ReasonDigest, StateVersion: 1, Status: domain.StatusPending,
			DigestWindowStart: &start, DigestCount: &count,
			DigestCoveredFrom: &from, DigestCoveredTo: &to,
			DigestAlertnames: a, CreatedAt: h.Now().UTC(),
		}
		n.UpdatedAt = n.CreatedAt
		n.IdempotencyKey = domain.IdempotencyKey(org.ID, n.SubjectKind, n.SubjectID, n.Reason, 1, uuid.Nil)
		stored, created, err := repo.Insert(h.Ctx, org.Scope, n)
		require.NoError(t, err)
		require.True(t, created)
		got, err := repo.GetByIdempotencyKey(h.Ctx, org.Scope, n.IdempotencyKey)
		require.NoError(t, err)
		require.Equal(t, stored.DigestAlertnames, got.DigestAlertnames,
			"Insert's RETURNING and a later read disagree about the tally")
		return got
	}

	tally := &domain.DigestAlertnames{
		Top: []domain.DigestAlertname{
			{Alertname: "KubePodCrashLooping", Cases: 2, Namespaces: []string{"payments", "web"}, RestNamespaces: 1},
			{Alertname: "NodeClockSkew", Cases: 1},
		},
		Rest: 1, RestCases: 1,
	}
	got := insert(tally, 0)
	require.NotNil(t, got.DigestAlertnames)
	require.Equal(t, *tally, *got.DigestAlertnames)

	require.Nil(t, insert(nil, 1).DigestAlertnames,
		"a digest sent without a tally reads back as nil")
}
