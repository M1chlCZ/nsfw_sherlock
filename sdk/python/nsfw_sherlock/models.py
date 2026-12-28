"""Typed responses for the NSFW Sherlock API."""

from __future__ import annotations

from collections.abc import Mapping
from dataclasses import dataclass, field
from typing import Any


def _number(value: Any, default: float = 0.0) -> float:
    try:
        return float(value)
    except (TypeError, ValueError):
        return default


def _integer(value: Any, default: int | None = None) -> int | None:
    try:
        return int(value)
    except (TypeError, ValueError):
        return default


@dataclass(frozen=True)
class Labels:
    """The legacy five-label classifier scores."""

    drawings: float = 0.0
    hentai: float = 0.0
    neutral: float = 0.0
    porn: float = 0.0
    sexy: float = 0.0

    @classmethod
    def from_dict(cls, data: Mapping[str, Any]) -> Labels:
        return cls(
            drawings=_number(data.get("drawings")),
            hentai=_number(data.get("hentai")),
            neutral=_number(data.get("neutral")),
            porn=_number(data.get("porn")),
            sexy=_number(data.get("sexy")),
        )


@dataclass(frozen=True)
class Box:
    """A detection box in source-image pixels."""

    x: float = 0.0
    y: float = 0.0
    w: float = 0.0
    h: float = 0.0

    @classmethod
    def from_dict(cls, data: Mapping[str, Any]) -> Box:
        return cls(
            x=_number(data.get("x")),
            y=_number(data.get("y")),
            w=_number(data.get("w")),
            h=_number(data.get("h")),
        )


@dataclass(frozen=True)
class Detection:
    """One explicit or suggestive region."""

    label: str = ""
    score: float = 0.0
    box: Box = field(default_factory=Box)

    @classmethod
    def from_dict(cls, data: Mapping[str, Any]) -> Detection:
        return cls(
            label=str(data.get("label", "")),
            score=_number(data.get("score")),
            box=Box.from_dict(data.get("box") or {}),
        )


@dataclass(frozen=True)
class Reason:
    """One rule that supported the verdict."""

    rule: str = ""
    label: str = ""
    score: float = 0.0
    threshold: float = 0.0
    verdict: str = ""

    @classmethod
    def from_dict(cls, data: Mapping[str, Any]) -> Reason:
        return cls(
            rule=str(data.get("rule", "")),
            label=str(data.get("label", "")),
            score=_number(data.get("score")),
            threshold=_number(data.get("threshold")),
            verdict=str(data.get("verdict", "")),
        )


@dataclass(frozen=True)
class ClassifierOutput:
    """One classifier's raw scores."""

    model: str = ""
    scores: Mapping[str, float] = field(default_factory=dict)

    @classmethod
    def from_dict(cls, data: Mapping[str, Any]) -> ClassifierOutput:
        scores = data.get("scores") or {}
        return cls(
            model=str(data.get("model", "")),
            scores={str(key): _number(value) for key, value in scores.items()},
        )


@dataclass(frozen=True)
class ModelInfo:
    """A model used for the analysis."""

    id: str = ""
    kind: str = ""
    sha256: str = ""

    @classmethod
    def from_dict(cls, data: Mapping[str, Any]) -> ModelInfo:
        return cls(
            id=str(data.get("id", "")),
            kind=str(data.get("kind", "")),
            sha256=str(data.get("sha256", "")),
        )


@dataclass(frozen=True)
class Analysis:
    """The full result of /pic/analyze or a video frame."""

    verdict: str = ""
    nsfw: float = 0.0
    labels: Labels = field(default_factory=Labels)
    detections: tuple[Detection, ...] = ()
    reasons: tuple[Reason, ...] = ()
    policy: str = ""
    frames: int | None = None
    frame: int | None = None
    elapsed_ms: int = 0
    photo: ClassifierOutput | None = None
    anime: ClassifierOutput | None = None
    models: tuple[ModelInfo, ...] = ()

    @classmethod
    def from_dict(cls, data: Mapping[str, Any]) -> Analysis:
        photo = data.get("photo")
        anime = data.get("anime")
        return cls(
            verdict=str(data.get("verdict", "")),
            nsfw=_number(data.get("nsfw")),
            labels=Labels.from_dict(data.get("labels") or {}),
            detections=tuple(Detection.from_dict(item) for item in data.get("detections") or []),
            reasons=tuple(Reason.from_dict(item) for item in data.get("reasons") or []),
            policy=str(data.get("policy", "")),
            frames=_integer(data.get("frames")),
            frame=_integer(data.get("frame")),
            elapsed_ms=_integer(data.get("elapsedMs"), 0) or 0,
            photo=ClassifierOutput.from_dict(photo) if photo else None,
            anime=ClassifierOutput.from_dict(anime) if anime else None,
            models=tuple(ModelInfo.from_dict(item) for item in data.get("models") or []),
        )


@dataclass(frozen=True)
class CheckResult:
    """The legacy boolean check."""

    nsfw_pic: bool = False
    nsfw_text: bool = False
    status: str = ""
    message: str = ""

    @classmethod
    def from_dict(cls, data: Mapping[str, Any]) -> CheckResult:
        return cls(
            nsfw_pic=bool(data.get("nsfwPic", False)),
            nsfw_text=bool(data.get("nsfwText", False)),
            status=str(data.get("status", "")),
            message=str(data.get("message", "")),
        )


