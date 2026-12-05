# Contributing to NSFW Sherlock

Contributions are welcome — bug reports, fixes, documentation, SDK improvements,
Helm chart updates, and new features.

## Before you start

- Check open issues and pull requests first so work is not duplicated.
- For larger changes (new endpoints, policy schema changes, or new models), open
  an issue first to align on the approach.
- Keep pull requests focused on one change. Avoid combining unrelated refactors,
  dependency bumps, and feature work in the same PR.
- Automated dependency updates are managed by Dependabot (see
  `.github/dependabot.yml`); please avoid bundling existing Dependabot PRs unless
  you are fixing a build or security break.

## Repository layout

| Path | Contents |
| --- | --- |
| `engine/` | ONNX Runtime engine, preprocessing, model manifest, policies and verdict logic |
| `web/` | HTTP API (Fiber), auth, rate limiting, cache, async jobs, webhooks, metrics and `openapi.json` |
| `grpcServer/`, `proto/`, `grpcModels/` | gRPC service, `.proto` definitions and generated stubs |
| `scanner/` | Offline `scan` CLI and self-contained HTML / JSONL report generation |
| `textcheck/` | Optional Tesseract OCR and bad-word filtering (`-tags ocr`) |
| `internal/` | Shared helpers (annotation renderer, video frame extraction, SSRF URL guard, OCR guard) |
| `deploy/helm/nsfw-sherlock/` | Kubernetes Helm chart |
| `sdk/python/`, `sdk/typescript/`, `sdk/go/` | Client SDKs for the HTTP API |
| `models/`, `scripts/` | Model manifest, SHA-256 download script, export and parity helpers |

## Local setup

Requirements: Go 1.27, a C compiler (`CGO_ENABLED=1`), Python 3, and `curl`.
Video tests use `ffmpeg` and `ffprobe`; OCR tests require Tesseract and Leptonica
development headers plus the English `tessdata` package.

Download the ONNX Runtime library and models when running the binary or parity
tests locally:

```sh
scripts/fetch-models.sh --ort-only
scripts/fetch-models.sh
```

## Checks to run before opening a PR

Run the checks relevant to the areas you changed. CI enforces all of them on
pull requests (see `.github/workflows/ci.yml`):

### Server (Go)

```sh
go vet ./...
go test ./... -count=1 -race
golangci-lint run
```

If Tesseract is installed locally, also run the OCR checks:

```sh
go test -tags ocr ./... -count=1 -race
golangci-lint run --build-tags ocr
```

If you changed `engine/` or `models/manifest.json`, run the model parity tests
against the downloaded runtime and models:

```sh
PARITY_REQUIRE=1 go test ./engine -run TestParity
```

### API schemas and protobufs

- If you change HTTP routes, request payloads, or response shapes, update
  `web/openapi.json` and keep `web/openapi_test.go` passing.
- If you edit `proto/nsfw.proto`, regenerate `grpcModels/` with `make proto`.

### SDKs

Python (`sdk/python`):

```sh
pip install -e "./sdk/python[dev]"
ruff check sdk/python
ruff format --check sdk/python
pytest sdk/python
```

TypeScript (`sdk/typescript`):

```sh
cd sdk/typescript
npm ci
npm run typecheck
npm test
npm run build
```

Go (`sdk/go`):

```sh
cd sdk/go
go vet ./...
go test ./... -count=1 -race
```

### Helm chart

```sh
helm lint deploy/helm/nsfw-sherlock
helm template nsfw-sherlock deploy/helm/nsfw-sherlock >/dev/null
```

## Conventions

- **Workflows:** Pin every GitHub Action to a full 40-character commit SHA with
  the version tag in a trailing comment (for example,
  `actions/checkout@<sha> # v4`).
- **Models:** Never commit `.onnx` weights or shared libraries to Git. Any new
  or updated model in `models/manifest.json` must include its upstream license,
  source repository, and pinned SHA-256 digest.
- **Security:** Keep SSRF protections (`internal/netguard`), input size/pixel
  limits, and webhook signature verification intact. Report security
  vulnerabilities privately rather than in a public issue.
- **Tests:** Add or update unit tests alongside every bug fix or behavior change.

## Licensing

By contributing to this repository, you agree that your contributions will be
licensed under the license of the area you modify:

- The core server and repository files are licensed under **AGPL-3.0**
  (`LICENCE`).
- The client SDKs under `sdk/python`, `sdk/typescript`, and `sdk/go` are
  licensed under **MIT** (see each SDK's `LICENSE` file).
- Model licenses apply separately and are documented in `Readme.md`.
