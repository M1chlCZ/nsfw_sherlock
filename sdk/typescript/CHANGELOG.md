# Changelog

## 0.1.1

- Add `censor` for `POST /pic/censor` with blur, pixelate and black modes.

## 0.1.0

- Initial release with `check`, `labels`, `analyze`, `annotate`, `batch`,
  `upload`, background batch and video jobs, and the OpenAPI document.
- Typed response models for verdicts, labels, detections, reasons and jobs.
- Retries for 429 and 5xx responses, `Retry-After` support, and typed
  `NSFWSherlockError` / `RateLimitError` errors.
