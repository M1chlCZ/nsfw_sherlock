// Package annotate renders the verdict and detection boxes over an image so a
// person can review the evidence without reading raw coordinates.
package annotate

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"strconv"
	"strings"
	"sync"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"nsfw_sherlock/engine"
)

// Options controls the annotated output.
type Options struct {
	// MaxWidth downscales images wider than this value. Zero keeps the source
	// size and is the same as no limit.
	MaxWidth int
	// JPEGQuality is used by Encode, between 1 and 100. Zero uses 85.
	JPEGQuality int
}

const (
	defaultMaxWidth    = 1280
	defaultJPEGQuality = 85
	maxLabelLength     = 40
	boxBorderWidth     = 3
	boxFillAlpha       = 40
	labelAlpha         = 200
	badgePaddingX      = 12
	badgePaddingY      = 8
	badgeMargin        = 14
	labelPaddingX      = 6
	labelPaddingY      = 3
	minOutputWidth     = 16
)

// Colors for the verdict badge and boxes.
var (
	colorSFW        = color.RGBA{R: 26, G: 127, B: 55, A: 255}
	colorSuggestive = color.RGBA{R: 154, G: 103, B: 0, A: 255}
	colorExplicit   = color.RGBA{R: 180, G: 35, B: 24, A: 255}
	colorUnknown    = color.RGBA{R: 60, G: 70, B: 85, A: 255}
)

var (
	facesOnce sync.Once
	labelFace font.Face
	badgeFace font.Face
)

// Render draws a verdict badge and one box per detection. The source is never
// modified. Draws are clamped to the output bounds.
func Render(src image.Image, analysis engine.Analysis, opts Options) *image.RGBA {
	if src == nil {
		return nil
	}
	source := src.Bounds()
	width, height := source.Dx(), source.Dy()
	if width <= 0 || height <= 0 {
		return nil
	}
	maxWidth := opts.MaxWidth
	if maxWidth <= 0 || maxWidth > width {
		maxWidth = width
	}
	if maxWidth < minOutputWidth {
		maxWidth = minOutputWidth
	}
	dstWidth := maxWidth
	dstHeight := height
	if dstWidth != width {
		dstHeight = max(1, int(float64(height)*float64(dstWidth)/float64(width)+0.5))
	}
	scale := float64(dstWidth) / float64(width)
	dst := image.NewRGBA(image.Rect(0, 0, dstWidth, dstHeight))
	if scale == 1 {
		draw.Draw(dst, dst.Bounds(), src, source.Min, draw.Src)
	} else {
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, source, draw.Src, nil)
	}

	verdictColor := verdictRGBA(analysis.Verdict)
	badgeScore := analysis.NSFW
	if len(analysis.Reasons) > 0 {
		badgeScore = analysis.Reasons[0].Score
	}
	badge := strings.ToUpper(analysis.Verdict) + " " + strconv.FormatFloat(float64(badgeScore), 'f', 2, 32)
	if analysis.Verdict == engine.VerdictSFW {
		badge = "SFW " + strconv.FormatFloat(float64(analysis.NSFW), 'f', 2, 32)
	}
	drawBadge(dst, badge, verdictColor)
	drawDetections(dst, analysis.Detections, source, scale, verdictColor)
	return dst
}

// Encode writes the image as PNG or JPEG. The format is "png" or "jpeg";
// an unknown format is treated as PNG.
func Encode(img image.Image, format string) ([]byte, error) {
	return EncodeWith(img, format, 0)
}

// EncodeWith is Encode with an explicit JPEG quality. PNG ignores the quality.
func EncodeWith(img image.Image, format string, quality int) ([]byte, error) {
	var buffer bytes.Buffer
	switch strings.ToLower(format) {
	case "jpeg", "jpg":
		if quality <= 0 {
			quality = defaultJPEGQuality
		}
		quality = min(max(quality, 1), 100)
		if err := jpeg.Encode(&buffer, img, &jpeg.Options{Quality: quality}); err != nil {
			return nil, fmt.Errorf("annotate: encode jpeg: %w", err)
		}
	default:
		if err := png.Encode(&buffer, img); err != nil {
			return nil, fmt.Errorf("annotate: encode png: %w", err)
		}
	}
	return buffer.Bytes(), nil
}

func drawBadge(dst *image.RGBA, text string, background color.RGBA) {
	face := badgeFont()
	textWidth := font.MeasureString(face, text).Ceil()
	textHeight := face.Metrics().Height.Ceil()
	x := badgeMargin
	y := badgeMargin
	width := textWidth + 2*badgePaddingX
	height := textHeight + 2*badgePaddingY
	if x+width > dst.Bounds().Dx() {
		x = max(0, dst.Bounds().Dx()-width)
	}
	fillRect(dst, image.Rect(x, y, x+width, y+height), background)
	drawText(dst, face, text, x+badgePaddingX, y+badgePaddingY, color.White)
}

