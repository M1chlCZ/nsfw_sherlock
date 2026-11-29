package web

import (
	"fmt"
	"strconv"
	"strings"

	"nsfw_sherlock/engine"
	"nsfw_sherlock/internal/annotate"
	"nsfw_sherlock/utils"

	"github.com/gofiber/fiber/v3"
)

const (
	annotateDefaultWidth = 1280
	annotateMinWidth     = 320
	annotateMaxWidth     = 4096
	annotateJPEG         = "jpeg"
)

type annotateRequest struct {
	Base64      string  `json:"base64"`
	URL         string  `json:"url"`
	Filename    string  `json:"filename"`
	Sensitivity float64 `json:"sensitivity"`
	Policy      string  `json:"policy"`
	MaxWidth    int     `json:"maxWidth"`
	Format      string  `json:"format"`
}

// picAnnotate returns the analyzed image with boxes and a verdict badge.
func (h *handlers) picAnnotate(c fiber.Ctx) error {
	var req annotateRequest
	if err := c.Bind().JSON(&req); err != nil {
		return utils.ReportError(c, err.Error(), fiber.StatusBadRequest)
	}
	if err := validateSensitivity(req.Sensitivity); err != nil {
		return utils.ReportError(c, err.Error(), fiber.StatusBadRequest)
	}
	format, maxWidth, err := annotateOptions(req)
	if err != nil {
		return utils.ReportError(c, err.Error(), fiber.StatusBadRequest)
	}
	data, err := h.resolvePic(c.Context(), picRequest{
		Base64:      req.Base64,
		URL:         req.URL,
		Filename:    req.Filename,
		Sensitivity: req.Sensitivity,
	})
	if err != nil {
		return utils.ReportError(c, err.Error(), fiber.StatusBadRequest)
	}
	analysis, err := h.analyzeData(c.Context(), data, req.Sensitivity, req.Policy)
	if err != nil {
		return utils.ReportError(c, err.Error(), analyzeErrorStatus(err))
	}
	source, err := engine.DecodeFrame(data, analysis.Frame, engine.Limits{
		MaxBytes:  h.maxImageBytes,
		MaxPixels: h.maxImagePixels,
	})
	if err != nil {
		return utils.ReportError(c, err.Error(), fiber.StatusBadRequest)
	}
	rendered := annotate.Render(source, analysis, annotate.Options{MaxWidth: maxWidth})
	if rendered == nil {
		return utils.ReportError(c, "the image could not be annotated", fiber.StatusBadRequest)
	}
	encoded, err := annotate.Encode(rendered, format)
	if err != nil {
		return utils.ReportError(c, "internal error", fiber.StatusInternalServerError)
	}
	h.metrics.observeVerdict(analysis.Verdict)
	c.Set(fiber.HeaderContentType, annotateContentType(format))
	c.Set(fiber.HeaderCacheControl, "no-store")
	score := analysis.NSFW
	if len(analysis.Reasons) > 0 {
		score = analysis.Reasons[0].Score
	}
	c.Set("X-NSFW-Verdict", analysis.Verdict)
	c.Set("X-NSFW-Policy", analysis.Policy)
	c.Set("X-NSFW-Score", strconv.FormatFloat(float64(score), 'f', 3, 32))
	c.Set("X-NSFW-Detections", strconv.Itoa(len(analysis.Detections)))
	return c.Send(encoded)
}

func annotateOptions(req annotateRequest) (string, int, error) {
	format := strings.ToLower(strings.TrimSpace(req.Format))
	switch format {
	case "", "png":
		format = "png"
	case annotateJPEG, "jpg":
		format = annotateJPEG
	default:
		return "", 0, fmt.Errorf("format must be png or jpeg")
	}
	maxWidth := req.MaxWidth
	if maxWidth == 0 {
		maxWidth = annotateDefaultWidth
	}
	if maxWidth < annotateMinWidth || maxWidth > annotateMaxWidth {
		return "", 0, fmt.Errorf("maxWidth must be between %d and %d", annotateMinWidth, annotateMaxWidth)
	}
	return format, maxWidth, nil
}

func annotateContentType(format string) string {
	if format == annotateJPEG {
		return "image/jpeg"
	}
	return "image/png"
}
