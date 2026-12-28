import {
  isRecord,
  parseAnalysis,
  parseCheck,
  parseErrorResult,
  parseJob,
  parseJobList,
  parseLabelsResult,
  parseStatusResult,
  parseVideoResult,
  type Analysis,
  type CheckResult,
  type ErrorResult,
  type Job,
  type JobList,
  type LabelsResult,
  type StatusResult,
  type VideoResult,
} from "./models.js";

export type ImageInput = Uint8Array | string;

export interface ClientOptions {
  baseUrl?: string;
  apiKey?: string;
  timeout?: number;
  retries?: number;
}

export interface ImageOptions {
  filename?: string;
  sensitivity?: number;
  policy?: string;
}

export interface AnnotateOptions extends ImageOptions {
  maxWidth?: number;
  format?: "png" | "jpeg" | "jpg";
}

export interface CensorOptions extends AnnotateOptions {
  mode?: "blur" | "pixelate" | "black";
  scope?: "auto" | "detections" | "image";
  strength?: number;
  padding?: number;
}

export interface BatchOptions {
  sensitivity?: number;
  policy?: string;
}

export interface JobSubmitOptions extends BatchOptions {
  callbackUrl?: string;
}

export interface ListJobsOptions {
  state?: string;
  limit?: number;
}

export interface MultipartBatchOptions extends BatchOptions {
  filenames?: string[];
}

export interface WaitJobOptions {
  timeoutMs?: number;
  pollIntervalMs?: number;
}

export interface BatchItem {
  check?: CheckResult;
  error?: ErrorResult;
}

const RETRY_STATUSES = new Set([429, 500, 502, 503, 504]);
const USER_AGENT = "nsfw-sherlock-typescript/0.2.0";
const DEFAULT_BASE_URL = "http://localhost:4000";
const DEFAULT_TIMEOUT_MS = 30_000;
const DEFAULT_RETRIES = 2;
const MAX_RETRY_DELAY_SECONDS = 10;

export class NSFWSherlockError extends Error {
  readonly statusCode?: number;
  readonly payload: Record<string, unknown>;

  constructor(
    message: string,
    options: { statusCode?: number; payload?: Record<string, unknown> } = {},
  ) {
    super(message);
    this.name = "NSFWSherlockError";
    this.statusCode = options.statusCode;
    this.payload = options.payload ?? {};
  }
}

export class RateLimitError extends NSFWSherlockError {
  constructor(
    message: string,
    options: { statusCode?: number; payload?: Record<string, unknown> } = {},
  ) {
    super(message, options);
    this.name = "RateLimitError";
  }
}

export class Client {
  private readonly baseUrl: string;
  private readonly apiKey?: string;
  private readonly timeoutMs: number;
  private readonly retries: number;

  constructor(options: ClientOptions = {}) {
    if (options.retries !== undefined && options.retries < 0) {
      throw new RangeError("retries must not be negative");
    }
    if (options.timeout !== undefined && options.timeout <= 0) {
      throw new RangeError("timeout must be positive");
    }
    this.baseUrl = (options.baseUrl ?? DEFAULT_BASE_URL).replace(/\/+$/, "");
    this.apiKey = options.apiKey;
    this.timeoutMs = options.timeout ?? DEFAULT_TIMEOUT_MS;
    this.retries = options.retries ?? DEFAULT_RETRIES;
  }

  async check(source: ImageInput, options: ImageOptions = {}): Promise<CheckResult> {
    const response = await this.postJSON("/pic/check", this.imagePayload(source, options));
    return parseCheck(await this.document(response));
  }

  async labels(source: ImageInput, options: ImageOptions = {}): Promise<LabelsResult> {
    const response = await this.postJSON("/pic/labels", this.imagePayload(source, options));
    return parseLabelsResult(await this.document(response));
  }

  async analyze(source: ImageInput, options: ImageOptions = {}): Promise<Analysis> {
    const response = await this.postJSON("/pic/analyze", this.imagePayload(source, options));
    return parseAnalysis(await this.document(response));
  }