func drawDetections(
	dst *image.RGBA,
	detections []engine.Detection,
	source image.Rectangle,
	scale float64,
	verdictColor color.RGBA,
) {
	type placed struct {
		box   image.Rectangle
		label string
	}
	boxes := make([]placed, 0, len(detections))
	for _, detection := range detections {
		box := scaleBox(detection.Box, source, scale, dst.Bounds())
		if box.Dx() <= 0 || box.Dy() <= 0 {
			continue
		}
		boxes = append(boxes, placed{box: box, label: detectionLabel(detection)})
	}
	fill := verdictColor
	fill.A = boxFillAlpha
	for _, item := range boxes {
		fillRect(dst, item.box, fill)
	}
	for _, item := range boxes {
		strokeRect(dst, item.box, verdictColor, boxBorderWidth)
	}
	for _, item := range boxes {
		drawBoxLabel(dst, item.box, item.label)
	}
}

func scaleBox(box engine.Box, source image.Rectangle, scale float64, dst image.Rectangle) image.Rectangle {
	x0 := int(float64(box.X-float32(source.Min.X))*scale + 0.5)
	y0 := int(float64(box.Y-float32(source.Min.Y))*scale + 0.5)
	x1 := int(float64(box.X+box.W-float32(source.Min.X))*scale + 0.5)
	y1 := int(float64(box.Y+box.H-float32(source.Min.Y))*scale + 0.5)
	return image.Rect(x0, y0, x1, y1).Intersect(dst)
}

func detectionLabel(detection engine.Detection) string {
	label := strings.TrimSpace(detection.Label)
	if label == "" {
		label = "region"
	}
	if len(label) > maxLabelLength {
		label = label[:maxLabelLength]
	}
	return label + " " + strconv.FormatFloat(float64(detection.Score), 'f', 2, 32)
}

func drawBoxLabel(dst *image.RGBA, box image.Rectangle, text string) {
	face := labelFont()
	textWidth := font.MeasureString(face, text).Ceil()
	textHeight := face.Metrics().Height.Ceil()
	width := textWidth + 2*labelPaddingX
	height := textHeight + 2*labelPaddingY
	x := box.Min.X
	y := box.Min.Y - height
	if y < 0 {
		y = box.Min.Y
	}
	x = min(max(x, 0), max(0, dst.Bounds().Dx()-width))
	y = min(max(y, 0), max(0, dst.Bounds().Dy()-height))
	fillRect(dst, image.Rect(x, y, x+width, y+height), color.RGBA{A: labelAlpha})
	drawText(dst, face, text, x+labelPaddingX, y+labelPaddingY, color.White)
}

func fillRect(dst *image.RGBA, rect image.Rectangle, fill color.Color) {
	draw.Draw(dst, rect.Intersect(dst.Bounds()), image.NewUniform(fill), image.Point{}, draw.Over)
}

func strokeRect(dst *image.RGBA, rect image.Rectangle, stroke color.Color, width int) {
	rect = rect.Intersect(dst.Bounds())
	if rect.Empty() {
		return
	}
	uniform := image.NewUniform(stroke)
	top := image.Rect(rect.Min.X, rect.Min.Y, rect.Max.X, rect.Min.Y+width)
	bottom := image.Rect(rect.Min.X, rect.Max.Y-width, rect.Max.X, rect.Max.Y)
	left := image.Rect(rect.Min.X, rect.Min.Y, rect.Min.X+width, rect.Max.Y)
	right := image.Rect(rect.Max.X-width, rect.Min.Y, rect.Max.X, rect.Max.Y)
	for _, part := range []image.Rectangle{top, bottom, left, right} {
		draw.Draw(dst, part.Intersect(dst.Bounds()), uniform, image.Point{}, draw.Src)
	}
}

func drawText(dst *image.RGBA, face font.Face, text string, x, y int, ink color.Color) {
	ascent := face.Metrics().Ascent.Ceil()
	drawer := font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(ink),
		Face: face,
		Dot:  fixed.P(x, y+ascent),
	}
	drawer.DrawString(text)
}

func verdictRGBA(verdict string) color.RGBA {
	switch verdict {
	case engine.VerdictSFW:
		return colorSFW
	case engine.VerdictSuggestive:
		return colorSuggestive
	case engine.VerdictExplicit:
		return colorExplicit
	default:
		return colorUnknown
	}
}

func labelFont() font.Face {
	faces()
	return labelFace
}

func badgeFont() font.Face {
	faces()
	return badgeFace
}

func faces() {
	facesOnce.Do(func() {
		parsed, err := opentype.Parse(gobold.TTF)
		if err != nil {
			labelFace = basicfont.Face7x13
			badgeFace = basicfont.Face7x13
			return
		}
		labelFace = newFace(parsed, 15, basicfont.Face7x13)
		badgeFace = newFace(parsed, 22, basicfont.Face7x13)
	})
}

func newFace(parsed *opentype.Font, size float64, fallback font.Face) font.Face {
	face, err := opentype.NewFace(parsed, &opentype.FaceOptions{
		Size:    size,
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		return fallback
	}
	return face
}
