package nsfwsherlock

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultBaseURL         = "http://localhost:4000"
	defaultTimeout         = 30 * time.Second
	defaultRetries         = 2
	defaultMaxWidth        = 1280
	defaultJobWaitTimeout  = 30 * time.Second
	defaultJobPollInterval = 100 * time.Millisecond
	maxRetryDelay          = 10 * time.Second
	userAgent              = "nsfw-sherlock-go/0.2.0"
	sensitivityError       = "sensitivity must be between 0.1 and 10"
)

var retryStatuses = map[int]struct{}{
	http.StatusTooManyRequests:     {},
	http.StatusInternalServerError: {},
	http.StatusBadGateway:          {},
	http.StatusServiceUnavailable:  {},
	http.StatusGatewayTimeout:      {},
}

// Client is a thin client for one NSFW Sherlock server.
type Client struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
	timeout    time.Duration
	retries    int
}

// NewClient returns a client for baseURL.
func NewClient(baseURL string, opts ...Option) *Client {
	client := &Client{
		baseURL:    strings.TrimRight(baseURL, "/"),
		httpClient: http.DefaultClient,
		timeout:    defaultTimeout,
		retries:    defaultRetries,
	}
	for _, option := range opts {
		option(client)
	}
	return client
}

// Check runs the legacy boolean check.
func (c *Client) Check(
	ctx context.Context,
	image Image,
	opts ...CallOption,
) (*CheckResult, error) {
	payload, err := c.imagePayload(image, applyCalls(opts))
	if err != nil {
		return nil, err
	}
	raw, err := c.postJSON(ctx, "/pic/check", payload)
	if err != nil {
		return nil, err
	}
	var result CheckResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return &result, nil
}

// Labels returns the five legacy label probabilities.
func (c *Client) Labels(
	ctx context.Context,
	image Image,
	opts ...CallOption,
) (*LabelsResult, error) {
	payload, err := c.imagePayload(image, applyCalls(opts))
	if err != nil {
		return nil, err
	}
	raw, err := c.postJSON(ctx, "/pic/labels", payload)
	if err != nil {
		return nil, err
	}
	var result LabelsResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return &result, nil
}

// Analyze returns the full verdict, scores, detections and reasons.
func (c *Client) Analyze(
	ctx context.Context,
	image Image,
	opts ...CallOption,
) (*Analysis, error) {
	payload, err := c.imagePayload(image, applyCalls(opts))
	if err != nil {
		return nil, err
	}
	raw, err := c.postJSON(ctx, "/pic/analyze", payload)
	if err != nil {
		return nil, err
	}
	var result Analysis
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return &result, nil
}

// Annotate returns an annotated PNG or JPEG.
func (c *Client) Annotate(
	ctx context.Context,
	image Image,
	opts ...CallOption,
) ([]byte, error) {
	options := applyCalls(opts)
	maxWidth := defaultMaxWidth
	if options.maxWidth != nil {
		maxWidth = *options.maxWidth
	}
	if maxWidth < 320 || maxWidth > 4096 {
		return nil, fmt.Errorf("maxWidth must be between 320 and 4096")
	}
	format := "png"
	if options.imageFormat != "" {
		format = options.imageFormat
	}
	switch format {
	case "png", "jpeg", "jpg":
	default:
		return nil, fmt.Errorf("format must be png or jpeg")
	}
	if format == "jpg" {
		format = "jpeg"
	}
	payload, err := c.imagePayload(image, options)
	if err != nil {
		return nil, err
	}
	payload["maxWidth"] = maxWidth
	payload["format"] = format
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode request: %w", err)
	}
	return c.request(ctx, http.MethodPost, "/pic/annotate", nil, body, "application/json")
}

