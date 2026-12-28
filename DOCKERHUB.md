# NSFW Sherlock

[![License: AGPL](https://img.shields.io/badge/license-AGPL-blue.svg)](https://www.gnu.org/licenses/agpl-3.0.html)
[![Docker Hub](https://img.shields.io/docker/v/m1chl/nsfw-sherlock/latest?color=green&label=Docker%20Hub&style=flat)](https://hub.docker.com/repository/docker/m1chl/nsfw-sherlock/general)

An image classification API for NSFW content, with HTTP and gRPC interfaces.

One Go binary uses ONNX Runtime to classify photos and anime, detect explicit regions, explain the verdict, annotate the evidence, and apply per-product policies. Optional Tesseract OCR detects words in images. The same binary scans folders offline and writes an HTML review report.

The full image includes every model and OCR support. `latest-slim` keeps only the balanced models; `latest-commercial` keeps only the MIT-licensed photo and anime models and no region detector. Images support Linux amd64 and arm64. A Helm chart deploys the service to Kubernetes.

## Quick start

Pull and run the CPU image:

```sh
docker pull m1chl/nsfw-sherlock
docker run -e APP_ENV=web -p 4000:4000 m1chl/nsfw-sherlock
```

Check that the service responds:

```sh
curl http://localhost:4000/ping
```

For gRPC, set `APP_ENV=grpc`. The default interface is HTTP.

## API

All image endpoints accept this JSON request:

```json
{"base64":"<base64-encoded image>","filename":"image.jpg"}
```

Send `"url":"https://example.com/image.jpg"` instead of `base64` to fetch a
public image. Private, loopback and link-local targets are rejected unless
`URL_ALLOW_PRIVATE=true`.

Add `"policy":"strict"` (or `balanced`, `lenient`, or a configured policy) to
choose the decision thresholds. `sensitivity` still scales them.

Set `sensitivity` between 0.1 and 10 to change the decision thresholds. Higher values flag more images. The default is 1. The gRPC requests have the same field.

With `API_KEYS`, every image endpoint requires the key in the `X-API-Key` header. `/ping`, `/ready`, `/metrics` and `/openapi.json` stay open.

| HTTP endpoint | Response |
| --- | --- |
| `GET /ping` | Service status |
| `GET /ready` | Readiness probe; reports whether video scanning is available |
| `GET /metrics` | Prometheus metrics |
| `GET /openapi.json` | OpenAPI 3.1 description of this API |
| `POST /pic/check` | `nsfwPic` and `nsfwText` flags |
| `POST /pic/labels` | Probabilities for `drawings`, `hentai`, `neutral`, `porn`, and `sexy` |
| `POST /pic/analyze` | Full analysis, model scores, region detections, reasons, and elapsed time |
| `POST /pic/annotate` | PNG or JPEG with detection boxes, labels and a verdict badge |
| `POST /pic/censor` | PNG or JPEG with the detected regions blurred, pixelated or blacked out |
| `POST /pic/batch` | One `/pic/check` result per image, up to `BATCH_MAX_IMAGES` |
| `POST /pic/upload` | Raw image bytes as the request body; the same body as `/pic/check` |
| `POST /video/check` | Multipart video upload; one analysis per sampled frame and a summary |
| `GET /ready` | Readiness probe; reports whether video scanning is available |
| `POST /jobs` | Start a background batch or video analysis |
| `GET /jobs` | Kept background jobs, newest first, with state counts |
| `GET /jobs/{id}` | Job state and result |
| `GET /jobs/{id}/events` | Server-sent events for a job's state changes |
| `DELETE /jobs/{id}` | Cancel a queued job or a running analysis |

Example response from `/pic/check`:

```json
{"status":"ok","message":"success","nsfwText":false,"nsfwPic":false}
```

Example response from `/pic/analyze`:

```json
{
  "status": "ok",
  "message": "success",
  "verdict": "suggestive",
  "nsfw": 0.94,
  "labels": {"drawings": 0.01, "hentai": 0.02, "neutral": 0.03, "porn": 0.11, "sexy": 0.94},
  "photo": {"model": "photo-freepik", "scores": {"neutral": 0.03, "low": 0.02, "medium": 0.84, "high": 0.11}},
  "anime": {"model": "anime-caformer", "scores": {"safe": 0.97, "r15": 0.02, "r18": 0.01}},
  "detections": [{"label": "FEMALE_BREAST_COVERED", "score": 0.82, "box": {"x": 250, "y": 472, "w": 182, "h": 183}}],
  "nsfwText": false,
  "elapsedMs": 187
}
```

The full analysis includes a `verdict` (`sfw`, `suggestive`, or `explicit`), an `nsfw` score and, for flagged images, a `reasons` array that names each score that crossed its threshold.

`POST /pic/annotate` takes the same request plus `maxWidth` (320..4096) and `format` (`png` or `jpeg`), and returns the annotated image with `X-NSFW-Verdict`, `X-NSFW-Score` and `X-NSFW-Policy` headers. Animated GIFs are sampled across their frames; video scanning covers the whole duration and stops early after an explicit frame.

`POST /pic/censor` takes the same request plus `mode` (`blur`, `pixelate` or `black`), `scope` (`auto`, `detections` or `image`), `strength` (1..100), `padding` (0..50), `maxWidth` and `format`, and returns a redacted image. `scope=auto` censors the detected regions and falls back to the whole frame for an explicit verdict without detections.

The batch endpoint accepts `{"images":[<the request above>, ...]}` and returns one `/pic/check` result per image in `results`. For multipart form data, send one `file` field per image plus an optional `sensitivity` field.

When `CACHE_ENTRIES` is greater than 0, the service stores responses for identical image bytes and returns them again without running the models.

GIF decoding accepts at most 240 frames. When `MAX_IMAGE_PIXELS` is positive,
the cumulative decoded-pixel budget is eight times that value.

Send a video as a multipart `file` field to `/video/check`; the response holds one analysis per sampled frame and a summary. The image endpoints also accept raw bytes at `/pic/upload`. The Docker image includes ffmpeg.

Large batches and videos can run in the background through `/jobs`: submit, poll `GET /jobs/{id}` for the state and result, and cancel with `DELETE /jobs/{id}`. `GET /jobs` lists the kept jobs with state counts, and `GET /jobs/{id}/events` streams the changes with server-sent events. `JOB_WORKERS`, `JOB_MAX_ENTRIES`, and `JOB_TTL_SECONDS` set the worker count, queue size, and result lifetime; the defaults are 2 workers, 64 jobs, and ten minutes. Jobs and results stay in process memory. A restart removes them, and separate replicas do not share job state. Add `callbackUrl` to the job request to receive the result as an HMAC-signed webhook when the job ends; `WEBHOOK_SECRET`, `WEBHOOK_RETRIES`, and `WEBHOOK_TIMEOUT_SECONDS` control signing and delivery. Private, loopback and link-local callback targets are rejected unless `WEBHOOK_ALLOW_PRIVATE=true`. The service checks the address again when it opens the connection.

Every response carries an `X-Request-ID` header. JSON logs repeat it as `requestId`. With `RATE_LIMIT_RPM` set, responses also carry `X-RateLimit-Limit`, `X-RateLimit-Remaining`, and `X-RateLimit-Reset`; a 429 adds `Retry-After`.

Errors use this shape:

```json
{"errorMessage":"...","status":"FAIL","hasError":true}
```

The gRPC service exposes `Detect`, `DetectLabels`, and `Analyze`. Requests
carry the same `policy` field as HTTP, and `Analyze` returns the selected
policy plus the verdict `reasons`. When `API_KEYS` is set, these unary RPCs
require the same key in `x-api-key` metadata. Health checks and server
reflection do not require a key.

The server uses plaintext gRPC. It refuses to start when `RATE_LIMIT_RPM` is
greater than 0. Use a reverse proxy for TLS and rate limiting.
The [service definition](https://github.com/M1chlCZ/nsfw_sherlock/blob/main/proto/nsfw.proto) contains the request and response types.

## SDKs

MIT-licensed clients version independently of the server:

```sh
pip install nsfw-sherlock
npm install nsfw-sherlock
go get github.com/M1chlCZ/nsfw_sherlock/sdk/go
```

SDK 0.2.0 adds synchronous video checks, multipart batches and polling job
waits. Job waits use polling; the clients do not parse server-sent events.

```python
from nsfw_sherlock import Client

with Client("http://localhost:4000") as client:
    print(client.analyze("https://example.com/upload.jpg", policy="strict").verdict)
```

## Scan a folder

The image can analyze a directory without starting the server:

```sh
docker run --rm -v "$PWD/pictures:/pictures" -v "$PWD/report:/report" m1chl/nsfw-sherlock \
  scan /pictures --out /report/nsfw-report.html --jsonl /report/nsfw-report.jsonl
```

The HTML report summarizes the verdicts and embeds annotated previews of the
flagged files. Use `--no-thumbnails` for a report that is safe to share, and
`--fail-on explicit` to make the command exit 1 when a batch is not clean.

## Kubernetes

```sh
helm install nsfw-sherlock deploy/helm/nsfw-sherlock --set 'auth.apiKeys[0]=replace-me'
```

The chart defaults to one replica and no API keys. Jobs, results, cache and rate
limits are process-local. The chart rejects `replicaCount` values other than 1
and `autoscaling.enabled=true` until shared state is available. Set a key before
exposing the service.

## GPU support

### NVIDIA · CUDA

Install an NVIDIA driver compatible with CUDA 13.0 and the NVIDIA Container Toolkit.
CUDA images are tagged with a `-cuda` suffix, for example `v1.8.0-cuda` and `latest-cuda`.

```sh
docker run --gpus all -p 4000:4000 m1chl/nsfw-sherlock:latest-cuda
```

This image supports Linux amd64. It includes ONNX Runtime 1.32.0, CUDA 13, and cuDNN.
`ORT_DEVICE_ID` selects the GPU index, with `0` as the default.

### AMD · ROCm / MIGraphX

Install ROCm and a MIGraphX-enabled ONNX Runtime shared library compatible with ORT API 31.
Set `ORT_PROVIDER=rocm` and point `ORT_LIB` to that library.
Keep the provider libraries beside it and add the ROCm dependencies to the library search path.

The `rocm` value is an alias for `migraphx`. The current Go binding requests ORT API 31; use a compatible library. This project does not publish an AMD image.

### NVIDIA · TensorRT

Use an ONNX Runtime shared library built with the TensorRT execution provider, then set `ORT_PROVIDER=tensorrt`. TensorRT compiles each model for your GPU at the first run. This step is slow.

### Intel · OpenVINO

Use an ONNX Runtime shared library built with the OpenVINO execution provider, then set `ORT_PROVIDER=openvino`. OpenVINO runs on an Intel CPU or GPU.

If the selected provider is unavailable, the service stops at startup. Unsupported operators can still use the CPU.

**The GPU execution providers remain untested on physical hardware.**

## Configuration

| Variable | Default | Purpose |
| --- | --- | --- |
| `APP_ENV` | `web` | HTTP (`web`) or gRPC (`grpc`). `http` is a deprecated alias. |
| `PORT` | `4000` | Service port |
| `NSFW_PROFILE` | `balanced` | Model profile |
| `NSFW_POLICY` | `balanced` | Default decision policy |
| `POLICIES_FILE` | (none) | JSON file with additional policies |
| `ORT_PROVIDER` | `cpu` | `cpu`, `cuda`, `migraphx`, `tensorrt`, or `openvino`. `rocm` aliases `migraphx`. |
| `ORT_DEVICE_ID` | `0` | GPU index |
| `OCR_ENABLED` | `true` | Text detection. Requires a build with OCR support. |
| `API_KEYS` | (none) | Comma-separated keys for the HTTP `X-API-Key` header and gRPC `x-api-key` metadata. Empty disables the check. |
| `RATE_LIMIT_RPM` | `0` | HTTP requests per minute for each key or IP. `0` disables the limit. gRPC refuses to start when this is greater than 0; use a proxy. |
| `URL_ALLOW_PRIVATE` | `false` | Allow image URLs on private and loopback addresses |
| `MODELS_DIR` | `./assets/models` | Model directory |
| `MANIFEST` | `models/manifest.json` | Model manifest |
| `ORT_LIB` | Auto-detected | ONNX Runtime shared library path |
| `BAD_WORDS_FILE` | Auto-detected | OCR word list. Uses an embedded list as a fallback. |
| `MAX_IMAGE_BYTES` | `20971520` (20 MiB) | Maximum image size |
| `MAX_IMAGE_PIXELS` | `50000000` | Maximum decoded pixel count. GIF decoding also has a 240-frame cap and a cumulative budget of eight times this value when it is positive. |
| `SESSION_POOL_SIZE` | `2` | Sessions per model |
| `BATCH_MAX_IMAGES` | `4` | Images per `/pic/batch` request (1..64). Raises the request body limit. |
| `CACHE_ENTRIES` | `0` | Stored responses for identical image bytes. `0` disables the cache. |
| `JOB_WORKERS` | `2` | Background jobs that run at once (1..32) |
| `JOB_MAX_ENTRIES` | `64` | Kept background jobs (1..10000) |
| `JOB_TTL_SECONDS` | `600` | Seconds a finished job stays available (1..86400) |
| `WEBHOOK_SECRET` | (none) | HMAC-SHA256 key for callback signatures. Empty disables signing. |
| `WEBHOOK_TIMEOUT_SECONDS` | `10` | Seconds per callback attempt (1..60) |
| `WEBHOOK_RETRIES` | `3` | Retries after a failed callback attempt (0..10) |
| `WEBHOOK_ALLOW_PRIVATE` | `false` | Allow callbacks on private and loopback addresses |
| `FFMPEG_PATH` | `ffmpeg` | ffmpeg binary used by `/video/check` |
| `FFPROBE_PATH` | `ffprobe` | ffprobe binary used for full-duration sampling |
| `VIDEO_SAMPLE_FPS` | `1` | Frames sampled per second (0.1..30) |
| `VIDEO_MAX_FRAMES` | `24` | Frame cap per video (1..240) |
| `VIDEO_MAX_BYTES` | `67108864` (64 MiB) | Maximum video upload |
| `NSFW_ALLOW_DEGRADED` | `false` | Allow startup after a required model fails to load. |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, or `error` |
| `LOG_FORMAT` | `text` | `text` or `json` |

Docker images supply the model and runtime paths and use JSON logs.

### Model profiles

| Profile | Photo model | Anime model | Region detector |
| --- | --- | --- | --- |
| `balanced` (default) | Freepik EVA02 | CaFormer | NudeNet 320px |
| `max` | Freepik EVA02 | CaFormer | NudeNet 640px |
| `fast` | Freepik EVA02 | MobileNetV3 | NudeNet 320px |
| `compat` | ViT5 with five legacy labels | None | None |
| `commercial` | Freepik EVA02 | CaFormer | None |

## Models and licenses

The code uses AGPL-3.0. Model licenses apply separately.

| Model | License |
| --- | --- |
| [Freepik photo classifier](https://huggingface.co/Freepik/nsfw_image_detector) | MIT |
| [deepghs anime classifiers](https://huggingface.co/deepghs/anime_rating) | MIT |
| [NudeNet region detectors](https://github.com/notAI-tech/NudeNet) | AGPL-3.0 |
| [ViT5 compatibility classifier](https://huggingface.co/giacomoarienti/nsfw-classifier) | CC-BY-NC-ND-4.0 |

Review the model licenses before commercial use.
The `compat` model has non-commercial and no-derivatives restrictions.

Runtime: [onnxruntime_go](https://github.com/yalue/onnxruntime_go).
OCR: [gosseract](https://github.com/otiai10/gosseract) and Tesseract.

Source, issues, and documentation: [github.com/M1chlCZ/nsfw_sherlock](https://github.com/M1chlCZ/nsfw_sherlock).
