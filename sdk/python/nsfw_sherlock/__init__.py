"""Python client for the self-hosted NSFW Sherlock moderation API."""

from .client import Client, ImageInput, NSFWSherlockError, RateLimitError
from .models import (
    Analysis,
    Box,
    CheckResult,
    ClassifierOutput,
    Detection,
    ErrorResult,
    Job,
    JobList,
    Labels,
    LabelsResult,
    ModelInfo,
    Reason,
    VideoFrame,
    VideoResult,
    VideoSummary,
    VideoWorstFrame,
)

__version__ = "0.2.0"

__all__ = [
    "Analysis",
    "Box",
    "CheckResult",
    "ClassifierOutput",
    "Client",
    "Detection",
    "ErrorResult",
    "ImageInput",
    "Job",
    "JobList",
    "Labels",
    "LabelsResult",
    "ModelInfo",
    "NSFWSherlockError",
    "RateLimitError",
    "Reason",
    "VideoFrame",
    "VideoResult",
    "VideoSummary",
    "VideoWorstFrame",
    "__version__",
]