// Censor returns a redacted PNG or JPEG.
func (c *Client) Censor(
	ctx context.Context,
	image Image,
	opts ...CallOption,
) ([]byte, error) {
	options := applyCalls(opts)
	mode := options.censorMode
	if mode == "" {
		mode = "blur"
	}
	switch mode {
	case "blur", "pixelate", "black":
	default:
		return nil, fmt.Errorf("mode must be blur, pixelate or black")
	}
	scope := options.censorScope
	if scope == "" {
		scope = "auto"
	}
	switch scope {
	case "auto", "detections", "image":
	default:
		return nil, fmt.Errorf("scope must be auto, detections or image")
	}
	strength := 50
	if options.censorStrength != nil {
		strength = *options.censorStrength
	}
	if strength < 1 || strength > 100 {
		return nil, fmt.Errorf("strength must be between 1 and 100")
	}
	padding := 10
	if options.censorPadding != nil {
		padding = *options.censorPadding
	}
	if padding < 0 || padding > 50 {
		return nil, fmt.Errorf("padding must be between 0 and 50")
	}
	maxWidth := defaultMaxWidth
	if options.maxWidth != nil {
		maxWidth = *options.maxWidth
	}
	if maxWidth < 320 || maxWidth > 4096 {
		return nil, fmt.Errorf("maxWidth must be between 320 and 4096")
	}
	format := "png"
	if options.imageFormat != "" {
		format = options.imageFormat
	}
	switch format {
	case "png", "jpeg", "jpg":
	default:
		return nil, fmt.Errorf("format must be png or jpeg")
	}
	if format == "jpg" {
		format = "jpeg"
	}
	payload, err := c.imagePayload(image, options)
	if err != nil {
		return nil, err
	}
	payload["mode"] = mode
	payload["scope"] = scope
	payload["strength"] = strength
	payload["padding"] = padding
	payload["maxWidth"] = maxWidth
	payload["format"] = format
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode request: %w", err)
	}
	return c.request(ctx, http.MethodPost, "/pic/censor", nil, body, "application/json")
}

// Upload checks raw image bytes without base64 encoding.
func (c *Client) Upload(
	ctx context.Context,
	data []byte,
	opts ...CallOption,
) (*CheckResult, error) {
	options := applyCalls(opts)
	if err := validateSensitivity(options.sensitivity); err != nil {
		return nil, err
	}
	query := url.Values{}
	if options.sensitivity != nil {
		query.Set("sensitivity", strconv.FormatFloat(*options.sensitivity, 'g', -1, 64))
	}
	if options.policy != "" {
		query.Set("policy", options.policy)
	}
	raw, err := c.request(
		ctx,
		http.MethodPost,
		"/pic/upload",
		query,
		data,
		"application/octet-stream",
	)
	if err != nil {
		return nil, err
	}
	var result CheckResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return &result, nil
}

// Batch checks several images in one request.
func (c *Client) Batch(
	ctx context.Context,
	images []Image,
	opts ...CallOption,
) ([]BatchItem, error) {
	if len(images) == 0 {
		return nil, fmt.Errorf("images must not be empty")
	}
	options := applyCalls(opts)
	payloads := make([]map[string]any, 0, len(images))
	for _, image := range images {
		payload, err := c.imagePayload(image, options)
		if err != nil {
			return nil, err
		}
		payloads = append(payloads, payload)
	}
	body, err := json.Marshal(map[string]any{"images": payloads})
	if err != nil {
		return nil, fmt.Errorf("encode request: %w", err)
	}
	raw, err := c.request(ctx, http.MethodPost, "/pic/batch", nil, body, "application/json")
	if err != nil {
		return nil, err
	}
	return decodeBatch(raw)
}

