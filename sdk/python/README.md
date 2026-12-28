# nsfw-sherlock (Python)

A thin, typed Python client for a self-hosted
[NSFW Sherlock](https://github.com/M1chlCZ/nsfw_sherlock) server. The client
does not bundle a model or run inference; start the server first.

## Install

```sh
pip install nsfw-sherlock
```

## Quick start

```python
from nsfw_sherlock import Client

with Client("http://localhost:4000", api_key="optional-key") as client:
    result = client.check("https://example.com/upload.jpg")
    print(result.nsfw_pic)
```

`str` inputs are URLs. Pass a `Path` for a local file and `bytes` for an
in-memory image:

```python
from pathlib import Path
from nsfw_sherlock import Client

with Client() as client:
    analysis = client.analyze(Path("photo.jpg"), policy="strict")
    print(analysis.verdict, analysis.nsfw, analysis.policy)
    for reason in analysis.reasons:
        print(reason.rule, reason.label, reason.score, reason.threshold)

    evidence = client.annotate(Path("photo.jpg"), max_width=1280)
    Path("evidence.png").write_bytes(evidence)

    redacted = client.censor(Path("photo.jpg"), mode="blur", scope="auto")
    Path("evidence-redacted.png").write_bytes(redacted)
```

## Methods

| Method | API |
| --- | --- |
| `check(source, ...)` | `POST /pic/check` |
| `labels(source, ...)` | `POST /pic/labels` |
| `analyze(source, ...)` | `POST /pic/analyze` |
| `annotate(source, ..., max_width=1280, image_format="png")` | `POST /pic/annotate`, returns bytes |
| `censor(source, ..., mode="blur", scope="auto")` | `POST /pic/censor`, returns bytes |
| `batch(sources, ...)` | `POST /pic/batch` |
| `batch_multipart(sources, ...)` | Multipart `POST /pic/batch` for local images |
| `upload(data, ...)` | `POST /pic/upload` |
| `video_check(path, ...)` | `POST /video/check`, returns `VideoResult` |
| `submit_batch(...)`, `submit_video(...)` | `POST /jobs` |
| `get_job(id)`, `list_jobs(...)`, `cancel_job(id)` | job endpoints |
| `wait_job(id, timeout=30.0, poll_interval=0.1)` | Poll `GET /jobs/{id}` until it finishes |
| `openapi()` | `GET /openapi.json` |

All image methods accept `sensitivity` (0.1 to 10) and `policy` (for example
`strict`, `balanced`, `lenient`, or a policy configured on the server).
`batch` and `batch_multipart` return `CheckResult` or `ErrorResult` per image.
`video_check` reads a local video file. `wait_job` returns the terminal `Job`
and raises `NSFWSherlockError` when the timeout expires. Job waits use polling; the
client does not parse server-sent events. Errors raise
`NSFWSherlockError`; a 429 raises `RateLimitError`. The client retries 429 and
5xx responses up to `retries` times and honours `Retry-After`.

## License

The SDK is MIT licensed, independent of the AGPL-3.0 server.
