---
title: oto_delivery_dead_total
---
|  |  |
|---|---|
| Type | counter |
| Labels | `provider` — `slack`, `webhook` · `class` — `retryable`, `rate_limited`, `permanent`, `config_invalid`, `auth_expired` |
| Registered in | `internal/notification/service/metrics.go`, in the **worker** process's registry only (`oto worker`, or the single-process `oto`); incremented in `internal/notification/service/dispatch.go`. In a split deployment (`oto api` + `oto worker`) the series is scrapeable only once the worker serves its own metrics endpoint |
| Alertable | **YES.** Every increment is a notification that reached nobody |
| Rule | `OtoDeliveryDead` in `deploy/prometheus/oto-rules.yaml` |

## What it counts

Deliveries that reached `status='dead'` and will not be retried: a terminal provider error
(`auth_expired` such as `invalid_auth`, `config_invalid`, or `permanent`), a thread a terminal error
killed and nothing can revive (`token_revoked`, `channel_not_found`, `is_archived`,
`not_in_channel`, counted as `permanent`), or a spent retry budget (12 attempts for `retryable`, 20
for `rate_limited`). A render failure is counted here too, beside
[`oto_render_invalid_total`](/oto/runbooks/oto_render_invalid_total/).

## ⚠️ Why `oto_jobs_dead_total` does not cover this

The death is recorded inside the `deliver.dispatch` job, which then reports **success**: it was asked
to resolve a delivery and it did. River's dead-letter is never reached, so
[`oto_jobs_dead_total`](/oto/runbooks/oto_jobs_dead_total/) stays flat and the worker logs `jobs: job succeeded`.

## What to check

The WARN record beside each increment carries ids and codes, never the token or the message:

```
msg="notification: a delivery is dead and will not be retried"
org_id= delivery_id= notification_id= thread_id= channel_id= provider= channel_health=
error_class= provider_code= attempts=
```

`provider_code` is the provider's own error string and is the fastest route to the cause.
`GET /api/v1/deliveries/{id}` serves the stored error.

## What to do

- **`auth_expired`**: the credential is revoked or the account is inactive. Re-issue the token.
- **`permanent`** with `not_in_channel` / `channel_not_found` / `is_archived`: invite the bot back,
  or point the channel at a conversation that exists.
- **`permanent`** with `token_revoked` / `account_inactive`: re-issue the token.
- **`config_invalid`**: if `oto_render_invalid_total` moved too it is an oto bug; otherwise check the
  channel's configuration.
- **`retryable`** / **`rate_limited`**: the destination failed for the whole retry budget. See
  [`oto_jobs_failed_total`](/oto/runbooks/oto_jobs_failed_total/) for the attempts before it.
- Once the cause is fixed, `POST /api/v1/deliveries/{id}/retry` re-sends the delivery.
