# nsfw-sherlock (Go)

A thin Go client for a self-hosted
[NSFW Sherlock](https://github.com/M1chlCZ/nsfw_sherlock) server. The client
does not bundle a model or run inference; start the server first. It uses only
the standard library.

## Install

```sh
go get github.com/M1chlCZ/nsfw_sherlock/sdk/go
```

## Quick start

```go
package main

import (
	"context"
	"fmt"

	nsfwsherlock "github.com/M1chlCZ/nsfw_sherlock/sdk/go"
)

func main() {
	client := nsfwsherlock.NewClient(
		"http://localhost:4000",
		nsfwsherlock.WithAPIKey("optional-key"),
	)
	analysis, err := client.Analyze(
		context.Background(),
		nsfwsherlock.FromURL("https://example.com/upload.jpg"),
		nsfwsherlock.WithPolicy("strict"),
	)
	if err != nil {
		panic(err)
	}
	fmt.Println(analysis.Verdict, analysis.NSFW, analysis.Policy)
}
```

Use `FromBytes` for in-memory bytes and set `Filename` on the returned `Image`:

```go
image := nsfwsherlock.FromBytes(data)
image.Filename = "photo.jpg"
analysis, err := client.Analyze(context.Background(), image)
```

## Methods

| Method | API |
| --- | --- |
| `Check`, `Labels`, `Analyze` | `POST /pic/check`, `/pic/labels`, `/pic/analyze` |
| `Annotate` | `POST /pic/annotate`, returns `[]byte` |
| `Censor` | `POST /pic/censor`, returns `[]byte` |
| `Batch` | `POST /pic/batch` |
| `BatchMultipart` | Multipart `POST /pic/batch` for local images |
| `Upload` | `POST /pic/upload` |
| `VideoCheck` | `POST /video/check`, returns `VideoResult` |
| `SubmitBatch`, `SubmitVideo` | `POST /jobs` |
| `GetJob`, `ListJobs`, `CancelJob` | job endpoints |
| `WaitJob` | Poll `GET /jobs/{id}` until it finishes |
| `OpenAPI` | `GET /openapi.json` |

Image methods accept `WithSensitivity` (0.1 to 10) and `WithPolicy`. `Annotate`
accepts `WithMaxWidth` (320 to 4096) and `WithImageFormat` (`png`, `jpeg` or
`jpg`). `Censor` adds `WithCensorMode` (`blur`, `pixelate`, `black`),
`WithCensorScope` (`auto`, `detections`, `image`), `WithCensorStrength` (1 to
100) and `WithCensorPadding` (0 to 50). `BatchMultipart` takes local `Image`
values with data and no URL. `VideoCheck` takes video bytes and a filename.
Jobs accept `WithCallbackURL`; `ListJobs` accepts `WithJobState` and
`WithJobLimit`. `WaitJob` accepts `WithJobWaitTimeout` and
`WithJobPollInterval`, with defaults of 30 seconds and 100 milliseconds. Job
waits use polling; the client does not parse server-sent events.

Errors are `*APIError`; a 429 is `*RateLimitError`, which unwraps to the
underlying `*APIError`. The client retries 429 and 5xx responses up to
`WithRetries` times, honours `Retry-After`, and defaults to 30 seconds per
request.

## License

The SDK is MIT licensed, independent of the AGPL-3.0 server.
