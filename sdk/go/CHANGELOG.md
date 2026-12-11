# Changelog

## 0.1.1

- Add `Censor` for `POST /pic/censor` with the `WithCensorMode`,
  `WithCensorScope`, `WithCensorStrength` and `WithCensorPadding` options.

## 0.1.0

- Initial release with `Check`, `Labels`, `Analyze`, `Annotate`, `Batch`,
  `Upload`, background batch and video jobs, and the OpenAPI document.
- Typed response models for verdicts, labels, detections, reasons and jobs.
- Retries for 429 and 5xx responses, `Retry-After` support, and typed
  `APIError` / `RateLimitError` errors.