// BatchMultipart checks local images using multipart form data.
func (c *Client) BatchMultipart(
	ctx context.Context,
	images []Image,
	opts ...CallOption,
) ([]BatchItem, error) {
	if len(images) == 0 {
		return nil, fmt.Errorf("images must not be empty")
	}
	options := applyCalls(opts)
	if err := validateSensitivity(options.sensitivity); err != nil {
		return nil, err
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if options.sensitivity != nil {
		value := strconv.FormatFloat(*options.sensitivity, 'g', -1, 64)
		if err := writer.WriteField("sensitivity", value); err != nil {
			return nil, fmt.Errorf("encode request: %w", err)
		}
	}
	if options.policy != "" {
		if err := writer.WriteField("policy", options.policy); err != nil {
			return nil, fmt.Errorf("encode request: %w", err)
		}
	}
	for index, image := range images {
		if image.URL != "" || len(image.Data) == 0 {
			return nil, fmt.Errorf("multipart images must contain Data and no URL")
		}
		filename := image.Filename
		if filename == "" {
			filename = fmt.Sprintf("image-%d", index)
		}
		part, err := writer.CreateFormFile("file", filename)
		if err != nil {
			return nil, fmt.Errorf("encode request: %w", err)
		}
		if _, err := part.Write(image.Data); err != nil {
			return nil, fmt.Errorf("encode request: %w", err)
		}
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("encode request: %w", err)
	}
	raw, err := c.request(
		ctx,
		http.MethodPost,
		"/pic/batch",
		nil,
		body.Bytes(),
		writer.FormDataContentType(),
	)
	if err != nil {
		return nil, err
	}
	return decodeBatch(raw)
}

// SubmitBatch starts a background batch job.
func (c *Client) SubmitBatch(
	ctx context.Context,
	images []Image,
	opts ...CallOption,
) (*Job, error) {
	if len(images) == 0 {
		return nil, fmt.Errorf("images must not be empty")
	}
	options := applyCalls(opts)
	payloads := make([]map[string]any, 0, len(images))
	for _, image := range images {
		payload, err := c.imagePayload(image, options)
		if err != nil {
			return nil, err
		}
		payloads = append(payloads, payload)
	}
	payload := map[string]any{"images": payloads}
	if options.callbackURL != "" {
		payload["callbackUrl"] = options.callbackURL
	}
	return c.submitJob(ctx, payload)
}

// VideoCheck analyzes a video synchronously from in-memory bytes.
func (c *Client) VideoCheck(
	ctx context.Context,
	data []byte,
	filename string,
	opts ...CallOption,
) (*VideoResult, error) {
	options := applyCalls(opts)
	if err := validateSensitivity(options.sensitivity); err != nil {
		return nil, err
	}
	body, contentType, err := makeVideoForm(data, filename, options, false)
	if err != nil {
		return nil, err
	}
	raw, err := c.request(ctx, http.MethodPost, "/video/check", nil, body, contentType)
	if err != nil {
		return nil, err
	}
	var result VideoResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return &result, nil
}

// SubmitVideo starts a background video job from in-memory bytes.
func (c *Client) SubmitVideo(
	ctx context.Context,
	data []byte,
	filename string,
	opts ...CallOption,
) (*Job, error) {
	options := applyCalls(opts)
	if err := validateSensitivity(options.sensitivity); err != nil {
		return nil, err
	}
	body, contentType, err := makeVideoForm(data, filename, options, true)
	if err != nil {
		return nil, err
	}
	raw, err := c.request(ctx, http.MethodPost, "/jobs", nil, body, contentType)
	if err != nil {
		return nil, err
	}
	return decodeJob(raw)
}

func makeVideoForm(
	data []byte,
	filename string,
	options callOptions,
	includeCallback bool,
) ([]byte, string, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if includeCallback && options.callbackURL != "" {
		if err := writer.WriteField("callbackUrl", options.callbackURL); err != nil {
			return nil, "", fmt.Errorf("encode request: %w", err)
		}
	}
	if options.sensitivity != nil {
		value := strconv.FormatFloat(*options.sensitivity, 'g', -1, 64)
		if err := writer.WriteField("sensitivity", value); err != nil {
			return nil, "", fmt.Errorf("encode request: %w", err)
		}
	}
	if options.policy != "" {
		if err := writer.WriteField("policy", options.policy); err != nil {
			return nil, "", fmt.Errorf("encode request: %w", err)
		}
	}
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		return nil, "", fmt.Errorf("encode request: %w", err)
	}
	if _, err := part.Write(data); err != nil {
		return nil, "", fmt.Errorf("encode request: %w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, "", fmt.Errorf("encode request: %w", err)
	}
	return body.Bytes(), writer.FormDataContentType(), nil
}

// GetJob fetches one background job.
func (c *Client) GetJob(ctx context.Context, jobID string) (*Job, error) {
	raw, err := c.request(
		ctx,
		http.MethodGet,
		"/jobs/"+url.PathEscape(jobID),
		nil,
		nil,
		"",
	)
	if err != nil {
		return nil, err
	}
	return decodeJob(raw)
}

// WaitJob polls a job until it reaches a terminal state or the context expires.
func (c *Client) WaitJob(
	ctx context.Context,
	jobID string,
	opts ...CallOption,
) (*Job, error) {
	options := applyCalls(opts)
	timeout := options.jobWaitTimeout
	if timeout == 0 {
		timeout = defaultJobWaitTimeout
	}
	if timeout < 0 {
		return nil, fmt.Errorf("job wait timeout must not be negative")
	}
	pollInterval := options.jobPollInterval
	if pollInterval == 0 {
		pollInterval = defaultJobPollInterval
	}
	if pollInterval < 0 {
		return nil, fmt.Errorf("job poll interval must not be negative")
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		job, err := c.GetJob(waitCtx, jobID)
		if err != nil {
			if waitCtx.Err() != nil {
				return nil, waitCtx.Err()
			}
			return nil, err
		}
		switch job.State {
		case "done", "failed", "canceled":
			return job, nil
		}
		if err := sleepContext(waitCtx, pollInterval); err != nil {
			return nil, err
		}
	}
}

// ListJobs lists kept jobs, newest first.
func (c *Client) ListJobs(ctx context.Context, opts ...CallOption) (*JobList, error) {
	options := applyCalls(opts)
	query := url.Values{}
	if options.jobState != "" {
		query.Set("state", options.jobState)
	}
	if options.jobLimit != nil {
		query.Set("limit", strconv.Itoa(*options.jobLimit))
	}
	raw, err := c.request(ctx, http.MethodGet, "/jobs", query, nil, "")
	if err != nil {
		return nil, err
	}
	var result JobList
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return &result, nil
}

// CancelJob cancels a queued or running job.
func (c *Client) CancelJob(ctx context.Context, jobID string) (*StatusResult, error) {
	raw, err := c.request(
		ctx,
		http.MethodDelete,
		"/jobs/"+url.PathEscape(jobID),
		nil,
		nil,
		"",
	)
	if err != nil {
		return nil, err
	}
	var result StatusResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return &result, nil
}

// OpenAPI returns the served OpenAPI document.
func (c *Client) OpenAPI(ctx context.Context) (json.RawMessage, error) {
	raw, err := c.request(ctx, http.MethodGet, "/openapi.json", nil, nil, "")
	if err != nil {
		return nil, err
	}
	return json.RawMessage(raw), nil
}

func (c *Client) submitJob(ctx context.Context, payload map[string]any) (*Job, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode request: %w", err)
	}
	raw, err := c.request(ctx, http.MethodPost, "/jobs", nil, body, "application/json")
	if err != nil {
		return nil, err
	}
	return decodeJob(raw)
}

