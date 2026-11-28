---
title: Releasing oto
---
A release is a git tag. Everything published is derived from it, and nothing
else triggers the pipeline: `.github/workflows/release.yml` has no
`workflow_dispatch`, deliberately, because dispatched from a branch there is no
version for `docker/metadata-action` to derive and the run would publish an
artifact with no name anyone could pin.

There are two commands and one of them is irreversible.

```bash
just release v0.1.0     # local: seven checks, then an annotated tag
git push origin v0.1.0  # publishes — see "What a push publishes"
```

`just release` never pushes. Creating a tag is local and free to undo with
`git tag -d`; pushing one puts an immutable image in a public registry under a
name that is never re-cut. The two are separate so the irreversible half is
typed on purpose.

## Before the tag: what the version number has to agree with

`deploy/helm/oto/Chart.yaml` carries two versions and they are not the same
fact.

| Field | What it means | Must it match the tag? |
|---|---|---|
| `appVersion` | The oto build this chart deploys by default | **Yes**, without the leading `v` |
| `version` | The chart's own version, bumped when templates or defaults change | No — it may move on its own |

`appVersion` is load-bearing rather than descriptive: `_helpers.tpl` falls back
to `.Chart.AppVersion` verbatim when `image.tag` is unset, so it *is* the image
tag a default `helm install` resolves to. That is why the pipeline publishes the
bare `0.1.0` form alongside `v0.1.0`, and why `just release` refuses a tag whose
`appVersion` disagrees: the two drifting apart is an ImagePullBackOff on a fresh
install, which is the failure the whole workflow exists to end.

So bumping the version is an ordinary commit on `main`, reviewed and merged like
any other, and the tag comes afterwards:

```bash
# edit deploy/helm/oto/Chart.yaml — appVersion, and `version` if the chart moved
git switch -c chore/release-0.2.0
git commit -am 'chore(helm): the chart deploys 0.2.0 by default'
gh pr create               # main takes changes only through an approved pull request
# … once it is approved and merged, and ci is green on the merge commit:
git switch main && git pull
just release v0.2.0        # refuses until ci is green on this exact commit
```

## What `just release` checks, and why each one is there

Each check is a failure that is cheap here and expensive after a tag exists. The
pipeline cannot make any of them, because by the time it runs, the name is
already taken.

1. **The tag matches the trigger glob** (`v[0-9]+.[0-9]+.[0-9]+*`). A tag that
   does not match does not fail the pipeline — it publishes *nothing*, silently,
   and the first symptom is an operator pulling a tag that was never there. The
   trailing `*` admits `v0.1.0-rc.1` without a second workflow.
2. **The working tree is clean.** A tag names a commit. Tagging over unstaged
   changes publishes an image built from a tree nobody can check out.
3. **You are on `main`.**
4. **`HEAD` and `origin/main` agree.** Releasing from a commit others do not have
   ships code that never saw a pull request.
5. **The tag does not already exist**, locally or on the remote.
6. **`Chart.yaml`'s `appVersion` equals the tag without its `v`.** See above. A
   mismatched chart `version` is a warning, not a refusal.
7. **`ci` concluded `success` on this exact commit**, via `gh`. This one is not
   optional and it is not belt-and-braces: **the release pipeline runs no tests
   at all.** That is the intended bargain — `ci` triggers on pushes to `main` and
   on pull requests, so re-running its jobs here would double the wall clock to
   re-answer a question already answered. The bargain holds only while something
   confirms the answer was green, and nothing downstream of the tag does.

   It also covers the image. `ci`'s `image` job builds the real Dockerfile for
   `linux/amd64` and `linux/arm64` on every pull request and every push to
   `main`, so a broken cross-compile fails on the pull request that caused it
   rather than after a tag has taken a name that cannot be reused. `just release`
   used to do that build itself, which made cutting a release depend on a local
   Docker daemon; it no longer does.

## What a push publishes

| Tag | From | Notes |
|---|---|---|
| `0.1.0` | `type=semver,pattern={{version}}` | The bare form. **This is what the chart resolves to.** |
| `0.1` | `type=semver,pattern={{major}}.{{minor}}` | The moving minor line. Withheld from a prerelease automatically. |
| `v0.1.0` | `type=ref,event=tag` | So the image tag and the git tag can be named with the same string. |
| `sha-<commit>` | `type=sha,format=long` | Forensics: commit → image, without a release note. |

All under `ghcr.io/treebohotels/oto`, for `linux/amd64` and `linux/arm64`.

