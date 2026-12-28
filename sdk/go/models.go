package nsfwsherlock

import "encoding/json"

// Box is a detection box in source-image pixels.
type Box struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// Detection is one explicit or suggestive region.
type Detection struct {
	Label string  `json:"label"`
	Score float64 `json:"score"`
	Box   Box     `json:"box"`
}

// Reason is one rule that supported the verdict.
type Reason struct {
	Rule      string  `json:"rule"`
	Label     string  `json:"label"`
	Score     float64 `json:"score"`
	Threshold float64 `json:"threshold"`
	Verdict   string  `json:"verdict"`
}

// Labels are the legacy five-label classifier scores.
type Labels struct {
	Drawings float64 `json:"drawings"`
	Hentai   float64 `json:"hentai"`
	Neutral  float64 `json:"neutral"`
	Porn     float64 `json:"porn"`
	Sexy     float64 `json:"sexy"`
}

// ClassifierOutput is one classifier's raw scores.
type ClassifierOutput struct {
	Model  string             `json:"model"`
	Scores map[string]float64 `json:"scores"`
}

// ModelInfo describes a model used for the analysis.
type ModelInfo struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	SHA256 string `json:"sha256"`
}

// Analysis is the full result of /pic/analyze or a video frame.
type Analysis struct {
	Verdict    string            `json:"verdict"`
	NSFW       float64           `json:"nsfw"`
	Labels     Labels            `json:"labels"`
	Photo      *ClassifierOutput `json:"photo,omitempty"`
	Anime      *ClassifierOutput `json:"anime,omitempty"`
	Detections []Detection       `json:"detections"`
	Reasons    []Reason          `json:"reasons"`
	Models     []ModelInfo       `json:"models"`
	ElapsedMs  int64             `json:"elapsedMs"`
	Policy     string            `json:"policy"`
	Frames     *int              `json:"frames,omitempty"`
	Frame      *int              `json:"frame,omitempty"`
}

// CheckResult is the legacy boolean check.
type CheckResult struct {
	NSFWPic  bool   `json:"nsfwPic"`
	NSFWText bool   `json:"nsfwText"`
	Status   string `json:"status"`
	Message  string `json:"message"`
}

// LabelsResult is the legacy five-label response.
type LabelsResult struct {
	Drawings float64 `json:"drawings"`
	Hentai   float64 `json:"hentai"`
	Neutral  float64 `json:"neutral"`
	Porn     float64 `json:"porn"`
	Sexy     float64 `json:"sexy"`
	NSFWText bool    `json:"nsfwText"`
	Status   string  `json:"status"`
	Message  string  `json:"message"`
}

// ErrorResult is one failed item in a batch.
type ErrorResult struct {
	Status       string `json:"status"`
	HasError     bool   `json:"hasError"`
	ErrorMessage string `json:"errorMessage"`
}

// Job is a background batch or video job.
type Job struct {
	ID         string          `json:"id"`
	Kind       string          `json:"kind"`
	State      string          `json:"state"`
	Result     json.RawMessage `json:"result,omitempty"`
	Error      string          `json:"error,omitempty"`
	CreatedAt  string          `json:"createdAt"`
	FinishedAt string          `json:"finishedAt,omitempty"`
}

// JobList is a page of kept jobs.
type JobList struct {
	Jobs    []Job          `json:"jobs"`
	Counts  map[string]int `json:"counts"`
	Status  string         `json:"status"`
	Message string         `json:"message"`
}

// VideoWorstFrame is the frame that produced the strongest video verdict.
type VideoWorstFrame struct {
	Index   int     `json:"index"`
	TimeMs  int64   `json:"timeMs"`
	Verdict string  `json:"verdict"`
	NSFW    float64 `json:"nsfw"`
}

// VideoSummary contains aggregate results for a sampled video.
type VideoSummary struct {
	Verdict          string           `json:"verdict"`
	NSFW             float64          `json:"nsfw"`
	FramesAnalyzed   int              `json:"framesAnalyzed"`
	ExplicitFrames   int              `json:"explicitFrames"`
	SuggestiveFrames int              `json:"suggestiveFrames"`
	WorstFrame       *VideoWorstFrame `json:"worstFrame,omitempty"`
	SampledFPS       float64          `json:"sampledFps,omitempty"`
	EarlyExit        bool             `json:"earlyExit,omitempty"`
	ElapsedMs        int64            `json:"elapsedMs"`
}

// VideoFrame is one sampled frame and its analysis.
type VideoFrame struct {
	Index    int      `json:"index"`
	TimeMs   int64    `json:"timeMs"`
	Analysis Analysis `json:"analysis"`
}

// VideoResult is the response from /video/check.
type VideoResult struct {
	Status  string       `json:"status"`
	Message string       `json:"message"`
	Summary VideoSummary `json:"summary"`
	Frames  []VideoFrame `json:"frames"`
}

// StatusResult is an operation acknowledgement.
type StatusResult struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

// BatchItem is one batch result, either a check or an error.
type BatchItem struct {
	Check *CheckResult
	Err   *ErrorResult
}

// Image is one image input. Set URL, or Data with an optional Filename.
type Image struct {
	Data     []byte
	URL      string
	Filename string
}

// FromBytes returns an image backed by in-memory bytes.
func FromBytes(data []byte) Image {
	return Image{Data: data}
}

// FromURL returns an image backed by a remote URL.
func FromURL(rawURL string) Image {
	return Image{URL: rawURL}
}
