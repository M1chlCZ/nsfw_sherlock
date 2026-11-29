# Benchmarks

These numbers are a throughput reference, not a model-quality claim. Run the
benchmark on your own hardware and your own labeled images before choosing a
profile.

## Test setup

| Item | Value |
| --- | --- |
| Machine | Apple M2 Max, 32 GB |
| Operating system | macOS, arm64 |
| Runtime | ONNX Runtime 1.31.1, CPU provider |
| Go | 1.27.4 |
| Session pool | 1 session per model |
| Images | 20 synthetic 1024x1024 PNG images, 10 per class |
| Run | One warm-up at engine start, then 20 sequential analyses |

The synthetic set measures preprocessing and inference time only. Its class
directories are placeholders, so the precision and recall fields printed by
`cmd/bench` are not meaningful for this table.

## Image latency

| Profile | Models | p50 | p95 | Mean |
| --- | --- | ---: | ---: | ---: |
| `fast` | Freepik + MobileNetV3 anime + NudeNet 320 | 557 ms | 577 ms | 560 ms |
| `balanced` | Freepik + CaFormer anime + NudeNet 320 | 676 ms | 718 ms | 683 ms |
| `max` | Freepik + CaFormer anime + NudeNet 640 | 1214 ms | 1397 ms | 1228 ms |
| `commercial` | Freepik + CaFormer anime, no detector | 705 ms | 728 ms | 707 ms |

These are single-request, single-session CPU numbers. A GPU provider, a larger
session pool, or concurrent requests change the picture substantially. The
Docker images run on Linux; do not compare their latency directly with the
macOS numbers above.

## Model set sizes

| Profile or image | Model data |
| --- | ---: |
| Full manifest | 938 MB |
| `balanced` image set | 497 MB |
| `commercial` image set | 485 MB |
| ViT5 compatibility model | 327 MB |
| NudeNet 640 | 99 MB |

The `:latest-slim` image contains only the `balanced` models. The
`:latest-commercial` image contains only the MIT-licensed photo and anime
models and no region detector. Neither image includes ViT5 or NudeNet 640.

## Reproduce

```sh
go build -o /tmp/nsfw-bench ./cmd/bench
/tmp/nsfw-bench -dir ./labeled-images -profile balanced -session-pool 1 -json
```

`labeled-images` uses a `<label>/<file>` layout. Use a real labeled set for
precision and recall, and record the machine, runtime, provider, image
resolution and session pool with the result.

## Accuracy

This repository does not publish a universal precision or recall figure. The
result depends on the image population, the policy thresholds, the model
profile and the human labels. Use `nsfw-sherlock scan --compare-policies ...
--labels labels.csv` to measure the trade-off on your own data.