  async annotate(source: ImageInput, options: AnnotateOptions = {}): Promise<Uint8Array> {
    const maxWidth = options.maxWidth ?? 1280;
    if (!Number.isInteger(maxWidth) || maxWidth < 320 || maxWidth > 4096) {
      throw new RangeError("maxWidth must be between 320 and 4096");
    }
    const format = options.format ?? "png";
    if (format !== "png" && format !== "jpeg" && format !== "jpg") {
      throw new RangeError("format must be png or jpeg");
    }
    const payload = this.imagePayload(source, options);
    payload.maxWidth = maxWidth;
    payload.format = format === "jpg" ? "jpeg" : format;
    const response = await this.postJSON("/pic/annotate", payload);
    return new Uint8Array(await response.arrayBuffer());
  }

  async censor(source: ImageInput, options: CensorOptions = {}): Promise<Uint8Array> {
    const maxWidth = options.maxWidth ?? 1280;
    if (!Number.isInteger(maxWidth) || maxWidth < 320 || maxWidth > 4096) {
      throw new RangeError("maxWidth must be between 320 and 4096");
    }
    const format = options.format ?? "png";
    if (format !== "png" && format !== "jpeg" && format !== "jpg") {
      throw new RangeError("format must be png or jpeg");
    }
    const mode = options.mode ?? "blur";
    if (mode !== "blur" && mode !== "pixelate" && mode !== "black") {
      throw new RangeError("mode must be blur, pixelate or black");
    }
    const scope = options.scope ?? "auto";
    if (scope !== "auto" && scope !== "detections" && scope !== "image") {
      throw new RangeError("scope must be auto, detections or image");
    }
    const strength = options.strength ?? 50;
    if (!Number.isInteger(strength) || strength < 1 || strength > 100) {
      throw new RangeError("strength must be between 1 and 100");
    }
    const padding = options.padding ?? 10;
    if (!Number.isInteger(padding) || padding < 0 || padding > 50) {
      throw new RangeError("padding must be between 0 and 50");
    }
    const payload = this.imagePayload(source, options);
    payload.mode = mode;
    payload.scope = scope;
    payload.strength = strength;
    payload.padding = padding;
    payload.maxWidth = maxWidth;
    payload.format = format === "jpg" ? "jpeg" : format;
    const response = await this.postJSON("/pic/censor", payload);
    return new Uint8Array(await response.arrayBuffer());
  }

  async upload(data: Uint8Array, options: BatchOptions = {}): Promise<CheckResult> {
    const query = queryString({
      sensitivity: options.sensitivity,
      policy: options.policy,
    });
    this.validateSensitivity(options.sensitivity);
    const response = await this.request("POST", `/pic/upload${query}`, {
      method: "POST",
      body: data,
      headers: { "Content-Type": "application/octet-stream" },
    });
    return parseCheck(await this.document(response));
  }

  async batch(sources: ImageInput[], options: BatchOptions = {}): Promise<BatchItem[]> {
    if (sources.length === 0) {
      throw new RangeError("sources must not be empty");
    }
    const images = sources.map((source) => this.imagePayload(source, options));
    const response = await this.postJSON("/pic/batch", { images });
    return this.batchResults(await this.document(response));
  }

  async batchMultipart(
    sources: Uint8Array[],
    options: MultipartBatchOptions = {},
  ): Promise<BatchItem[]> {
    if (sources.length === 0) {
      throw new RangeError("sources must not be empty");
    }
    if (options.filenames !== undefined && options.filenames.length !== sources.length) {
      throw new RangeError("filenames must match the number of sources");
    }
    this.validateSensitivity(options.sensitivity);
    const form = new FormData();
    if (options.sensitivity !== undefined) {
      form.append("sensitivity", String(options.sensitivity));
    }
    if (options.policy) {
      form.append("policy", options.policy);
    }
    sources.forEach((source, index) => {
      const filename = options.filenames?.[index] ?? `image-${index}`;
      form.append(
        "file",
        new Blob([source], { type: "application/octet-stream" }),
        filename,
      );
    });
    const response = await this.request("POST", "/pic/batch", {
      method: "POST",
      body: form,
    });
    return this.batchResults(await this.document(response));
  }

