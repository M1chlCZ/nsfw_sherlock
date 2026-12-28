"""Client tests against an in-memory HTTP transport."""

from __future__ import annotations

import json
from pathlib import Path

import httpx
import pytest

from nsfw_sherlock import Client, ErrorResult, NSFWSherlockError, RateLimitError


def make_client(handler, **kwargs) -> Client:
    return Client("http://test", transport=httpx.MockTransport(handler), **kwargs)


def test_check_sends_a_url_and_the_api_key() -> None:
    seen: dict[str, object] = {}

    def handler(request: httpx.Request) -> httpx.Response:
        seen["method"] = request.method
        seen["path"] = request.url.path
        seen["key"] = request.headers.get("X-API-Key")
        seen["body"] = json.loads(request.content)
        return httpx.Response(
            200,
            json={"status": "ok", "message": "success", "nsfwPic": True, "nsfwText": False},
        )

    with make_client(handler, api_key="secret") as client:
        result = client.check("https://example.com/a.jpg", sensitivity=1.5, policy="strict")

    assert result.nsfw_pic is True and result.nsfw_text is False
    assert seen == {
        "method": "POST",
        "path": "/pic/check",
        "key": "secret",
        "body": {
            "url": "https://example.com/a.jpg",
            "sensitivity": 1.5,
            "policy": "strict",
        },
    }


def test_analyze_parses_reasons_and_labels(tmp_path: Path) -> None:
    image = tmp_path / "photo.jpg"
    image.write_bytes(b"image-bytes")
    seen: dict[str, object] = {}

    def handler(request: httpx.Request) -> httpx.Response:
        seen["body"] = json.loads(request.content)
        return httpx.Response(
            200,
            json={
                "status": "ok",
                "message": "success",
                "verdict": "explicit",
                "nsfw": 0.91,
                "policy": "strict",
                "frames": 2,
                "frame": 2,
                "labels": {
                    "drawings": 0.0,
                    "hentai": 0.0,
                    "neutral": 0.1,
                    "porn": 0.91,
                    "sexy": 0.2,
                },
                "detections": [
                    {"label": "EXPOSED", "score": 0.9, "box": {"x": 1, "y": 2, "w": 3, "h": 4}}
                ],
                "reasons": [
                    {
                        "rule": "label",
                        "label": "porn",
                        "score": 0.91,
                        "threshold": 0.5,
                        "verdict": "explicit",
                    }
                ],
                "elapsedMs": 42,
            },
        )

    with make_client(handler) as client:
        analysis = client.analyze(image, policy="strict")

    assert analysis.verdict == "explicit"
    assert analysis.policy == "strict"
    assert analysis.frames == 2 and analysis.frame == 2
    assert analysis.labels.porn == pytest.approx(0.91)
    assert analysis.detections[0].box.w == 3
    assert analysis.reasons[0].threshold == 0.5
    assert seen["body"]["filename"] == "photo.jpg"
    assert seen["body"]["base64"]


def test_annotate_returns_bytes_and_accepts_options() -> None:
    seen: dict[str, object] = {}

    def handler(request: httpx.Request) -> httpx.Response:
        seen["body"] = json.loads(request.content)
        return httpx.Response(
            200, content=b"\x89PNG\r\n\x1a\n", headers={"Content-Type": "image/png"}
        )

    with make_client(handler) as client:
        data = client.annotate(b"image", max_width=640, image_format="jpeg")

    assert data.startswith(b"\x89PNG")
    assert seen["body"]["maxWidth"] == 640
    assert seen["body"]["format"] == "jpeg"


def test_censor_returns_bytes_and_accepts_options() -> None:
    seen: dict[str, object] = {}

    def handler(request: httpx.Request) -> httpx.Response:
        seen["path"] = request.url.path
        seen["body"] = json.loads(request.content)
        return httpx.Response(
            200, content=b"\x89PNG\r\n\x1a\n", headers={"Content-Type": "image/png"}
        )

    with make_client(handler) as client:
        data = client.censor(
            b"image",
            mode="pixelate",
            scope="detections",
            strength=80,
            padding=5,
            max_width=640,
            image_format="jpeg",
        )

    assert data.startswith(b"\x89PNG")
    assert seen["path"] == "/pic/censor"
    assert seen["body"] == {
        "base64": "aW1hZ2U=",
        "mode": "pixelate",
        "scope": "detections",
        "strength": 80,
        "padding": 5,
        "maxWidth": 640,
        "format": "jpeg",
    }