func decodeBatch(raw []byte) ([]BatchItem, error) {
	var response struct {
		Results []json.RawMessage `json:"results"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	items := make([]BatchItem, 0, len(response.Results))
	for _, item := range response.Results {
		var probe struct {
			Status   string `json:"status"`
			HasError bool   `json:"hasError"`
		}
		if err := json.Unmarshal(item, &probe); err != nil {
			return nil, fmt.Errorf("decode batch item: %w", err)
		}
		if probe.HasError || probe.Status == "FAIL" {
			var failure ErrorResult
			if err := json.Unmarshal(item, &failure); err != nil {
				return nil, fmt.Errorf("decode batch error: %w", err)
			}
			items = append(items, BatchItem{Err: &failure})
			continue
		}
		var check CheckResult
		if err := json.Unmarshal(item, &check); err != nil {
			return nil, fmt.Errorf("decode batch result: %w", err)
		}
		items = append(items, BatchItem{Check: &check})
	}
	return items, nil
}

func decodeJob(raw []byte) (*Job, error) {
	var envelope struct {
		Job *Job `json:"job"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	if envelope.Job == nil {
		return nil, fmt.Errorf("the server returned no job")
	}
	return envelope.Job, nil
}

func (c *Client) postJSON(ctx context.Context, path string, payload any) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode request: %w", err)
	}
	return c.request(ctx, http.MethodPost, path, nil, body, "application/json")
}

