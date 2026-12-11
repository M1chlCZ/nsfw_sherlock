# Postman collection

Import both files into Postman:

1. `nsfw-sherlock.postman_collection.json`
2. `nsfw-sherlock.postman_environment.json`

Select the **NSFW Sherlock** environment, then set `baseUrl` to your server,
for example `http://localhost:4000`. The collection sends `X-API-Key:
{{apiKey}}` when `apiKey` is set. Leave it empty when the server has no
`API_KEYS`.

## Images

The JSON image requests send `imageBase64`. Set it from a local file:

```sh
# macOS
base64 -i photo.jpg | pbcopy
# Linux
base64 -w0 photo.jpg
```

On Windows PowerShell:

```powershell
[Convert]::ToBase64String([IO.File]::ReadAllBytes("photo.jpg"))
```

Paste the value into the environment. Alternatively, replace the `base64`
field in a request body with:

```json
{"url": "{{imageUrl}}"}
```

`uploadImage` and `checkVideo` need a local file: open the request, go to
**Body**, and choose a file. The collection cannot ship a file path that works
on every machine.

`censorImage` defaults to `mode=blur`, `scope=auto`, `strength=50`,
`padding=10`, `maxWidth=1280` and `format=png`. Use `scope=detections` for
boxes only, or `scope=image` for the whole frame.

## Jobs

`submitJob` starts a background batch job. Its test script stores the returned
job id in `jobId`, so `getJob`, `jobEvents` and `cancelJob` work immediately.
Set `callbackUrl` to a public URL to receive the signed webhook; leave it empty
to skip the callback.

`jobEvents` is a server-sent event stream. Postman keeps the response open and
shows each event as it arrives.

## Keeping the collection current

`collection_test.go` compares every request with `web/openapi.json`. It fails
when the spec gains, loses or renames an operation, or when the collection
version no longer matches `info.version`. Update the collection in the same
change as the OpenAPI document.
