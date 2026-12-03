-- ADR 0057: A DIGEST NAMES THE ALERTS IT COUNTED. A digest card said how many Cases opened in its
-- span and named none of them, so a reader learned that 59 things happened and had to go and find
-- out which. `notifications.digest_alertnames` is that digest's Cases tallied by `alertname`: the
-- fifteen names with the most Cases, each with its count and up to five namespaces, and how many
-- names and Cases the list leaves out.
--
-- ⭐ COPIED WHEN THE DIGEST IS SENT, FOR `digest_finding`'S REASON (00102). A digest reads nothing
-- at claim time (`notification/service.ViewService.digest`), so a retried delivery renders the same
-- list, and a Case reaped after the send cannot shrink what a posted digest said it covered. The
-- tally is computed from the rows the count was taken from, in the same transaction, so the list
-- and `digest_count` always describe one set.
--
-- ⛔ NULL ON EVERY DIGEST WRITTEN BEFORE THIS MIGRATION, AND IT STAYS NULL. Rebuilding it would read
-- `alert_cases` now, and a reaped Case or a re-labelled alert would make the list disagree with the
-- count the row already asserts. The card draws such a digest exactly as before.
--
-- EXPAND/CONTRACT (CONTEXT.md §6). One nullable column release N-1 never reads or writes.

-- +goose Up

ALTER TABLE notifications ADD COLUMN digest_alertnames JSONB;

ALTER TABLE notifications ADD CONSTRAINT notifications_digest_alertnames_ck CHECK (
  digest_alertnames IS NULL OR (subject_kind = 'digest' AND jsonb_typeof(digest_alertnames) = 'object')
);

-- +goose StatementBegin
COMMENT ON COLUMN notifications.digest_alertnames IS
  'ADR 0057 (00112): this digest''s Cases tallied by alertname, COPIED when the digest was sent — {"top": [{"alertname", "cases", "namespaces", "more_namespaces"}], "more", "more_cases"}, at most 15 names by cases descending, at most 5 namespaces each. NULL on a digest written before 00112 and on every other subject. A digest is never amended, so the list is never recomputed.';
-- +goose StatementEnd

-- +goose Down

-- The tallies go with the column. Every digest that carried one is still a valid digest without
-- it — the count and the span are what the release below renders.
ALTER TABLE notifications DROP CONSTRAINT notifications_digest_alertnames_ck;
ALTER TABLE notifications DROP COLUMN digest_alertnames;
