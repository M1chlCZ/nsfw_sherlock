# nsfw-sherlock (TypeScript)

A thin, typed TypeScript client for a self-hosted
[NSFW Sherlock](https://github.com/M1chlCZ/nsfw_sherlock) server. The client
does not bundle a model or run inference; start the server first. It uses the
Node global `fetch` and has no runtime dependencies.

## Install

```sh
npm install nsfw-sherlock
```

Node 18 or newer is required.

## Quick start

```ts
import { Client } from "nsfw-sherlock";

const client = new Client({
  baseUrl: "http://localhost:4000",
  apiKey: "optional-key",
});

const result = await client.check("https://example.com/upload.jpg");
console.log(result.nsfwPic);
```

A `string` input is a URL. Pass a `Uint8Array` for in-memory image bytes:

```ts
import { readFile } from "node:fs/promises";
import { Client } from "nsfw-sherlock";

const client = new Client();
const analysis = await client.analyze(await readFile("photo.jpg"), {
  filename: "photo.jpg",
  policy: "strict",
});
console.log(analysis.verdict, analysis.nsfw, analysis.policy);
for (const reason of analysis.reasons) {
  console.log(reason.rule, reason.label, reason.score, reason.threshold);
}
```

## Methods

| Method | API |
| --- | --- |
| `check(source, ...)` | `POST /pic/check` |
| `labels(source, ...)` | `POST /pic/labels` |
| `analyze(source, ...)` | `POST /pic/analyze` |
| `annotate(source, ..., maxWidth, format)` | `POST /pic/annotate`, returns `Uint8Array` |
| `censor(source, ..., mode, scope)` | `POST /pic/censor`, returns `Uint8Array` |
| `batch(sources, ...)` | `POST /pic/batch` |
| `batchMultipart(sources, options)` | Multipart `POST /pic/batch` for image bytes |
| `upload(data, ...)` | `POST /pic/upload` |
| `videoCheck(data, filename, options)` | `POST /video/check`, returns `VideoResult` |
| `submitBatch(...)`, `submitVideo(...)` | `POST /jobs` |
| `getJob(id)`, `listJobs(...)`, `cancelJob(id)` | job endpoints |
| `waitJob(id, options)` | Poll `GET /jobs/{id}` until it finishes |
| `openapi()` | `GET /openapi.json` |

All image methods accept `sensitivity` (0.1 to 10) and `policy` (for example
`strict`, `balanced`, `lenient`, or a policy configured on the server).
`batch` and `batchMultipart` return `BatchItem` values with either `check` or
`error` set. `batchMultipart` accepts `filenames` when names are needed.
`submitVideo` and `videoCheck` take bytes and a filename. `waitJob` defaults to
`timeoutMs: 30000` and `pollIntervalMs: 100`; it returns the terminal `Job` and
throws `NSFWSherlockError` on timeout. Job waits use polling; the client does
not parse server-sent events.

Errors raise `NSFWSherlockError`; a 429 raises `RateLimitError`. The client
retries 429 and 5xx responses up to `retries` times and honours `Retry-After`.
`timeout` is in milliseconds and defaults to 30000; `retries` defaults to 2.

## License

The SDK is MIT licensed, independent of the AGPL-3.0 server.
