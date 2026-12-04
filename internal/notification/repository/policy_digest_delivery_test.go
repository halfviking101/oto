package repository_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thulasiram/oto/internal/notification/domain"
	"github.com/thulasiram/oto/internal/notification/repository"
	"github.com/thulasiram/oto/internal/platform/id"
)

// Migration 00113, ADR 0058: `notification_policies.digest_delivery` against a real
// Postgres — the default every existing row takes, the round trip through the repository,
// the CHECK that holds the vocabulary when a writer bypasses the domain, and the reading
// of a row release N-1 left with `new_message` and no window.

// digestDraft is a policy that digests every six hours, the shape Treebo runs.
func digestDraft(channel uuid.UUID, delivery *domain.DigestDelivery) domain.PolicyDraft {
	window := 6 * time.Hour
	return domain.PolicyDraft{
		Name:           "warnings-digest-" + uuid.NewString()[:8],
		Reasons:        []domain.Reason{domain.ReasonDigest},
		ChannelIDs:     []uuid.UUID{channel},
		DigestWindow:   &window,
		DigestDelivery: delivery,
	}
}

// TestADigestDeliveryRoundTripsThroughThePolicyRow — a draft that names no delivery is
// stored as the column default, and an edit to `new_message` and back is read back as
// written.
func TestADigestDeliveryRoundTripsThroughThePolicyRow(t *testing.T) {
	t.Parallel()

	fx := newFixture(t)
	repo := repository.NewConfigRepository(fx.h.Pool, fx.h.Clock)

	created, err := repo.CreatePolicy(fx.h.Ctx, fx.scope, digestDraft(fx.channel, nil))
	require.NoError(t, err)
	require.Equal(t, domain.DigestThreadReply, created.Digest.Delivery,
		"a policy that asked for nothing must reply in one thread, as every policy before 00113 did")

	asked := domain.DigestNewMessage
	edited, err := repo.UpdatePolicy(fx.h.Ctx, fx.scope, created.ID, domain.PolicyPatch{DigestDelivery: &asked})
	require.NoError(t, err)
	require.Equal(t, domain.DigestNewMessage, edited.Digest.Delivery)

	name := "renamed-" + uuid.NewString()[:8]
	renamed, err := repo.UpdatePolicy(fx.h.Ctx, fx.scope, created.ID, domain.PolicyPatch{Name: &name})
	require.NoError(t, err)
	require.Equal(t, domain.DigestNewMessage, renamed.Digest.Delivery,
		"an edit that did not name the delivery changed it")

	back := domain.DigestThreadReply
	reverted, err := repo.UpdatePolicy(fx.h.Ctx, fx.scope, created.ID, domain.PolicyPatch{DigestDelivery: &back})
	require.NoError(t, err)
	require.Equal(t, domain.DigestThreadReply, reverted.Digest.Delivery)

	direct, err := repo.CreatePolicy(fx.h.Ctx, fx.scope, digestDraft(fx.channel, &asked))
	require.NoError(t, err)
	require.Equal(t, domain.DigestNewMessage, direct.Digest.Delivery, "a draft's delivery was not stored")
}

// TestTheDigestDeliveryCheckHoldsTheVocabulary — `policies_digest_delivery_ck` is the
// backstop for a writer that does not pass through `Policy.Validate`, and the column
// default is what a row written without the column (release N-1, the demo seed) gets.
func TestTheDigestDeliveryCheckHoldsTheVocabulary(t *testing.T) {
	t.Parallel()

	fx := newFixture(t)
	insert := func(delivery string) error {
		t.Helper()
		_, err := fx.h.Pool.Exec(fx.h.Ctx,
			`INSERT INTO notification_policies (id, org_id, name, reasons, channel_ids,
			     digest_window_s, digest_delivery, created_at, updated_at)
			 VALUES ($1, $2, $3, ARRAY['digest'], ARRAY[$4::uuid], 21600, $5, $6, $6)`,
			id.New(), fx.scope.OrgID(), "p-"+uuid.NewString()[:8], fx.channel, delivery, fx.h.Now())
		return err
	}
	require.NoError(t, insert("thread_reply"))
	require.NoError(t, insert("new_message"))
	refusedBy(t, insert("broadcast_reply"), "policies_digest_delivery_ck")
	refusedBy(t, insert(""), "policies_digest_delivery_ck")

	require.NoError(t, insertPolicy(t, fx, []string{"fired"}))
	var unset int
	require.NoError(t, fx.h.Pool.QueryRow(fx.h.Ctx,
		`SELECT count(*) FROM notification_policies
		  WHERE org_id = $1 AND digest_delivery <> 'thread_reply' AND digest_window_s IS NULL`,
		fx.scope.OrgID()).Scan(&unset))
	require.Zero(t, unset, "a row written without the column did not take the thread_reply default")
}

// TestAPolicyWithNoWindowReadsBackAsThreadReply — release N-1 cannot see the column, so its
// PATCH that turns a digest off leaves `new_message` on a row with no window. That row must
// read back as `thread_reply`: read literally it would fail validation on every later edit
// that did not name the field, and the policy could not even be renamed.
func TestAPolicyWithNoWindowReadsBackAsThreadReply(t *testing.T) {
	t.Parallel()

	fx := newFixture(t)
	repo := repository.NewConfigRepository(fx.h.Pool, fx.h.Clock)
	asked := domain.DigestNewMessage
	created, err := repo.CreatePolicy(fx.h.Ctx, fx.scope, digestDraft(fx.channel, &asked))
	require.NoError(t, err)

	// What release N-1's UpdatePolicy writes when an operator turns the digest off.
	fx.h.Exec(`UPDATE notification_policies SET digest_window_s = NULL WHERE id = $1`, created.ID)

	got, err := repo.GetPolicy(fx.h.Ctx, fx.scope, created.ID)
	require.NoError(t, err)
	require.Equal(t, domain.DigestThreadReply, got.Digest.Delivery)
	require.NoError(t, got.Validate(), "a row N-1 left behind is not a valid policy")

	name := "renamed-" + uuid.NewString()[:8]
	patch := domain.PolicyPatch{Name: &name}
	require.NoError(t, patch.ValidateAgainst(got), "the policy N-1 left behind cannot be renamed")
}
