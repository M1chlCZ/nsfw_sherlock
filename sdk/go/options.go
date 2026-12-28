package nsfwsherlock

import (
	"net/http"
	"time"
)

// Option configures a Client.
type Option func(*Client)

// WithAPIKey sets the X-API-Key header.
func WithAPIKey(key string) Option {
	return func(client *Client) {
		client.apiKey = key
	}
}

// WithHTTPClient uses a custom HTTP client.
func WithHTTPClient(httpClient *http.Client) Option {
	return func(client *Client) {
		if httpClient != nil {
			client.httpClient = httpClient
		}
	}
}

// WithTimeout sets the per-request timeout.
func WithTimeout(timeout time.Duration) Option {
	return func(client *Client) {
		client.timeout = timeout
	}
}

// WithRetries sets how many times retryable responses are attempted again.
func WithRetries(retries int) Option {
	return func(client *Client) {
		if retries < 0 {
			retries = 0
		}
		client.retries = retries
	}
}

// CallOption configures one request.
type CallOption func(*callOptions)

type callOptions struct {
	sensitivity     *float64
	policy          string
	callbackURL     string
	maxWidth        *int
	imageFormat     string
	censorMode      string
	censorScope     string
	censorStrength  *int
	censorPadding   *int
	jobState        string
	jobLimit        *int
	jobWaitTimeout  time.Duration
	jobPollInterval time.Duration
}

// WithSensitivity sets the analysis sensitivity, between 0.1 and 10.
func WithSensitivity(sensitivity float64) CallOption {
	return func(options *callOptions) {
		options.sensitivity = &sensitivity
	}
}

// WithPolicy selects a decision policy.
func WithPolicy(policy string) CallOption {
	return func(options *callOptions) {
		options.policy = policy
	}
}

// WithCallbackURL sets the webhook target for a background job.
func WithCallbackURL(callbackURL string) CallOption {
	return func(options *callOptions) {
		options.callbackURL = callbackURL
	}
}

// WithMaxWidth sets the rendered image width, between 320 and 4096.
func WithMaxWidth(maxWidth int) CallOption {
	return func(options *callOptions) {
		options.maxWidth = &maxWidth
	}
}

// WithImageFormat selects png, jpeg or jpg output for rendered images.
func WithImageFormat(format string) CallOption {
	return func(options *callOptions) {
		options.imageFormat = format
	}
}

// WithCensorMode selects blur, pixelate or black for Censor.
func WithCensorMode(mode string) CallOption {
	return func(options *callOptions) {
		options.censorMode = mode
	}
}

// WithCensorScope selects auto, detections or image for Censor.
func WithCensorScope(scope string) CallOption {
	return func(options *callOptions) {
		options.censorScope = scope
	}
}

// WithCensorStrength sets the blur radius or pixel block size, between 1 and 100.
func WithCensorStrength(strength int) CallOption {
	return func(options *callOptions) {
		options.censorStrength = &strength
	}
}

// WithCensorPadding expands every box by this percentage, between 0 and 50.
func WithCensorPadding(padding int) CallOption {
	return func(options *callOptions) {
		options.censorPadding = &padding
	}
}

// WithJobState filters the job list by state.
func WithJobState(state string) CallOption {
	return func(options *callOptions) {
		options.jobState = state
	}
}

// WithJobLimit limits the number of jobs returned.
func WithJobLimit(limit int) CallOption {
	return func(options *callOptions) {
		options.jobLimit = &limit
	}
}

// WithJobWaitTimeout sets the overall WaitJob timeout. Zero uses the default.
func WithJobWaitTimeout(timeout time.Duration) CallOption {
	return func(options *callOptions) {
		options.jobWaitTimeout = timeout
	}
}

// WithJobPollInterval sets the delay between WaitJob polls. Zero uses the default.
func WithJobPollInterval(interval time.Duration) CallOption {
	return func(options *callOptions) {
		options.jobPollInterval = interval
	}
}

func applyCalls(opts []CallOption) callOptions {
	var options callOptions
	for _, option := range opts {
		option(&options)
	}
	return options
}
