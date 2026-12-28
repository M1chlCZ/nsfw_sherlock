"""Synchronous Python client for the NSFW Sherlock API."""

from __future__ import annotations

import base64
import time
from collections.abc import Mapping, Sequence
from pathlib import Path
from typing import Any

import httpx

from .models import (
    Analysis,
    CheckResult,
    ErrorResult,
    Job,
    JobList,
    LabelsResult,
    VideoResult,
)

__all__ = ["Client", "ImageInput", "NSFWSherlockError", "RateLimitError"]

ImageInput = bytes | bytearray | memoryview | str | Path

_RETRY_STATUSES = frozenset({429, 500, 502, 503, 504})
_USER_AGENT = "nsfw-sherlock-python/0.2.0"


class NSFWSherlockError(Exception):
    """An API or transport error."""

    def __init__(
        self,
        message: str,
        *,
        status_code: int | None = None,
        payload: Mapping[str, Any] | None = None,
    ) -> None:
        super().__init__(message)
        self.status_code = status_code
        self.payload = dict(payload or {})


class RateLimitError(NSFWSherlockError):
    """The API rate limit is exhausted."""


class Client:
    """A thin client for one NSFW Sherlock server.

    The server must already be running. Export or pass an API key when the
    server uses ``API_KEYS``.
    """

    def __init__(
        self,
        base_url: str = "http://localhost:4000",
        *,
        api_key: str | None = None,
        timeout: float = 30.0,
        retries: int = 2,
        transport: httpx.BaseTransport | None = None,
    ) -> None:
        if retries < 0:
            raise ValueError("retries must not be negative")
        headers = {
            "User-Agent": _USER_AGENT,
            "Accept": "application/json",
        }
        if api_key:
            headers["X-API-Key"] = api_key
        self._client = httpx.Client(
            base_url=base_url.rstrip("/"),
            headers=headers,
            timeout=timeout,
            transport=transport,
        )
        self._retries = retries

    def close(self) -> None:
        """Close the underlying HTTP connection pool."""

        self._client.close()

    def __enter__(self) -> Client:
        return self

    def __exit__(self, *_: object) -> None:
        self.close()

    def check(
        self,
        source: ImageInput,
        *,
        filename: str | None = None,
        sensitivity: float | None = None,
        policy: str | None = None,
    ) -> CheckResult:
        """Run the legacy boolean check."""

        payload = self._payload(source, filename, sensitivity, policy)
        response = self._request("POST", "/pic/check", json=payload)
        return CheckResult.from_dict(self._document(response))

    def labels(
        self,
        source: ImageInput,
        *,
        filename: str | None = None,
        sensitivity: float | None = None,
        policy: str | None = None,
    ) -> LabelsResult:
        """Return the five legacy label probabilities."""

        payload = self._payload(source, filename, sensitivity, policy)
        response = self._request("POST", "/pic/labels", json=payload)
        return LabelsResult.from_dict(self._document(response))

    def analyze(
        self,
        source: ImageInput,
        *,
        filename: str | None = None,
        sensitivity: float | None = None,
        policy: str | None = None,
    ) -> Analysis:
        """Return the full verdict, scores, detections and reasons."""

        payload = self._payload(source, filename, sensitivity, policy)
        response = self._request("POST", "/pic/analyze", json=payload)
        return Analysis.from_dict(self._document(response))

    def annotate(
        self,
        source: ImageInput,
        *,
        filename: str | None = None,
        sensitivity: float | None = None,
        policy: str | None = None,
        max_width: int = 1280,
        image_format: str = "png",
    ) -> bytes:
        """Return an annotated PNG or JPEG as raw bytes."""

        if image_format not in ("png", "jpeg", "jpg"):
            raise ValueError("image_format must be png or jpeg")
        if not 320 <= max_width <= 4096:
            raise ValueError("max_width must be between 320 and 4096")
        payload = self._payload(source, filename, sensitivity, policy)
        payload["maxWidth"] = max_width
        payload["format"] = "jpeg" if image_format == "jpg" else image_format
        response = self._request("POST", "/pic/annotate", json=payload)
        return response.content

    def censor(
        self,
        source: ImageInput,
        *,
        filename: str | None = None,
        sensitivity: float | None = None,
        policy: str | None = None,
        mode: str = "blur",
        scope: str = "auto",
        strength: int = 50,
        padding: int = 10,
        max_width: int = 1280,
        image_format: str = "png",
    ) -> bytes:
        """Return a redacted PNG or JPEG as raw bytes."""

        if mode not in ("blur", "pixelate", "black"):
            raise ValueError("mode must be blur, pixelate or black")
        if scope not in ("auto", "detections", "image"):
            raise ValueError("scope must be auto, detections or image")
        for name, value in (
            ("strength", strength),
            ("padding", padding),
            ("max_width", max_width),
        ):
            if isinstance(value, bool) or not isinstance(value, int):
                raise TypeError(f"{name} must be an integer")
        if not 1 <= strength <= 100:
            raise ValueError("strength must be between 1 and 100")
        if not 0 <= padding <= 50:
            raise ValueError("padding must be between 0 and 50")
        if not 320 <= max_width <= 4096:
            raise ValueError("max_width must be between 320 and 4096")
        if image_format not in ("png", "jpeg", "jpg"):
            raise ValueError("image_format must be png or jpeg")
        payload = self._payload(source, filename, sensitivity, policy)
        payload["mode"] = mode
        payload["scope"] = scope
        payload["strength"] = strength
        payload["padding"] = padding
        payload["maxWidth"] = max_width
        payload["format"] = "jpeg" if image_format == "jpg" else image_format
        response = self._request("POST", "/pic/censor", json=payload)
        return response.content

    def batch(
        self,
        sources: Sequence[ImageInput],
        *,
        sensitivity: float | None = None,
        policy: str | None = None,
    ) -> list[CheckResult | ErrorResult]:
        """Check several images in one request."""

        if not sources:
            raise ValueError("sources must not be empty")
        images = [self._payload(source, None, sensitivity, policy) for source in sources]
        response = self._request("POST", "/pic/batch", json={"images": images})
        return self._batch_results(self._document(response))

    def batch_multipart(
        self,
        sources: Sequence[bytes | bytearray | memoryview | Path],
        *,
        sensitivity: float | None = None,
        policy: str | None = None,
    ) -> list[CheckResult | ErrorResult]:
        """Check local images using the multipart batch endpoint."""
        if not sources:
            raise ValueError("sources must not be empty")
        files = []
        for index, source in enumerate(sources):
            if isinstance(source, Path):
                filename = source.name
                data = source.read_bytes()
            elif isinstance(source, (bytes, bytearray, memoryview)):
                filename = f"image-{index}"
                data = bytes(source)
            else:
                raise TypeError("multipart sources must be bytes or Path objects")
            files.append(("file", (filename, data, "application/octet-stream")))
        response = self._request(
            "POST",
            "/pic/batch",
            data=self._multipart_options(sensitivity, policy),
            files=files,
        )
        return self._batch_results(self._document(response))

    def upload(
        self,
        data: bytes,
        *,
        sensitivity: float | None = None,
        policy: str | None = None,
    ) -> CheckResult:
        """Check raw image bytes without base64 encoding."""

        params = self._params(sensitivity, policy)
        response = self._request(
            "POST",
            "/pic/upload",
            params=params,
            content=data,
            headers={"Content-Type": "application/octet-stream"},
        )
        return CheckResult.from_dict(self._document(response))

    def submit_batch(
        self,
        sources: Sequence[ImageInput],
        *,
        callback_url: str | None = None,
        sensitivity: float | None = None,
        policy: str | None = None,
    ) -> Job:
        """Start a background batch job."""

        if not sources:
            raise ValueError("sources must not be empty")
        payload: dict[str, Any] = {
            "images": [self._payload(source, None, sensitivity, policy) for source in sources]
        }
        if callback_url:
            payload["callbackUrl"] = callback_url
        response = self._request("POST", "/jobs", json=payload)
        return self._job(response)

    def submit_video(
        self,
        path: str | Path,
        *,
        callback_url: str | None = None,
        sensitivity: float | None = None,
        policy: str | None = None,
    ) -> Job:
        """Start a background video job from a local file."""

        file_path = Path(path)
        data = self._multipart_options(sensitivity, policy)
        if callback_url:
            data["callbackUrl"] = callback_url
        response = self._request(
            "POST",
            "/jobs",
            data=data,
            files={"file": (file_path.name, file_path.read_bytes(), "application/octet-stream")},
        )
        return self._job(response)

    def video_check(
        self,
        path: str | Path,
        *,
        sensitivity: float | None = None,
        policy: str | None = None,
    ) -> VideoResult:
        """Analyze a local video synchronously."""
        file_path = Path(path)
        response = self._request(
            "POST",
            "/video/check",
            data=self._multipart_options(sensitivity, policy),
            files={
                "file": (
                    file_path.name,
                    file_path.read_bytes(),
                    "application/octet-stream",
                )
            },
        )
        return VideoResult.from_dict(self._document(response))

    def get_job(self, job_id: str) -> Job:
        """Fetch one background job."""

        response = self._request("GET", f"/jobs/{job_id}")
        return self._job(response)

    def wait_job(
        self,
        job_id: str,
        *,
        timeout: float = 30.0,
        poll_interval: float = 0.1,
    ) -> Job:
        """Poll a job until it reaches a terminal state or the timeout expires."""
        if timeout <= 0:
            raise ValueError("timeout must be positive")
        if poll_interval <= 0:
            raise ValueError("poll_interval must be positive")
        deadline = time.monotonic() + timeout
        while True:
            job = self.get_job(job_id)
            if job.state in {"done", "failed", "canceled"}:
                return job
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                raise NSFWSherlockError(f"timed out waiting for job {job_id}")
            time.sleep(min(poll_interval, remaining))

    def list_jobs(self, *, state: str | None = None, limit: int | None = None) -> JobList:
        """List kept jobs, newest first."""

        params: dict[str, Any] = {}
        if state:
            params["state"] = state
        if limit is not None:
            params["limit"] = limit
        response = self._request("GET", "/jobs", params=params)
        document = self._document(response)
        document.setdefault("jobs", [])
        return JobList.from_dict(document)

    def cancel_job(self, job_id: str) -> Mapping[str, Any]:
        """Cancel a queued or running job."""

        response = self._request("DELETE", f"/jobs/{job_id}")
        return self._document(response)

    def openapi(self) -> Mapping[str, Any]:
        """Fetch the OpenAPI document served by the API."""

        response = self._request("GET", "/openapi.json")
        return self._document(response)

    @staticmethod
    def _batch_results(document: Mapping[str, Any]) -> list[CheckResult | ErrorResult]:
        results: list[CheckResult | ErrorResult] = []
        for item in document.get("results") or []:
            if item.get("hasError") or item.get("status") == "FAIL":
                results.append(ErrorResult.from_dict(item))
            else:
                results.append(CheckResult.from_dict(item))
        return results

    def _multipart_options(
        self,
        sensitivity: float | None,
        policy: str | None,
    ) -> dict[str, str]:
        return {key: str(value) for key, value in self._params(sensitivity, policy).items()}

    def _payload(
        self,
        source: ImageInput,
        filename: str | None,
        sensitivity: float | None,
        policy: str | None,
    ) -> dict[str, Any]:
        payload: dict[str, Any] = {}
        if isinstance(source, (bytes, bytearray, memoryview)):
            payload["base64"] = base64.b64encode(bytes(source)).decode("ascii")
            if filename:
                payload["filename"] = filename
        elif isinstance(source, Path):
            payload["base64"] = base64.b64encode(source.read_bytes()).decode("ascii")
            payload["filename"] = filename or source.name
        elif isinstance(source, str):
            payload["url"] = source
        else:
            raise TypeError("source must be bytes, a Path or a URL string")
        if sensitivity is not None:
            if not 0.1 <= sensitivity <= 10:
                raise ValueError("sensitivity must be between 0.1 and 10")
            payload["sensitivity"] = sensitivity
        if policy:
            payload["policy"] = policy
        return payload

    def _params(self, sensitivity: float | None, policy: str | None) -> dict[str, Any]:
        params: dict[str, Any] = {}
        if sensitivity is not None:
            if not 0.1 <= sensitivity <= 10:
                raise ValueError("sensitivity must be between 0.1 and 10")
            params["sensitivity"] = sensitivity
        if policy:
            params["policy"] = policy
        return params

    def _request(
        self,
        method: str,
        path: str,
        **kwargs: Any,
    ) -> httpx.Response:
        attempt = 0
        while True:
            try:
                response = self._client.request(method, path, **kwargs)
            except httpx.HTTPError as error:
                raise NSFWSherlockError(f"request failed: {error}") from error
            if response.status_code not in _RETRY_STATUSES or attempt >= self._retries:
                break
            time.sleep(self._retry_delay(response, attempt))
            attempt += 1
        if response.status_code >= 400:
            self._raise(response)
        return response

    @staticmethod
    def _retry_delay(response: httpx.Response, attempt: int) -> float:
        retry_after = response.headers.get("Retry-After", "")
        try:
            return min(max(float(retry_after), 0.0), 10.0)
        except ValueError:
            return min(0.5 * (2**attempt), 10.0)

    @staticmethod
    def _document(response: httpx.Response) -> dict[str, Any]:
        try:
            document = response.json()
        except ValueError as error:
            raise NSFWSherlockError("the server returned invalid JSON") from error
        if not isinstance(document, dict):
            raise NSFWSherlockError("the server returned a non-object response")
        return document

    def _job(self, response: httpx.Response) -> Job:
        document = self._document(response)
        job = document.get("job")
        if not isinstance(job, dict):
            raise NSFWSherlockError("the server returned no job")
        return Job.from_dict(job)

    @staticmethod
    def _raise(response: httpx.Response) -> None:
        message = f"HTTP {response.status_code}"
        payload: dict[str, Any] = {}
        try:
            document = response.json()
        except ValueError:
            document = None
        if isinstance(document, dict):
            payload = document
            message = str(document.get("errorMessage") or message)
        if response.status_code == 429:
            raise RateLimitError(message, status_code=response.status_code, payload=payload)
        raise NSFWSherlockError(message, status_code=response.status_code, payload=payload)