  async submitBatch(sources: ImageInput[], options: JobSubmitOptions = {}): Promise<Job> {
    if (sources.length === 0) {
      throw new RangeError("sources must not be empty");
    }
    const payload: Record<string, unknown> = {
      images: sources.map((source) => this.imagePayload(source, options)),
    };
    if (options.callbackUrl) {
      payload.callbackUrl = options.callbackUrl;
    }
    return this.jobFrom(await this.postJSON("/jobs", payload));
  }

  async videoCheck(
    data: Uint8Array,
    filename: string,
    options: BatchOptions = {},
  ): Promise<VideoResult> {
    this.validateSensitivity(options.sensitivity);
    const response = await this.request("POST", "/video/check", {
      method: "POST",
      body: this.videoForm(data, filename, options),
    });
    return parseVideoResult(await this.document(response));
  }

  async submitVideo(
    data: Uint8Array,
    filename: string,
    options: JobSubmitOptions = {},
  ): Promise<Job> {
    this.validateSensitivity(options.sensitivity);
    const response = await this.request("POST", "/jobs", {
      method: "POST",
      body: this.videoForm(data, filename, options, options.callbackUrl),
    });
    return this.jobFrom(response);
  }

  async getJob(jobId: string): Promise<Job> {
    const response = await this.request("GET", `/jobs/${encodeURIComponent(jobId)}`);
    return this.jobFrom(response);
  }

  async waitJob(jobId: string, options: WaitJobOptions = {}): Promise<Job> {
    const timeoutMs = options.timeoutMs ?? 30_000;
    const pollIntervalMs = options.pollIntervalMs ?? 100;
    if (timeoutMs <= 0 || pollIntervalMs <= 0) {
      throw new RangeError("timeoutMs and pollIntervalMs must be positive");
    }
    const deadline = Date.now() + timeoutMs;
    for (;;) {
      const job = await this.getJob(jobId);
      if (job.state === "done" || job.state === "failed" || job.state === "canceled") {
        return job;
      }
      const remaining = deadline - Date.now();
      if (remaining <= 0) {
        throw new NSFWSherlockError(`timed out waiting for job ${jobId}`);
      }
      await sleep(Math.min(pollIntervalMs, remaining));
    }
  }

  async listJobs(options: ListJobsOptions = {}): Promise<JobList> {
    const query = queryString({ state: options.state, limit: options.limit });
    const response = await this.request("GET", `/jobs${query}`);
    return parseJobList(await this.document(response));
  }

  async cancelJob(jobId: string): Promise<StatusResult> {
    const response = await this.request("DELETE", `/jobs/${encodeURIComponent(jobId)}`);
    return parseStatusResult(await this.document(response));
  }

  async openapi(): Promise<Record<string, unknown>> {
    const response = await this.request("GET", "/openapi.json");
    return this.document(response);
  }

  private batchResults(document: Record<string, unknown>): BatchItem[] {
    const results = Array.isArray(document.results) ? document.results : [];
    return results.filter(isRecord).map((item) =>
      item.hasError === true || item.status === "FAIL"
        ? { error: parseErrorResult(item) }
        : { check: parseCheck(item) },
    );
  }

  private videoForm(
    data: Uint8Array,
    filename: string,
    options: BatchOptions,
    callbackUrl?: string,
  ): FormData {
    const form = new FormData();
    if (callbackUrl) {
      form.append("callbackUrl", callbackUrl);
    }
    if (options.sensitivity !== undefined) {
      form.append("sensitivity", String(options.sensitivity));
    }
    if (options.policy) {
      form.append("policy", options.policy);
    }
    form.append(
      "file",
      new Blob([data], { type: "application/octet-stream" }),
      filename,
    );
    return form;
  }

