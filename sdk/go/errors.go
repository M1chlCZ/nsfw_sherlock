package nsfwsherlock

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// APIError is a non-2xx response from the server.
type APIError struct {
	StatusCode int
	Message    string
	Payload    map[string]any
}

// Error returns the server message or the HTTP status.
func (e *APIError) Error() string {
	return e.Message
}

// RateLimitError reports an exhausted rate limit.
type RateLimitError struct {
	*APIError
}

// Error returns the server message or the HTTP status.
func (e *RateLimitError) Error() string {
	return e.APIError.Error()
}

// Unwrap exposes the underlying APIError.
func (e *RateLimitError) Unwrap() error {
	return e.APIError
}

func newAPIError(status int, body []byte) error {
	payload := make(map[string]any)
	_ = json.Unmarshal(body, &payload)
	message := fmt.Sprintf("HTTP %d", status)
	if raw, ok := payload["errorMessage"].(string); ok && raw != "" {
		message = raw
	}
	apiError := &APIError{
		StatusCode: status,
		Message:    message,
		Payload:    payload,
	}
	if status == http.StatusTooManyRequests {
		return &RateLimitError{APIError: apiError}
	}
	return apiError
}