The namespace is the repository's owner, because the workflow derives it from
`github.repository`. The repository moved from `thulasi-ram/oto` to
`treebohotels/oto` after v0.2.1, so **0.2.1 and earlier exist only under
`ghcr.io/thulasi-ram/oto`** (and `oci://ghcr.io/thulasi-ram/charts/oto`), and
0.2.2 onward only under `treebohotels`. Nothing was copied across.

**There is no `latest`, on purpose.** `values.yaml` argues in the chart's own
voice that a floating tag makes "which build is this" unanswerable, and
`Chart.yaml` marks the chart `artifacthub.io/prerelease: "true"`. Publishing a
`latest` nobody should use, while telling operators not to use one, is a
contradiction. It can be added at 1.0, when it means something.

The pipeline also writes a signed build-provenance attestation to the registry,
so "which commit produced this digest" is answerable with
`gh attestation verify` rather than by trusting a release note.

### And the chart, as an OCI artifact

```
oci://ghcr.io/treebohotels/charts/oto  --version 0.2.2
```

`deploy/helm/oto` used to be reachable only by cloning this repository, which
made every consumer vendor a copy — and a vendored chart silently stops matching
the image its `appVersion` names. A GitOps consumer cannot read a chart from a
git path at all: `kustomize`'s `helmCharts` accepts an HTTP Helm repo or an
`oci://` reference and nothing else, and Argo CD renders with
`kustomize build --enable-helm`.

The `chart` job runs `needs: image`, so a chart is never published beside an
image that failed to build — that combination installs cleanly and then
ImagePullBackOffs every pod. `--version` and `--app-version` are both derived
from the tag, so the chart version, its `appVersion` and the image tag are the
same string by construction. It packages, **renders the packaged tarball and
asserts the image reference before pushing**, pushes, then pulls the published
artifact back and renders that too. The pre-push assertion is the one that
matters: `helm package` rewrites `appVersion`, so the tarball is bytes `ci`'s
chart gate never saw, and finding a wrong image tag after the push means finding
it once the reference is already public and pinnable.

It deliberately does **not** re-run `deploy/helm/check.sh`. The lint, render and
kubeconform matrix belongs to `ci`, by the same bargain as the test suite, and
packaging can change exactly one fact — which image tag the chart resolves to.

A consumer applying the chart through a GitOps controller rather than `helm
install` also wants `hooks.provider: argocd`, because `helm.sh/hook` is not a
portable ordering primitive: Argo CD maps `pre-install` onto PreSync, which runs
before wave 0 exists, so the migrate Job starts before the ExternalSecret that
was going to materialise its database URL. See the `hooks` block in
`values.yaml`.

### What it asserts before it finishes

Two checks run against the image that was actually published, pulled back by
digest:

- **It knows which build it is.** `oto version` must print
  `oto <tag> (commit <sha>, built …)`. Every artifact this repository produced
  before the pipeline existed answered `oto dev`, because nothing passed the
  three linker stamps the Dockerfile has always declared — making the one
  question `GET /api/v1/version` exists to answer unanswerable.
- **The manifest lists both architectures.** A single-architecture manifest is an
  ImagePullBackOff on half the clusters it was promised to.
- **It carries the web UI.** `oto version` reports `ui: embedded (N files)`, and a
  release refuses an image that says `ui: absent` — or `embedded (1 file)`, which
  is the `web/dist/.gitkeep` placeholder and not a UI. This exists because 0.1.0
  through 0.1.2 shipped no UI at all: `web/dist` is a build output that is not
  committed, nothing embedded it, and `/` answered `404 page not found` for three
  releases while README told operators to create a source in the UI. The
  Dockerfile's node stage is the only thing preventing that, and a build stage is
  exactly what a refactor drops with every test still green.

## Package visibility

**Under the `treebohotels` org, a new package is created private.** v0.2.2 was
the first release after the move, and both packages it created — the image
`oto` and the chart `charts/oto` — answered `403` to an anonymous pull until an
org owner made each one public by hand. Under the previous personal owner the
same packages had inherited the repository's public visibility, so this is a
property of the org's package settings, not of the workflow.

Nothing in the workflow can fix it: the built-in `GITHUB_TOKEN` can push to a
package under the repository's owner but cannot change its visibility, and the
pipeline's own pull-back steps authenticate, so they pass against a private
package. **A release can finish green and still be unpullable by everyone
outside the org.**

