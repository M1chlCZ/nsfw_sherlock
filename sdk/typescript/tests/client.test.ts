import { createServer, type IncomingHttpHeaders, type IncomingMessage, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { afterEach, describe, expect, test } from "vitest";

import {
  Client,
  RateLimitError,
  type BatchItem,
} from "../src/index.js";

type Reply = {
  status?: number;
  body?: unknown;
  raw?: Uint8Array;
  headers?: Record<string, string>;
};

type Recorded = {
  method: string;
  path: string;
  headers: IncomingHttpHeaders;
  body: Buffer;
};

const servers: Server[] = [];

async function withServer(
  handler: (req: IncomingMessage, body: Buffer) => Reply | Promise<Reply>,
): Promise<{ baseUrl: string; requests: Recorded[] }> {
  const requests: Recorded[] = [];
  const server = createServer(async (req, res) => {
    const chunks: Buffer[] = [];
    for await (const chunk of req) {
      chunks.push(chunk as Buffer);
    }
    const body = Buffer.concat(chunks);
    requests.push({
      method: req.method ?? "",
      path: req.url ?? "",
      headers: req.headers,
      body,
    });
    const reply = await handler(req, body);
    res.writeHead(reply.status ?? 200, {
      "content-type": "application/json",
      ...(reply.headers ?? {}),
    });
    if (reply.raw !== undefined) {
      res.end(Buffer.from(reply.raw));
      return;
    }
    res.end(reply.body === undefined ? "" : JSON.stringify(reply.body));
  });
  servers.push(server);
  await new Promise<void>((resolve) => {
    server.listen(0, "127.0.0.1", resolve);
  });
  const address = server.address() as AddressInfo;
  return {
    baseUrl: `http://127.0.0.1:${address.port}`,
    requests,
  };
}

afterEach(async () => {
  await Promise.all(
    servers.splice(0).map(
      (server) =>
        new Promise<void>((resolve) => {
          server.close(() => resolve());
        }),
    ),
  );
});

describe("image endpoints", () => {
  test("check sends a URL, the API key and image options", async () => {
    const seen = await withServer(() => ({
      body: { status: "ok", message: "success", nsfwPic: true, nsfwText: false },
    }));
    const client = new Client({
      baseUrl: seen.baseUrl,
      apiKey: "secret",
      retries: 0,
    });
    const result = await client.check("https://example.com/a.jpg", {
      sensitivity: 1.5,
      policy: "strict",
    });
    expect(result).toEqual({
      status: "ok",
      message: "success",
      nsfwPic: true,
      nsfwText: false,
    });
    expect(seen.requests[0].path).toBe("/pic/check");
    expect(seen.requests[0].headers["x-api-key"]).toBe("secret");
    expect(JSON.parse(seen.requests[0].body.toString())).toEqual({
      url: "https://example.com/a.jpg",
      sensitivity: 1.5,
      policy: "strict",
    });
  });

  test("analyze parses reasons and tolerates missing optional fields", async () => {
    const seen = await withServer(() => ({
      body: {
        verdict: "explicit",
        nsfw: 0.91,
        policy: "strict",
        labels: { drawings: 0, hentai: 0, neutral: 0.1, porn: 0.91, sexy: 0.2 },
        detections: [
          { label: "EXPOSED", score: 0.9, box: { x: 1, y: 2, w: 3, h: 4 } },
        ],
        reasons: [
          {
            rule: "label",
            label: "porn",
            score: 0.91,
            threshold: 0.5,
            verdict: "explicit",
          },
        ],
        elapsedMs: 42,
      },
    }));
    const client = new Client({ baseUrl: seen.baseUrl });
    const analysis = await client.analyze(new Uint8Array([1, 2, 3]), {
      filename: "a.jpg",
      policy: "strict",
    });
    expect(analysis.verdict).toBe("explicit");
    expect(analysis.reasons[0]).toEqual({
      rule: "label",
      label: "porn",
      score: 0.91,
      threshold: 0.5,
      verdict: "explicit",
    });
    expect(analysis.models).toEqual([]);
    expect(JSON.parse(seen.requests[0].body.toString())).toEqual({
      base64: "AQID",
      filename: "a.jpg",
      policy: "strict",
    });
  });

  test("upload sends raw bytes and query options", async () => {
    const seen = await withServer(() => ({
      body: { status: "ok", message: "success", nsfwPic: false, nsfwText: false },
    }));
    const client = new Client({ baseUrl: seen.baseUrl });
    await client.upload(new Uint8Array([9, 8]), {
      sensitivity: 2,
      policy: "lenient",
    });
    expect(seen.requests[0].path).toBe(
      "/pic/upload?sensitivity=2&policy=lenient",
    );
    expect(seen.requests[0].body).toEqual(Buffer.from([9, 8]));
  });

  test("annotate returns bytes and rejects an out-of-range width", async () => {
    const seen = await withServer(() => ({
      raw: new Uint8Array([137, 80, 78, 71]),
      headers: { "content-type": "image/png" },
    }));
    const client = new Client({ baseUrl: seen.baseUrl });
    const bytes = await client.annotate("https://example.com/a.jpg", {
      maxWidth: 640,
      format: "jpeg",
    });
    expect(Array.from(bytes)).toEqual([137, 80, 78, 71]);
    expect(JSON.parse(seen.requests[0].body.toString())).toMatchObject({
      url: "https://example.com/a.jpg",
      maxWidth: 640,
      format: "jpeg",
    });
    await expect(
      client.annotate("https://example.com/a.jpg", { maxWidth: 100 }),
    ).rejects.toBeInstanceOf(RangeError);
  });

  test("censor returns bytes and rejects bad options", async () => {
    const seen = await withServer(() => ({
      raw: new Uint8Array([137, 80, 78, 71]),
      headers: { "content-type": "image/png" },
    }));
    const client = new Client({ baseUrl: seen.baseUrl });
    const bytes = await client.censor("https://example.com/a.jpg", {
      mode: "pixelate",
      scope: "detections",
      strength: 80,
      padding: 5,
      maxWidth: 640,
      format: "jpeg",
    });
    expect(Array.from(bytes)).toEqual([137, 80, 78, 71]);
    expect(JSON.parse(seen.requests[0].body.toString())).toEqual({
      url: "https://example.com/a.jpg",
      mode: "pixelate",
      scope: "detections",
      strength: 80,
      padding: 5,
      maxWidth: 640,
      format: "jpeg",
    });
    await expect(
      client.censor("https://example.com/a.jpg", { mode: "gif" as never }),
    ).rejects.toBeInstanceOf(RangeError);
    await expect(
      client.censor("https://example.com/a.jpg", { scope: "regions" as never }),
    ).rejects.toBeInstanceOf(RangeError);
    await expect(
      client.censor("https://example.com/a.jpg", { strength: 0 }),
    ).rejects.toBeInstanceOf(RangeError);
    await expect(
      client.censor("https://example.com/a.jpg", { strength: 101 }),
    ).rejects.toBeInstanceOf(RangeError);
    await expect(
      client.censor("https://example.com/a.jpg", { padding: -1 }),
    ).rejects.toBeInstanceOf(RangeError);
    await expect(
      client.censor("https://example.com/a.jpg", { padding: 51 }),
    ).rejects.toBeInstanceOf(RangeError);
    await expect(
      client.censor("https://example.com/a.jpg", { maxWidth: 10 }),
    ).rejects.toBeInstanceOf(RangeError);
    await expect(
      client.censor("https://example.com/a.jpg", { maxWidth: 9000 }),
    ).rejects.toBeInstanceOf(RangeError);
    await expect(
      client.censor("https://example.com/a.jpg", { format: "gif" as never }),
    ).rejects.toBeInstanceOf(RangeError);
    expect(seen.requests).toHaveLength(1);
  });
});

describe("retries and errors", () => {
  test("retries a rate limit and then succeeds", async () => {
    let calls = 0;
    const seen = await withServer(() => {
      calls += 1;
      return calls === 1
        ? {
            status: 429,
            body: { errorMessage: "slow down" },
            headers: { "retry-after": "0" },
          }
        : {
            body: {
              status: "ok",
              message: "success",
              nsfwPic: true,
              nsfwText: false,
            },
          };
    });
    const client = new Client({ baseUrl: seen.baseUrl, retries: 1 });
    const result = await client.check("https://example.com/a.jpg");
    expect(result.nsfwPic).toBe(true);
    expect(calls).toBe(2);
  });

  test("retries a malformed Retry-After and then fails as rate limited", async () => {
    let calls = 0;
    const seen = await withServer(() => {
      calls += 1;
      return {
        status: 429,
        body: { errorMessage: "slow down" },
        headers: { "retry-after": "soon" },
      };
    });
    const client = new Client({ baseUrl: seen.baseUrl, retries: 1 });
    await expect(
      client.check("https://example.com/a.jpg"),
    ).rejects.toBeInstanceOf(RateLimitError);
    expect(calls).toBe(2);
  });

  test("maps a non-JSON error body to a typed error", async () => {
    const seen = await withServer(() => ({
      status: 502,
      headers: { "content-type": "text/html" },
    }));
    const client = new Client({ baseUrl: seen.baseUrl, retries: 0 });
    await expect(
      client.check("https://example.com/a.jpg"),
    ).rejects.toMatchObject({
      name: "NSFWSherlockError",
      statusCode: 502,
      message: "HTTP 502",
    });
  });
});

describe("batch and jobs", () => {
  test("batch keeps successes and failures in order", async () => {
    const seen = await withServer(() => ({
      body: {
        status: "ok",
        message: "success",
        results: [
          { status: "ok", message: "success", nsfwPic: true, nsfwText: false },
          { status: "FAIL", hasError: true, errorMessage: "bad image" },
        ],
      },
    }));
    const client = new Client({ baseUrl: seen.baseUrl });
    const items: BatchItem[] = await client.batch([
      new Uint8Array([1]),
      new Uint8Array([2]),
    ]);
    expect(items[0].check?.nsfwPic).toBe(true);
    expect(items[1].error?.errorMessage).toBe("bad image");
    expect(seen.requests[0].path).toBe("/pic/batch");
  });

  test("submitVideo sends multipart fields", async () => {
    const seen = await withServer(() => ({
      status: 202,
      body: {
        status: "ok",
        message: "success",
        job: {
          id: "j1",
          kind: "video",
          state: "queued",
          createdAt: "2026-12-04T12:00:00Z",
        },
      },
    }));
    const client = new Client({ baseUrl: seen.baseUrl });
    const job = await client.submitVideo(new Uint8Array([1, 2, 3]), "clip.mp4", {
      sensitivity: 1.5,
      policy: "strict",
      callbackUrl: "https://example.com/hook",
    });
    expect(job.id).toBe("j1");
    expect(seen.requests[0].headers["content-type"]).toMatch(
      /^multipart\/form-data; boundary=/,
    );
    const body = seen.requests[0].body.toString("latin1");
    expect(body).toContain('name="file"; filename="clip.mp4"');
    expect(body).toContain('name="sensitivity"');
    expect(body).toContain("1.5");
    expect(body).toContain('name="policy"');
    expect(body).toContain("strict");
    expect(body).toContain('name="callbackUrl"');
  });

  test("listJobs sends filters and parses counts", async () => {
    const seen = await withServer(() => ({
      body: {
        status: "ok",
        message: "success",
        jobs: [],
        counts: { queued: 1, done: 2 },
      },
    }));
    const client = new Client({ baseUrl: seen.baseUrl });
    const list = await client.listJobs({ state: "queued", limit: 5 });
    expect(seen.requests[0].path).toBe("/jobs?state=queued&limit=5");
    expect(list.counts).toEqual({ queued: 1, done: 2 });
  });

  test("cancelJob returns the status document", async () => {
    const seen = await withServer(() => ({
      body: { status: "ok", message: "success" },
    }));
    const client = new Client({ baseUrl: seen.baseUrl });
    await expect(client.cancelJob("j1")).resolves.toEqual({
      status: "ok",
      message: "success",
    });
    expect(seen.requests[0].method).toBe("DELETE");
  });

  test("openapi returns the document", async () => {
    const seen = await withServer(() => ({
      body: { openapi: "3.1.0", info: { version: "1.6.8" } },
    }));
    const client = new Client({ baseUrl: seen.baseUrl });
    const document = await client.openapi();
    expect(document.openapi).toBe("3.1.0");
    expect(seen.requests[0].path).toBe("/openapi.json");
  });
});

describe("video and multipart parity", () => {
  test("videoCheck sends multipart and parses the result", async () => {
    const seen = await withServer(() => ({
      body: {
        status: "ok",
        message: "success",
        summary: {
          verdict: "explicit",
          nsfw: 0.9,
          framesAnalyzed: 1,
          explicitFrames: 1,
          suggestiveFrames: 0,
          worstFrame: { index: 1, timeMs: 0, verdict: "explicit", nsfw: 0.9 },
          sampledFps: 1,
          earlyExit: true,
          elapsedMs: 42,
        },
        frames: [
          { index: 1, timeMs: 0, analysis: { verdict: "explicit", nsfw: 0.9 } },
        ],
      },
    }));
    const client = new Client({ baseUrl: seen.baseUrl });
    const result = await client.videoCheck(new Uint8Array([1, 2, 3]), "clip.mp4", {
      sensitivity: 1.5,
      policy: "strict",
    });
    expect(result.summary.verdict).toBe("explicit");
    expect(result.summary.worstFrame?.index).toBe(1);
    expect(result.frames[0].analysis.nsfw).toBe(0.9);
    expect(seen.requests[0].path).toBe("/video/check");
    expect(seen.requests[0].headers["content-type"]).toMatch(
      /^multipart\/form-data; boundary=/,
    );
    const body = seen.requests[0].body.toString("latin1");
    expect(body).toContain('name="file"; filename="clip.mp4"');
    expect(body).toContain('name="sensitivity"');
    expect(body).toContain("1.5");
    expect(body).toContain('name="policy"');
    expect(body).toContain("strict");
  });

  test("batchMultipart sends local files and shared options", async () => {
    const seen = await withServer(() => ({
      body: {
        status: "ok",
        message: "success",
        results: [
          { status: "ok", message: "success", nsfwPic: false, nsfwText: false },
        ],
      },
    }));
    const client = new Client({ baseUrl: seen.baseUrl });
    const results = await client.batchMultipart(
      [new Uint8Array([1]), new Uint8Array([2])],
      { filenames: ["a.jpg", "b.jpg"], sensitivity: 2, policy: "lenient" },
    );
    expect(results[0].check?.nsfwPic).toBe(false);
    const body = seen.requests[0].body.toString("latin1");
    expect(body.match(/name="file"/g)).toHaveLength(2);
    expect(body).toContain('filename="a.jpg"');
    expect(body).toContain('filename="b.jpg"');
    expect(body).toContain('name="sensitivity"');
    expect(body).toContain("2");
    expect(body).toContain('name="policy"');
    expect(body).toContain("lenient");
  });

  test("waitJob polls until a terminal state", async () => {
    let calls = 0;
    const seen = await withServer(() => {
      calls += 1;
      return {
        body: {
          status: "ok",
          message: "success",
          job: {
            id: "j1",
            kind: "batch",
            state: calls === 1 ? "queued" : "done",
            createdAt: "now",
          },
        },
      };
    });
    const client = new Client({ baseUrl: seen.baseUrl });
    const job = await client.waitJob("j1", { timeoutMs: 1000, pollIntervalMs: 1 });
    expect(job.state).toBe("done");
    expect(calls).toBe(2);
  });

  test("waitJob rejects on timeout", async () => {
    const seen = await withServer(() => ({
      body: {
        status: "ok",
        message: "success",
        job: { id: "j1", kind: "batch", state: "queued", createdAt: "now" },
      },
    }));
    const client = new Client({ baseUrl: seen.baseUrl });
    await expect(
      client.waitJob("j1", { timeoutMs: 5, pollIntervalMs: 1 }),
    ).rejects.toThrow("timed out waiting for job j1");
  });
});
