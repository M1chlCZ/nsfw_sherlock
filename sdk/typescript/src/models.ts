export interface Box {
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface Detection {
  label: string;
  score: number;
  box: Box;
}

export interface Reason {
  rule: string;
  label: string;
  score: number;
  threshold: number;
  verdict: string;
}

export interface Labels {
  drawings: number;
  hentai: number;
  neutral: number;
  porn: number;
  sexy: number;
}

export interface ClassifierOutput {
  model: string;
  scores: Record<string, number>;
}

export interface ModelInfo {
  id: string;
  kind: string;
  sha256: string;
}

export interface Analysis {
  verdict: string;
  nsfw: number;
  labels: Labels;
  photo?: ClassifierOutput;
  anime?: ClassifierOutput;
  detections: Detection[];
  reasons: Reason[];
  models: ModelInfo[];
  elapsedMs: number;
  policy: string;
  frames?: number;
  frame?: number;
}

export interface CheckResult {
  nsfwPic: boolean;
  nsfwText: boolean;
  status: string;
  message: string;
}

export interface LabelsResult extends Labels {
  nsfwText: boolean;
  status: string;
  message: string;
}

export interface ErrorResult {
  status: string;
  hasError: boolean;
  errorMessage: string;
}

export interface Job {
  id: string;
  kind: string;
  state: string;
  result?: unknown;
  error?: string;
  createdAt: string;
  finishedAt?: string;
}

export interface JobList {
  jobs: Job[];
  counts: Record<string, number>;
  status: string;
  message: string;
}

export interface VideoWorstFrame {
  index: number;
  timeMs: number;
  verdict: string;
  nsfw: number;
}

export interface VideoSummary {
  verdict: string;
  nsfw: number;
  framesAnalyzed: number;
  explicitFrames: number;
  suggestiveFrames: number;
  worstFrame?: VideoWorstFrame;
  sampledFps?: number;
  earlyExit: boolean;
  elapsedMs: number;
}

export interface VideoFrame {
  index: number;
  timeMs: number;
  analysis: Analysis;
}

export interface VideoResult {
  status: string;
  message: string;
  summary: VideoSummary;
  frames: VideoFrame[];
}

export interface StatusResult {
  status: string;
  message: string;
}

export function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function number(value: unknown, fallback = 0): number {
  const parsed = typeof value === "number" ? value : Number(value);
  return Number.isFinite(parsed) ? parsed : fallback;
}

function integer(value: unknown): number | undefined {
  const parsed = number(value, Number.NaN);
  return Number.isFinite(parsed) ? Math.trunc(parsed) : undefined;
}

function text(value: unknown, fallback = ""): string {
  return typeof value === "string" ? value : fallback;
}

function boolean(value: unknown, fallback = false): boolean {
  return typeof value === "boolean" ? value : fallback;
}

function list(value: unknown): unknown[] {
  return Array.isArray(value) ? value : [];
}

function record(value: unknown): Record<string, unknown> {
  return isRecord(value) ? value : {};
}

export function parseBox(data: Record<string, unknown>): Box {
  return {
    x: number(data.x),
    y: number(data.y),
    w: number(data.w),
    h: number(data.h),
  };
}

export function parseDetection(data: Record<string, unknown>): Detection {
  return {
    label: text(data.label),
    score: number(data.score),
    box: parseBox(record(data.box)),
  };
}

export function parseReason(data: Record<string, unknown>): Reason {
  return {
    rule: text(data.rule),
    label: text(data.label),
    score: number(data.score),
    threshold: number(data.threshold),
    verdict: text(data.verdict),
  };
}

export function parseLabels(data: Record<string, unknown>): Labels {
  return {
    drawings: number(data.drawings),
    hentai: number(data.hentai),
    neutral: number(data.neutral),
    porn: number(data.porn),
    sexy: number(data.sexy),
  };
}

export function parseClassifierOutput(data: Record<string, unknown>): ClassifierOutput {
  const scores = record(data.scores);
  return {
    model: text(data.model),
    scores: Object.fromEntries(
      Object.entries(scores).map(([key, value]) => [key, number(value)]),
    ),
  };
}

export function parseModelInfo(data: Record<string, unknown>): ModelInfo {
  return {
    id: text(data.id),
    kind: text(data.kind),
    sha256: text(data.sha256),
  };
}

export function parseAnalysis(data: Record<string, unknown>): Analysis {
  return {
    verdict: text(data.verdict),
    nsfw: number(data.nsfw),
    labels: parseLabels(record(data.labels)),
    photo: isRecord(data.photo) ? parseClassifierOutput(data.photo) : undefined,
    anime: isRecord(data.anime) ? parseClassifierOutput(data.anime) : undefined,
    detections: list(data.detections)
      .filter(isRecord)
      .map(parseDetection),
    reasons: list(data.reasons).filter(isRecord).map(parseReason),
    models: list(data.models).filter(isRecord).map(parseModelInfo),
    elapsedMs: number(data.elapsedMs),
    policy: text(data.policy),
    frames: integer(data.frames),
    frame: integer(data.frame),
  };
}

export function parseCheck(data: Record<string, unknown>): CheckResult {
  return {
    nsfwPic: boolean(data.nsfwPic),
    nsfwText: boolean(data.nsfwText),
    status: text(data.status),
    message: text(data.message),
  };
}

export function parseLabelsResult(data: Record<string, unknown>): LabelsResult {
  return {
    ...parseLabels(data),
    nsfwText: boolean(data.nsfwText),
    status: text(data.status),
    message: text(data.message),
  };
}

export function parseErrorResult(data: Record<string, unknown>): ErrorResult {
  return {
    status: text(data.status),
    hasError: data.hasError === undefined ? true : boolean(data.hasError),
    errorMessage: text(data.errorMessage),
  };
}

export function parseJob(data: Record<string, unknown>): Job {
  return {
    id: text(data.id),
    kind: text(data.kind),
    state: text(data.state),
    result: data.result,
    error: text(data.error),
    createdAt: text(data.createdAt),
    finishedAt: text(data.finishedAt) || undefined,
  };
}

export function parseJobList(data: Record<string, unknown>): JobList {
  return {
    jobs: list(data.jobs).filter(isRecord).map(parseJob),
    counts: Object.fromEntries(
      Object.entries(record(data.counts)).map(([key, value]) => [key, number(value)]),
    ),
    status: text(data.status),
    message: text(data.message),
  };
}

export function parseVideoWorstFrame(data: Record<string, unknown>): VideoWorstFrame {
  return {
    index: integer(data.index) ?? 0,
    timeMs: integer(data.timeMs) ?? 0,
    verdict: text(data.verdict),
    nsfw: number(data.nsfw),
  };
}

export function parseVideoSummary(data: Record<string, unknown>): VideoSummary {
  const sampledFps = number(data.sampledFps, Number.NaN);
  return {
    verdict: text(data.verdict),
    nsfw: number(data.nsfw),
    framesAnalyzed: integer(data.framesAnalyzed) ?? 0,
    explicitFrames: integer(data.explicitFrames) ?? 0,
    suggestiveFrames: integer(data.suggestiveFrames) ?? 0,
    worstFrame: isRecord(data.worstFrame) ? parseVideoWorstFrame(data.worstFrame) : undefined,
    sampledFps: Number.isFinite(sampledFps) ? sampledFps : undefined,
    earlyExit: boolean(data.earlyExit),
    elapsedMs: integer(data.elapsedMs) ?? 0,
  };
}

export function parseVideoFrame(data: Record<string, unknown>): VideoFrame {
  return {
    index: integer(data.index) ?? 0,
    timeMs: integer(data.timeMs) ?? 0,
    analysis: parseAnalysis(record(data.analysis)),
  };
}

export function parseVideoResult(data: Record<string, unknown>): VideoResult {
  return {
    status: text(data.status),
    message: text(data.message),
    summary: parseVideoSummary(record(data.summary)),
    frames: list(data.frames).filter(isRecord).map(parseVideoFrame),
  };
}

export function parseStatusResult(data: Record<string, unknown>): StatusResult {
  return {
    status: text(data.status),
    message: text(data.message),
  };
}