@dataclass(frozen=True)
class LabelsResult:
    """The legacy five-label probabilities."""

    drawings: float = 0.0
    hentai: float = 0.0
    neutral: float = 0.0
    porn: float = 0.0
    sexy: float = 0.0
    nsfw_text: bool = False
    status: str = ""
    message: str = ""

    @classmethod
    def from_dict(cls, data: Mapping[str, Any]) -> LabelsResult:
        return cls(
            drawings=_number(data.get("drawings")),
            hentai=_number(data.get("hentai")),
            neutral=_number(data.get("neutral")),
            porn=_number(data.get("porn")),
            sexy=_number(data.get("sexy")),
            nsfw_text=bool(data.get("nsfwText", False)),
            status=str(data.get("status", "")),
            message=str(data.get("message", "")),
        )


@dataclass(frozen=True)
class ErrorResult:
    """One failed item in a batch."""

    message: str = ""
    status: str = ""
    has_error: bool = True

    @classmethod
    def from_dict(cls, data: Mapping[str, Any]) -> ErrorResult:
        return cls(
            message=str(data.get("errorMessage", "")),
            status=str(data.get("status", "")),
            has_error=bool(data.get("hasError", True)),
        )


@dataclass(frozen=True)
class Job:
    """A background batch or video job."""

    id: str = ""
    kind: str = ""
    state: str = ""
    result: Any = None
    error: str = ""
    created_at: str = ""
    finished_at: str = ""

    @classmethod
    def from_dict(cls, data: Mapping[str, Any]) -> Job:
        return cls(
            id=str(data.get("id", "")),
            kind=str(data.get("kind", "")),
            state=str(data.get("state", "")),
            result=data.get("result"),
            error=str(data.get("error", "")),
            created_at=str(data.get("createdAt", "")),
            finished_at=str(data.get("finishedAt", "")),
        )


@dataclass(frozen=True)
class JobList:
    """A page of kept jobs."""

    jobs: tuple[Job, ...] = ()
    counts: Mapping[str, int] = field(default_factory=dict)
    status: str = ""
    message: str = ""

    @classmethod
    def from_dict(cls, data: Mapping[str, Any]) -> JobList:
        return cls(
            jobs=tuple(Job.from_dict(item) for item in data.get("jobs") or []),
            counts={
                str(key): _integer(value, 0) or 0
                for key, value in (data.get("counts") or {}).items()
            },
            status=str(data.get("status", "")),
            message=str(data.get("message", "")),
        )


@dataclass(frozen=True)
class VideoWorstFrame:
    """The frame that produced the strongest video verdict."""

    index: int = 0
    time_ms: int = 0
    verdict: str = ""
    nsfw: float = 0.0

    @classmethod
    def from_dict(cls, data: Mapping[str, Any]) -> VideoWorstFrame:
        return cls(
            index=_integer(data.get("index"), 0) or 0,
            time_ms=_integer(data.get("timeMs"), 0) or 0,
            verdict=str(data.get("verdict", "")),
            nsfw=_number(data.get("nsfw")),
        )


@dataclass(frozen=True)
class VideoSummary:
    """Aggregate results for a sampled video."""

    verdict: str = ""
    nsfw: float = 0.0
    frames_analyzed: int = 0
    explicit_frames: int = 0
    suggestive_frames: int = 0
    worst_frame: VideoWorstFrame | None = None
    sampled_fps: float | None = None
    early_exit: bool = False
    elapsed_ms: int = 0

    @classmethod
    def from_dict(cls, data: Mapping[str, Any]) -> VideoSummary:
        worst = data.get("worstFrame")
        sampled_fps = data.get("sampledFps")
        return cls(
            verdict=str(data.get("verdict", "")),
            nsfw=_number(data.get("nsfw")),
            frames_analyzed=_integer(data.get("framesAnalyzed"), 0) or 0,
            explicit_frames=_integer(data.get("explicitFrames"), 0) or 0,
            suggestive_frames=_integer(data.get("suggestiveFrames"), 0) or 0,
            worst_frame=VideoWorstFrame.from_dict(worst) if worst else None,
            sampled_fps=_number(sampled_fps) if sampled_fps is not None else None,
            early_exit=bool(data.get("earlyExit", False)),
            elapsed_ms=_integer(data.get("elapsedMs"), 0) or 0,
        )


@dataclass(frozen=True)
class VideoFrame:
    """One sampled video frame and its analysis."""

    index: int = 0
    time_ms: int = 0
    analysis: Analysis = field(default_factory=Analysis)

    @classmethod
    def from_dict(cls, data: Mapping[str, Any]) -> VideoFrame:
        return cls(
            index=_integer(data.get("index"), 0) or 0,
            time_ms=_integer(data.get("timeMs"), 0) or 0,
            analysis=Analysis.from_dict(data.get("analysis") or {}),
        )


@dataclass(frozen=True)
class VideoResult:
    """The response from /video/check."""

    status: str = ""
    message: str = ""
    summary: VideoSummary = field(default_factory=VideoSummary)
    frames: tuple[VideoFrame, ...] = ()

    @classmethod
    def from_dict(cls, data: Mapping[str, Any]) -> VideoResult:
        return cls(
            status=str(data.get("status", "")),
            message=str(data.get("message", "")),
            summary=VideoSummary.from_dict(data.get("summary") or {}),
            frames=tuple(VideoFrame.from_dict(item) for item in data.get("frames") or []),
        )
