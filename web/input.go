package web

import (
	"context"
	"errors"
	"math"
	"strings"

	"nsfw_sherlock/utils"
)

// resolvePic returns the image bytes for a request. Exactly one of base64 and
// url must be set; a URL is fetched through the guarded fetcher.
func (h *handlers) resolvePic(ctx context.Context, req picRequest) ([]byte, error) {
	hasBase64 := strings.TrimSpace(req.Base64) != ""
	hasURL := strings.TrimSpace(req.URL) != ""
	switch {
	case hasBase64 && hasURL:
		return nil, errors.New("send either base64 or url, not both")
	case hasBase64:
		return utils.DecodePayload(req.Base64)
	case hasURL:
		if h.imageURL == nil {
			return nil, errors.New("image URLs are not configured")
		}
		return h.imageURL.Get(ctx, req.URL)
	default:
		return nil, errors.New("an image is required in base64 or url")
	}
}

func validateSensitivity(value float64) error {
	if value != 0 && (math.IsNaN(value) || math.IsInf(value, 0) || value < 0.1 || value > 10) {
		return errors.New(sensitivityMessage)
	}
	return nil
}
