package web

import (
	"fmt"
	"image"
	"strconv"
	"strings"

	"nsfw_sherlock/engine"
	"nsfw_sherlock/internal/annotate"
	"nsfw_sherlock/internal/censor"
	"nsfw_sherlock/utils"

	"github.com/gofiber/fiber/v3"
)

const (
	censorDefaultWidth    = 1280
	censorMinWidth        = 320
	censorMaxWidth        = 4096
	censorDefaultStrength = 50
	censorMinStrength     = 1
	censorMaxStrength     = 100
	censorDefaultPadding  = 10
	censorMinPadding      = 0
	censorMaxPadding      = 50
	censorDefaultFormat   = "png"
	censorDefaultScope    = "auto"
	censorDefaultMode     = "blur"
)

type censorRequest struct {
	Base64      string  `json:"base64"`
	URL         string  `json:"url"`
	Filename    string  `json:"filename"`
	Sensitivity float64 `json:"sensitivity"`
	Policy      string  `json:"policy"`
	Mode        string  `json:"mode"`
	Scope       string  `json:"scope"`
	Strength    *int    `json:"strength"`
	Padding     *int    `json:"padding"`
	MaxWidth    *int    `json:"maxWidth"`
	Format      string  `json:"format"`
}

// picCensor returns the analyzed image with its detected regions redacted.
func (h *handlers) picCensor(c fiber.Ctx) error {
	var req censorRequest
	if err := c.Bind().JSON(&req); err != nil {
		return utils.ReportError(c, err.Error(), fiber.StatusBadRequest)
	}
	if err := validateSensitivity(req.Sensitivity); err != nil {
		return utils.ReportError(c, err.Error(), fiber.StatusBadRequest)
	}
	options, scope, format, err := censorOptions(req)
	if err != nil {
		return utils.ReportError(c, err.Error(), fiber.StatusBadRequest)
	}
	data, err := h.resolvePic(c.Context(), picRequest{
		Base64:      req.Base64,
		URL:         req.URL,
		Filename:    req.Filename,
		Sensitivity: req.Sensitivity,
		Policy:      req.Policy,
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
		return utils.ReportError(c, err.Error(), analyzeErrorStatus(err))
	}
	regions := censorRegions(source, analysis, scope)
	rendered := censor.Render(source, regions, options)
	if rendered == nil {
		return utils.ReportError(c, "the image could not be censored", fiber.StatusBadRequest)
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

func censorOptions(req censorRequest) (censor.Options, string, string, error) {
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = censorDefaultMode
	}
	switch mode {
	case "blur", "pixelate", "black":
	default:
		return censor.Options{}, "", "", fmt.Errorf("mode must be blur, pixelate or black")
	}
	scope := strings.ToLower(strings.TrimSpace(req.Scope))
	if scope == "" {
		scope = censorDefaultScope
	}
	switch scope {
	case "auto", "detections", "image":
	default:
		return censor.Options{}, "", "", fmt.Errorf("scope must be auto, detections or image")
	}
	strength := censorDefaultStrength
	if req.Strength != nil {
		strength = *req.Strength
	}
	if strength < censorMinStrength || strength > censorMaxStrength {
		return censor.Options{}, "", "", fmt.Errorf(
			"strength must be between %d and %d",
			censorMinStrength,
			censorMaxStrength,
		)
	}
	padding := censorDefaultPadding
	if req.Padding != nil {
		padding = *req.Padding
	}
	if padding < censorMinPadding || padding > censorMaxPadding {
		return censor.Options{}, "", "", fmt.Errorf(
			"padding must be between %d and %d",
			censorMinPadding,
			censorMaxPadding,
		)
	}
	maxWidth := censorDefaultWidth
	if req.MaxWidth != nil {
		maxWidth = *req.MaxWidth
	}
	if maxWidth < censorMinWidth || maxWidth > censorMaxWidth {
		return censor.Options{}, "", "", fmt.Errorf(
			"maxWidth must be between %d and %d",
			censorMinWidth,
			censorMaxWidth,
		)
	}
	format := strings.ToLower(strings.TrimSpace(req.Format))
	switch format {
	case "", censorDefaultFormat:
		format = censorDefaultFormat
	case "jpeg", "jpg":
		format = "jpeg"
	default:
		return censor.Options{}, "", "", fmt.Errorf("format must be png or jpeg")
	}
	return censor.Options{
		Mode:     mode,
		Strength: strength,
		Padding:  padding,
		MaxWidth: maxWidth,
	}, scope, format, nil
}

func censorRegions(source image.Image, analysis engine.Analysis, scope string) []engine.Detection {
	if scope == "image" ||
		(scope == "auto" && len(analysis.Detections) == 0 && analysis.Verdict == engine.VerdictExplicit) {
		bounds := source.Bounds()
		return []engine.Detection{{
			Label: "whole image",
			Score: 1,
			Box: engine.Box{
				X: float32(bounds.Min.X),
				Y: float32(bounds.Min.Y),
				W: float32(bounds.Dx()),
				H: float32(bounds.Dy()),
			},
		}}
	}
	return analysis.Detections
}
