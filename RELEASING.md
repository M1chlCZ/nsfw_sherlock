# Releasing

Each part of the repository releases on its own tag prefix. Tags are ordinary
annotated Git tags; the prefix decides which workflow reacts.

| Part | Tag | What the tag does |
| --- | --- | --- |
| Server | `v1.8.0` | `release-binaries.yml` and `docker-publish.yml` match `v*`, build the binaries and images, and create the GitHub release. |
| Python SDK | `sdk-python-v0.2.0` | `sdk-python.yml` matches `sdk-python-v*` and publishes to PyPI. |
| TypeScript SDK | `sdk-typescript-v0.2.0` | `sdk-typescript.yml` matches `sdk-typescript-v*` and publishes to npm. |
| Go SDK | `sdk/go/v0.2.0` | No workflow. The Go module proxy reads the tag for the `sdk/go` submodule; the module path is `github.com/M1chlCZ/nsfw_sherlock/sdk/go`. |

## Rules

- A tag releases only its own part. The server tag does not bump an SDK, and
  an SDK tag does not rebuild the server.
- The server tag is `vX.Y.Z`; the workflows match `v*`, so SDK tags never start
  a server build.
- SDK versions are independent of the server version.
- The Go tag must be `sdk/go/vX.Y.Z`; `sdk/vX.Y.Z` does not resolve the
  submodule.
- The first npm publish is manual with a one-time password. After it, the
  workflow publishes later tags through npm trusted publishing and skips the
  publish step when the version already exists.
- The first PyPI upload is manual; later tags publish through the `pypi`
  environment once the trusted publisher is configured.

## Before tagging

The root `VERSION` file is the canonical server version. Set it to `X.Y.Z`,
update the OpenAPI, Postman, Helm and documentation metadata, then run:

```sh
python3 scripts/check-version.py
go test -mod=readonly ./... -count=1
```

The server and Docker workflows compare a `vX.Y.Z` tag with `VERSION` and stop
on a mismatch. The Python and TypeScript workflows compare their SDK tags with
`pyproject.toml` and `package.json`. Check the Go SDK tag against its intended
module version before pushing it.

## v1.8.0 upgrade notes

- Helm chart 0.3.0 defaults to one replica. It rejects multiple replicas and
  autoscaling while jobs, results, cache and rate limits remain process-local.
- Jobs and results stay in memory and disappear when the process restarts.
- gRPC NSFW unary RPCs accept `x-api-key` metadata when `API_KEYS` is set.
  Health checks and reflection stay open. gRPC remains plaintext, and
  `RATE_LIMIT_RPM` greater than 0 prevents startup; use a proxy for TLS and
  rate limiting.
- GIF decoding accepts at most 240 frames. Its cumulative decoded-pixel budget
  is eight times `MAX_IMAGE_PIXELS` when that limit is positive.
- SDK 0.2.0 adds synchronous video checks, multipart batches and polling job
  waits. It does not add client parsers for server-sent events.

## Commands

```sh
git tag -a v1.8.0 -m "v1.8.0"
git tag -a sdk-python-v0.2.0 -m "sdk-python-v0.2.0"
git tag -a sdk-typescript-v0.2.0 -m "sdk-typescript-v0.2.0"
git tag -a sdk/go/v0.2.0 -m "sdk/go/v0.2.0"

git push origin v1.8.0
git push origin sdk-python-v0.2.0
git push origin sdk-typescript-v0.2.0
git push origin sdk/go/v0.2.0
```

Check which tags exist:

```sh
git tag --list 'v*'
git tag --list 'sdk*'
```

Check a release:

```sh
gh release view v1.8.0
curl -fsSL https://registry.npmjs.org/nsfw-sherlock
GOPROXY=https://proxy.golang.org go list -m github.com/M1chlCZ/nsfw_sherlock/sdk/go@v0.2.0
```
