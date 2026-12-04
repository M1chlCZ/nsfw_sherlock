# Releasing

Each part of the repository releases on its own tag prefix. Tags are ordinary
annotated Git tags; the prefix decides which workflow reacts.

| Part | Tag | What the tag does |
| --- | --- | --- |
| Server | `v1.6.8` | `release-binaries.yml` and `docker-publish.yml` match `v*`, build the binaries and images, and create the GitHub release. |
| Python SDK | `sdk-python-v0.1.0` | `sdk-python.yml` matches `sdk-python-v*` and publishes to PyPI. |
| TypeScript SDK | `sdk-typescript-v0.1.0` | `sdk-typescript.yml` matches `sdk-typescript-v*` and publishes to npm. |
| Go SDK | `sdk/go/v0.1.0` | No workflow. The Go module proxy reads the tag for the `sdk/go` submodule; the module path is `github.com/M1chlCZ/nsfw_sherlock/sdk/go`. |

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

## Commands

```sh
git tag -a v1.6.8 -m "v1.6.8"
git tag -a sdk-python-v0.1.0 -m "sdk-python-v0.1.0"
git tag -a sdk-typescript-v0.1.0 -m "sdk-typescript-v0.1.0"
git tag -a sdk/go/v0.1.0 -m "sdk/go/v0.1.0"

git push origin v1.6.8
git push origin sdk-python-v0.1.0
git push origin sdk-typescript-v0.1.0
git push origin sdk/go/v0.1.0
```

Check which tags exist:

```sh
git tag --list 'v*'
git tag --list 'sdk*'
```

Check a release:

```sh
gh release view v1.6.8
curl -fsSL https://registry.npmjs.org/nsfw-sherlock
GOPROXY=https://proxy.golang.org go list -m github.com/M1chlCZ/nsfw_sherlock/sdk/go@v0.1.0
```