@pytest.mark.parametrize(
    "kwargs",
    [
        {"mode": "gif"},
        {"scope": "regions"},
        {"strength": 0},
        {"strength": 101},
        {"strength": 50.5},
        {"padding": -1},
        {"padding": 51},
        {"padding": 5.5},
        {"max_width": 10},
        {"max_width": 9000},
        {"max_width": 640.0},
        {"image_format": "gif"},
    ],
)
def test_censor_rejects_bad_options(kwargs: dict[str, object]) -> None:
    def handler(request: httpx.Request) -> httpx.Response:
        raise AssertionError(f"request should not reach the server: {request.url}")

    with make_client(handler) as client, pytest.raises((ValueError, TypeError)):
        client.censor(b"image", **kwargs)  # type: ignore[arg-type]


def test_batch_returns_results_and_errors() -> None:
    def handler(request: httpx.Request) -> httpx.Response:
        body = json.loads(request.content)
        assert len(body["images"]) == 2
        return httpx.Response(
            200,
            json={
                "status": "ok",
                "message": "success",
                "results": [
                    {"status": "ok", "message": "success", "nsfwPic": False, "nsfwText": False},
                    {"status": "FAIL", "hasError": True, "errorMessage": "bad image"},
                ],
            },
        )

    with make_client(handler) as client:
        results = client.batch([b"one", "https://example.com/two.jpg"], policy="lenient")

    assert results[0].nsfw_pic is False  # type: ignore[union-attr]
    assert isinstance(results[1], ErrorResult)
    assert results[1].message == "bad image"


def test_errors_and_retries() -> None:
    calls = 0

    def handler(request: httpx.Request) -> httpx.Response:
        nonlocal calls
        calls += 1
        if calls == 1:
            return httpx.Response(
                429, headers={"Retry-After": "0"}, json={"errorMessage": "slow down"}
            )
        return httpx.Response(
            200, json={"status": "ok", "message": "success", "nsfwPic": False, "nsfwText": False}
        )

    with make_client(handler, retries=1) as client:
        assert client.check(b"image").nsfw_pic is False
    assert calls == 2

    def bad_handler(_: httpx.Request) -> httpx.Response:
        return httpx.Response(
            400, json={"errorMessage": "bad request", "status": "FAIL", "hasError": True}
        )

    with make_client(bad_handler) as client, pytest.raises(NSFWSherlockError) as raised:
        client.check(b"image")
    assert raised.value.status_code == 400
    assert "bad request" in str(raised.value)

    with (
        make_client(
            lambda _: httpx.Response(429, json={"errorMessage": "rate limited"}), retries=0
        ) as client,
        pytest.raises(RateLimitError),
    ):
        client.check(b"image")


def test_jobs() -> None:
    job = {
        "id": "job-1",
        "kind": "batch",
        "state": "queued",
        "createdAt": "2026-11-29T12:00:00Z",
    }

    def handler(request: httpx.Request) -> httpx.Response:
        if request.method == "POST":
            return httpx.Response(202, json={"status": "ok", "message": "success", "job": job})
        if request.method == "DELETE":
            return httpx.Response(200, json={"status": "ok", "message": "success"})
        if request.url.path == "/jobs":
            return httpx.Response(
                200,
                json={"status": "ok", "message": "success", "jobs": [job], "counts": {"queued": 1}},
            )
        return httpx.Response(
            200, json={"status": "ok", "message": "success", "job": {**job, "state": "done"}}
        )

    with make_client(handler) as client:
        created = client.submit_batch([b"image"])
        assert created.id == "job-1"
        fetched = client.get_job("job-1")
        assert fetched.state == "done"
        listing = client.list_jobs(state="queued", limit=10)
        assert listing.counts["queued"] == 1
        assert client.cancel_job("job-1")["status"] == "ok"