func (c *Client) imagePayload(image Image, options callOptions) (map[string]any, error) {
	payload := make(map[string]any)
	switch {
	case image.URL != "":
		payload["url"] = image.URL
	case len(image.Data) > 0:
		payload["base64"] = base64.StdEncoding.EncodeToString(image.Data)
		if image.Filename != "" {
			payload["filename"] = image.Filename
		}
	default:
		return nil, fmt.Errorf("image must contain Data or URL")
	}
	if err := validateSensitivity(options.sensitivity); err != nil {
		return nil, err
	}
	if options.sensitivity != nil {
		payload["sensitivity"] = *options.sensitivity
	}
	if options.policy != "" {
		payload["policy"] = options.policy
	}
	return payload, nil
}

func validateSensitivity(sensitivity *float64) error {
	if sensitivity == nil {
		return nil
	}
	value := *sensitivity
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0.1 || value > 10 {
		return errors.New(sensitivityError)
	}
	return nil
}

func (c *Client) request(
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	body []byte,
	contentType string,
) ([]byte, error) {
	endpoint := c.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	var lastStatus int
	var lastBody []byte
	for attempt := 0; ; attempt++ {
		requestCtx := ctx
		var cancel context.CancelFunc
		if c.timeout > 0 {
			requestCtx, cancel = context.WithTimeout(ctx, c.timeout)
		}
		request, err := http.NewRequestWithContext(
			requestCtx,
			method,
			endpoint,
			bytes.NewReader(body),
		)
		if err != nil {
			if cancel != nil {
				cancel()
			}
			return nil, fmt.Errorf("build request: %w", err)
		}
		request.Header.Set("Accept", "application/json")
		request.Header.Set("User-Agent", userAgent)
		if c.apiKey != "" {
			request.Header.Set("X-Api-Key", c.apiKey)
		}
		if contentType != "" {
			request.Header.Set("Content-Type", contentType)
		}
		response, err := c.httpClient.Do(request)
		if err != nil {
			if cancel != nil {
				cancel()
			}
			return nil, fmt.Errorf("request failed: %w", err)
		}
		raw, readErr := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if cancel != nil {
			cancel()
		}
		if readErr != nil {
			return nil, fmt.Errorf("read response: %w", readErr)
		}
		lastStatus = response.StatusCode
		lastBody = raw
		if _, retryable := retryStatuses[response.StatusCode]; !retryable ||
			attempt >= c.retries {
			break
		}
		delay := retryDelay(response.Header.Get("Retry-After"), attempt)
		if err := sleepContext(ctx, delay); err != nil {
			return nil, err
		}
	}
	if lastStatus >= 400 {
		return nil, newAPIError(lastStatus, lastBody)
	}
	return lastBody, nil
}

func retryDelay(header string, attempt int) time.Duration {
	if header != "" {
		seconds, err := strconv.ParseFloat(header, 64)
		if err == nil && seconds >= 0 {
			return time.Duration(math.Min(seconds, 10) * float64(time.Second))
		}
	}
	seconds := math.Min(0.5*math.Pow(2, float64(attempt)), float64(maxRetryDelay/time.Second))
	return time.Duration(seconds * float64(time.Second))
}

func sleepContext(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
