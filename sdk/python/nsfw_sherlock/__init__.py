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
)

__version__ = "0.1.0"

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
    "__version__",
]