Visibility belongs to the package, not to a version, so this is a one-time step
per package. Both are public now and later tags inherit that. It comes back only
when a release creates a package that did not exist before: a renamed image, a
second chart, or another move of the repository.

The fix, for each package separately:

*GitHub → the org's Packages tab → the package → Package settings → Danger Zone
→ Change visibility → Public.*

If Public is not offered, the org forbids public packages and an org owner has
to allow them first under *Organization settings → Packages*. The org-level
setting only permits public packages; it does not change ones that already
exist.

It matters more for the chart than for the image. A Helm consumer can be handed
a registry login and `imagePullSecrets`, but **`kustomize`'s `helmCharts` has no
credential path at all**, so an Argo CD repo-server pulling a private chart gets
`unauthorized` and the `Application` never renders, with nothing useful in the
error.

### Check it anonymously after every release

Your own shell is logged in to `ghcr.io` more often than not, and a logged-in
pull says nothing about visibility. Point Docker and Helm at empty configs:

```bash
export DOCKER_CONFIG="$(mktemp -d)" HELM_REGISTRY_CONFIG="$(mktemp -d)/registry.json"
docker pull ghcr.io/treebohotels/oto:0.2.2
helm pull oci://ghcr.io/treebohotels/charts/oto --version 0.2.2
```

Or ask the registry directly, which needs neither tool. A private package
answers `403`, a public one `200`:

```bash
repo=treebohotels/oto   # and again with treebohotels/charts/oto
tok="$(curl -s "https://ghcr.io/token?scope=repository:$repo:pull&service=ghcr.io" \
  | python3 -c 'import sys,json; print(json.load(sys.stdin).get("token",""))')"
curl -s -o /dev/null -w '%{http_code}\n' -H "Authorization: Bearer $tok" \
  -H 'Accept: application/vnd.oci.image.index.v1+json,application/vnd.oci.image.manifest.v1+json' \
  "https://ghcr.io/v2/$repo/manifests/0.2.2"
```

For a genuinely private deployment the answer is `imagePullSecrets`, which the
chart already projects into all four pod specs.

## Verifying a release

What `v0.2.2` published, as the shape to expect:

```
ghcr.io/treebohotels/oto  0.2.2  0.2  v0.2.2  sha-da5f3d45…  (linux/amd64, linux/arm64)
oto v0.2.2 (commit da5f3d454acd6685c094cb52879f12279f96e5aa, built 2026-11-28T19:56:59.092Z, go1.26.11, ui: embedded (106 files))
helm template … → image: ghcr.io/treebohotels/oto:0.2.2
```

The `ui: embedded (N files)` field has been there since v0.1.3, when the UI
started shipping inside the binary; earlier versions print four fields.

The last line is the whole point of the appVersion check: the chart's default,
with no `image.tag` set, resolves to a tag that exists.

```bash
docker pull ghcr.io/treebohotels/oto:0.2.2
docker run --rm ghcr.io/treebohotels/oto:0.2.2 version
docker buildx imagetools inspect ghcr.io/treebohotels/oto:0.2.2
gh attestation verify oci://ghcr.io/treebohotels/oto:0.2.2 --repo treebohotels/oto

helm template oto deploy/helm/oto --set secrets.databaseUrl=postgres://… \
  | grep 'image:'   # resolves to appVersion when image.tag is unset

helm pull oci://ghcr.io/treebohotels/charts/oto --version 0.2.2
helm show chart oci://ghcr.io/treebohotels/charts/oto --version 0.2.2
```

`just release-watch v0.2.2` follows the run and exits non-zero if it failed.

## When a release goes wrong

**A tag is never re-cut.** The concurrency group is deliberately not
`cancel-in-progress`, because cancelling a half-finished multi-architecture push
can leave a manifest list pointing at blobs that never finished uploading — and
there is no later run on the same ref to correct it.

So the answer is always forward. If the pipeline failed before publishing, delete
the tag and cut it again once the cause is fixed:

```bash
git push origin :refs/tags/v0.1.0
git tag -d v0.1.0
```

If it published something wrong, cut the next patch version. Do not delete a tag
whose image somebody may already have pulled: the digest stays valid in their
cluster either way, and removing the tag only makes it harder to work out what
they are running.

## What this process does not do yet

- **No GitHub Release, and no release notes.** The tag is the whole artifact
  today. A `softprops/action-gh-release` step and a `CHANGELOG.md` are the
  obvious next move, and are deliberately absent rather than forgotten — nothing
  currently generates notes worth publishing.