def test_openapi_contract() -> None:
    spec_path = Path(__file__).resolve().parents[3] / "web" / "openapi.json"
    spec = json.loads(spec_path.read_text())
    assert spec["openapi"] == "3.1.0"
    for path in ("/pic/check", "/pic/analyze", "/pic/annotate", "/jobs", "/openapi.json"):
        assert path in spec["paths"]
    assert "policy" in spec["components"]["schemas"]["PicRequest"]["properties"]


def test_video_check_sends_multipart_and_parses_result(tmp_path: Path) -> None:
    video = tmp_path / "clip.mp4"
    video.write_bytes(b"video-bytes")
    seen: dict[str, object] = {}

    def handler(request: httpx.Request) -> httpx.Response:
        seen["path"] = request.url.path
        seen["content_type"] = request.headers.get("Content-Type")
        seen["body"] = request.content
        return httpx.Response(
            200,
            json={
                "status": "ok",
                "message": "success",
                "summary": {
                    "verdict": "explicit",
                    "nsfw": 0.9,
                    "framesAnalyzed": 1,
                    "explicitFrames": 1,
                    "suggestiveFrames": 0,
                    "worstFrame": {"index": 1, "timeMs": 0, "verdict": "explicit", "nsfw": 0.9},
                    "sampledFps": 1,
                    "earlyExit": True,
                    "elapsedMs": 42,
                },
                "frames": [
                    {"index": 1, "timeMs": 0, "analysis": {"verdict": "explicit", "nsfw": 0.9}}
                ],
            },
        )

    with make_client(handler) as client:
        result = client.video_check(video, sensitivity=1.5, policy="strict")

    assert result.summary.verdict == "explicit"
    assert result.summary.worst_frame is not None
    assert result.summary.worst_frame.index == 1
    assert result.frames[0].analysis.nsfw == pytest.approx(0.9)
    assert seen["path"] == "/video/check"
    assert str(seen["content_type"]).startswith("multipart/form-data; boundary=")
    body = bytes(seen["body"]).decode("latin1")
    assert 'name="file"; filename="clip.mp4"' in body
    assert 'name="sensitivity"' in body and "1.5" in body
    assert 'name="policy"' in body and "strict" in body


def test_batch_multipart_sends_local_files() -> None:
    seen: dict[str, object] = {}

    def handler(request: httpx.Request) -> httpx.Response:
        seen["content_type"] = request.headers.get("Content-Type")
        seen["body"] = request.content
        return httpx.Response(
            200,
            json={
                "status": "ok",
                "message": "success",
                "results": [
                    {"status": "ok", "message": "success", "nsfwPic": False, "nsfwText": False}
                ],
            },
        )

    with make_client(handler) as client:
        results = client.batch_multipart([b"one", b"two"], sensitivity=2, policy="lenient")

    assert results[0].nsfw_pic is False  # type: ignore[union-attr]
    assert str(seen["content_type"]).startswith("multipart/form-data; boundary=")
    body = bytes(seen["body"]).decode("latin1")
    assert body.count('name="file"') == 2
    assert 'filename="image-0"' in body and 'filename="image-1"' in body
    assert 'name="sensitivity"' in body and "2" in body
    assert 'name="policy"' in body and "lenient" in body


def test_wait_job_polls_until_terminal_state() -> None:
    calls = 0

    def handler(_: httpx.Request) -> httpx.Response:
        nonlocal calls
        calls += 1
        state = "queued" if calls == 1 else "done"
        return httpx.Response(
            200,
            json={
                "status": "ok",
                "message": "success",
                "job": {"id": "job-1", "kind": "batch", "state": state, "createdAt": "now"},
            },
        )

    with make_client(handler) as client:
        job = client.wait_job("job-1", timeout=1, poll_interval=0.001)

    assert job.state == "done"
    assert calls == 2


def test_wait_job_times_out() -> None:
    def handler(_: httpx.Request) -> httpx.Response:
        return httpx.Response(
            200,
            json={
                "status": "ok",
                "message": "success",
                "job": {"id": "job-1", "kind": "batch", "state": "queued", "createdAt": "now"},
            },
        )

    with make_client(handler) as client, pytest.raises(NSFWSherlockError):
        client.wait_job("job-1", timeout=0.005, poll_interval=0.001)