  private imagePayload(source: ImageInput, options: ImageOptions): Record<string, unknown> {
    const payload: Record<string, unknown> = {};
    if (typeof source === "string") {
      payload.url = source;
    } else if (source instanceof Uint8Array) {
      payload.base64 = Buffer.from(source).toString("base64");
      if (options.filename) {
        payload.filename = options.filename;
      }
    } else {
      throw new TypeError("source must be a URL string or Uint8Array");
    }
    if (options.sensitivity !== undefined) {
      this.validateSensitivity(options.sensitivity);
      payload.sensitivity = options.sensitivity;
    }
    if (options.policy) {
      payload.policy = options.policy;
    }
    return payload;
  }

  private validateSensitivity(sensitivity: number | undefined): void {
    if (sensitivity === undefined) {
      return;
    }
    if (!Number.isFinite(sensitivity) || sensitivity < 0.1 || sensitivity > 10) {
      throw new RangeError("sensitivity must be between 0.1 and 10");
    }
  }

  private postJSON(path: string, payload: unknown): Promise<Response> {
    return this.request("POST", path, {
      method: "POST",
      body: JSON.stringify(payload),
      headers: { "Content-Type": "application/json" },
    });
  }

  private async request(
    method: string,
    path: string,
    init: RequestInit = {},
  ): Promise<Response> {
    let attempt = 0;
    for (;;) {
      const headers = new Headers(init.headers);
      headers.set("Accept", "application/json");
      headers.set("User-Agent", USER_AGENT);
      if (this.apiKey) {
        headers.set("X-API-Key", this.apiKey);
      }
      const response = await fetch(`${this.baseUrl}${path}`, {
        ...init,
        method,
        headers,
        signal: AbortSignal.timeout(this.timeoutMs),
      });
      if (!RETRY_STATUSES.has(response.status) || attempt >= this.retries) {
        if (response.status >= 400) {
          await this.raise(response);
        }
        return response;
      }
      await response.body?.cancel();
      await sleep(this.retryDelay(response, attempt));
      attempt += 1;
    }
  }

  private retryDelay(response: Response, attempt: number): number {
    const retryAfter = response.headers.get("Retry-After");
    if (retryAfter !== null) {
      const seconds = Number(retryAfter);
      if (Number.isFinite(seconds) && seconds >= 0) {
        return Math.min(seconds, MAX_RETRY_DELAY_SECONDS) * 1000;
      }
    }
    return Math.min(0.5 * 2 ** attempt, MAX_RETRY_DELAY_SECONDS) * 1000;
  }

  private async raise(response: Response): Promise<never> {
    const raw = await response.text();
    let payload: Record<string, unknown> = {};
    let message = `HTTP ${response.status}`;
    if (raw) {
      try {
        const parsed: unknown = JSON.parse(raw);
        if (isRecord(parsed)) {
          payload = parsed;
          if (typeof parsed.errorMessage === "string" && parsed.errorMessage) {
            message = parsed.errorMessage;
          }
        }
      } catch {
        // A non-JSON body keeps the status message.
      }
    }
    if (response.status === 429) {
      throw new RateLimitError(message, {
        statusCode: response.status,
        payload,
      });
    }
    throw new NSFWSherlockError(message, {
      statusCode: response.status,
      payload,
    });
  }

  private async document(response: Response): Promise<Record<string, unknown>> {
    let parsed: unknown;
    try {
      parsed = await response.json();
    } catch {
      throw new NSFWSherlockError("the server returned invalid JSON", {
        statusCode: response.status,
      });
    }
    if (!isRecord(parsed)) {
      throw new NSFWSherlockError("the server returned a non-object response", {
        statusCode: response.status,
      });
    }
    return parsed;
  }

  private async jobFrom(response: Response): Promise<Job> {
    const document = await this.document(response);
    if (!isRecord(document.job)) {
      throw new NSFWSherlockError("the server returned no job");
    }
    return parseJob(document.job);
  }
}

function queryString(
  params: Record<string, string | number | undefined>,
): string {
  const search = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== "") {
      search.set(key, String(value));
    }
  }
  const encoded = search.toString();
  return encoded ? `?${encoded}` : "";
}

function sleep(milliseconds: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, milliseconds));
}
