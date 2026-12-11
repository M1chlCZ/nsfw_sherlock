// Package censor renders an image with the detected regions redacted.
package censor

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"

	xdraw "golang.org/x/image/draw"

	"nsfw_sherlock/engine"
)

const (
	defaultStrength = 50
	minBlurRadius   = 2
	maxBlurRadius   = 32
	minPixelBlock   = 4
	maxPixelBlock   = 32
	channelCount    = 4
	maxStrength     = 100
	maxPadding      = 50
	maxOutputPixels = 16_000_000
)

// Options controls the redaction.
type Options struct {
	// Mode is "blur", "pixelate" or "black". An unknown mode uses blur.
	Mode string
	// Strength is between 1 and 100. Zero uses 50.
	Strength int
	// Padding expands every box by this percentage per side. Negative uses 0.
	Padding int
	// MaxWidth downscales images wider than this value. Zero keeps the source.
	MaxWidth int
}

// Render redacts the detection boxes and returns a new image. The source is
// never modified. A nil source returns nil.
func Render(src image.Image, detections []engine.Detection, opts Options) *image.RGBA {
	if src == nil {
		return nil
	}
	source := src.Bounds()
	width, height := source.Dx(), source.Dy()
	if width <= 0 || height <= 0 {
		return nil
	}
	dstWidth, dstHeight := outputSize(width, height, opts.MaxWidth)
	scaleX := float64(dstWidth) / float64(width)
	scaleY := float64(dstHeight) / float64(height)
	dst := image.NewRGBA(image.Rect(0, 0, dstWidth, dstHeight))
	if scaleX == 1 && scaleY == 1 {
		draw.Draw(dst, dst.Bounds(), src, source.Min, draw.Src)
	} else {
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, source, draw.Src, nil)
	}

	mode := normalizeMode(opts.Mode)
	strength := clamp(opts.Strength, 1, maxStrength)
	if opts.Strength <= 0 {
		strength = defaultStrength
	}
	padding := clamp(opts.Padding, 0, maxPadding)
	for _, detection := range detections {
		if detection.Box.W <= 0 || detection.Box.H <= 0 {
			continue
		}
		rect := detectionRect(detection, source, scaleX, scaleY, padding, dst.Bounds())
		if rect.Empty() {
			continue
		}
		switch mode {
		case "black":
			fillRect(dst, rect, color.RGBA{A: 255})
		case "pixelate":
			pixelateRect(dst, rect, pixelBlock(strength))
		default:
			blurRect(dst, rect, blurRadius(strength))
		}
	}
	return dst
}

func outputSize(width, height, maxWidth int) (int, int) {
	dstWidth := maxWidth
	if dstWidth <= 0 || dstWidth > width {
		dstWidth = width
	}
	dstHeight := height
	if dstWidth != width {
		dstHeight = max(1, int(float64(height)*float64(dstWidth)/float64(width)+0.5))
	}
	if int64(dstWidth)*int64(dstHeight) > maxOutputPixels {
		ratio := math.Sqrt(float64(maxOutputPixels) / (float64(dstWidth) * float64(dstHeight)))
		dstWidth = max(1, int(float64(dstWidth)*ratio))
		dstHeight = max(1, int(float64(dstHeight)*ratio))
		if int64(dstWidth)*int64(dstHeight) > maxOutputPixels {
			dstHeight = max(1, maxOutputPixels/dstWidth)
		}
	}
	return dstWidth, dstHeight
}

func normalizeMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "black", "pixelate":
		return strings.ToLower(strings.TrimSpace(mode))
	default:
		return "blur"
	}
}

func detectionRect(
	detection engine.Detection,
	source image.Rectangle,
	scaleX float64,
	scaleY float64,
	padding int,
	bounds image.Rectangle,
) image.Rectangle {
	x0 := (float64(detection.Box.X) - float64(source.Min.X)) * scaleX
	y0 := (float64(detection.Box.Y) - float64(source.Min.Y)) * scaleY
	x1 := (float64(detection.Box.X) + float64(detection.Box.W) - float64(source.Min.X)) * scaleX
	y1 := (float64(detection.Box.Y) + float64(detection.Box.H) - float64(source.Min.Y)) * scaleY
	padX := (x1 - x0) * float64(padding) / 100
	padY := (y1 - y0) * float64(padding) / 100
	return image.Rect(
		int(math.Floor(x0-padX)),
		int(math.Floor(y0-padY)),
		int(math.Ceil(x1+padX)),
		int(math.Ceil(y1+padY)),
	).Intersect(bounds)
}

func blurRadius(strength int) int {
	strength = clamp(strength, 1, maxStrength)
	return minBlurRadius + (strength-1)*(maxBlurRadius-minBlurRadius)/(maxStrength-1)
}

func pixelBlock(strength int) int {
	strength = clamp(strength, 1, maxStrength)
	return minPixelBlock + (strength-1)*(maxPixelBlock-minPixelBlock)/(maxStrength-1)
}

func fillRect(dst *image.RGBA, rect image.Rectangle, fill color.RGBA) {
	rect = rect.Intersect(dst.Bounds())
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			index := dst.PixOffset(x, y)
			dst.Pix[index] = fill.R
			dst.Pix[index+1] = fill.G
			dst.Pix[index+2] = fill.B
			dst.Pix[index+3] = fill.A
		}
	}
}

func pixelateRect(dst *image.RGBA, rect image.Rectangle, block int) {
	rect = rect.Intersect(dst.Bounds())
	if rect.Empty() {
		return
	}
	region := image.NewRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
	draw.Draw(region, region.Bounds(), dst, rect.Min, draw.Src)
	for y := 0; y < region.Bounds().Dy(); y += block {
		for x := 0; x < region.Bounds().Dx(); x += block {
			cell := image.Rect(x, y, min(x+block, region.Bounds().Dx()), min(y+block, region.Bounds().Dy()))
			fillRect(dst, cell.Add(rect.Min), averageColor(region, cell))
		}
	}
}

func averageColor(img *image.RGBA, rect image.Rectangle) color.RGBA {
	var red, green, blue, alpha uint64
	count := uint64(max(rect.Dx(), 0) * max(rect.Dy(), 0))
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			index := img.PixOffset(x, y)
			red += uint64(img.Pix[index])
			green += uint64(img.Pix[index+1])
			blue += uint64(img.Pix[index+2])
			alpha += uint64(img.Pix[index+3])
		}
	}
	if count == 0 {
		return color.RGBA{A: 255}
	}
	return color.RGBA{
		R: roundedByte64(red, count),
		G: roundedByte64(green, count),
		B: roundedByte64(blue, count),
		A: roundedByte64(alpha, count),
	}
}

func blurRect(dst *image.RGBA, rect image.Rectangle, radius int) {
	radius = clamp(radius, 1, maxBlurRadius)
	expanded := rect.Inset(-radius).Intersect(dst.Bounds())
	if expanded.Empty() {
		return
	}
	region := image.NewRGBA(image.Rect(0, 0, expanded.Dx(), expanded.Dy()))
	draw.Draw(region, region.Bounds(), dst, expanded.Min, draw.Src)
	scratch := make([]byte, len(region.Pix))
	boxBlurHorizontal(region, radius, scratch)
	boxBlurVertical(region, radius, scratch)
	boxBlurHorizontal(region, radius, scratch)
	boxBlurVertical(region, radius, scratch)
	center := image.Rect(
		rect.Min.X-expanded.Min.X,
		rect.Min.Y-expanded.Min.Y,
		rect.Max.X-expanded.Min.X,
		rect.Max.Y-expanded.Min.Y,
	)
	draw.Draw(dst, rect, region, center.Min, draw.Src)
}

func boxBlurHorizontal(img *image.RGBA, radius int, scratch []byte) {
	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	if radius < 1 || width == 0 || height == 0 || len(scratch) < len(img.Pix) {
		return
	}
	copy(scratch, img.Pix)
	source := scratch
	window := 2*radius + 1
	for y := range height {
		row := y * img.Stride
		var red, green, blue, alpha int
		for offset := -radius; offset <= radius; offset++ {
			index := row + clamp(offset, 0, width-1)*channelCount
			red += int(source[index])
			green += int(source[index+1])
			blue += int(source[index+2])
			alpha += int(source[index+3])
		}
		for x := range width {
			index := row + x*channelCount
			img.Pix[index] = roundedByte(red, window)
			img.Pix[index+1] = roundedByte(green, window)
			img.Pix[index+2] = roundedByte(blue, window)
			img.Pix[index+3] = roundedByte(alpha, window)
			remove := row + clamp(x-radius, 0, width-1)*channelCount
			add := row + clamp(x+radius+1, 0, width-1)*channelCount
			red += int(source[add]) - int(source[remove])
			green += int(source[add+1]) - int(source[remove+1])
			blue += int(source[add+2]) - int(source[remove+2])
			alpha += int(source[add+3]) - int(source[remove+3])
		}
	}
}

func boxBlurVertical(img *image.RGBA, radius int, scratch []byte) {
	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	if radius < 1 || width == 0 || height == 0 || len(scratch) < len(img.Pix) {
		return
	}
	copy(scratch, img.Pix)
	source := scratch
	window := 2*radius + 1
	for x := range width {
		var red, green, blue, alpha int
		for offset := -radius; offset <= radius; offset++ {
			index := clamp(offset, 0, height-1)*img.Stride + x*channelCount
			red += int(source[index])
			green += int(source[index+1])
			blue += int(source[index+2])
			alpha += int(source[index+3])
		}
		for y := range height {
			index := y*img.Stride + x*channelCount
			img.Pix[index] = roundedByte(red, window)
			img.Pix[index+1] = roundedByte(green, window)
			img.Pix[index+2] = roundedByte(blue, window)
			img.Pix[index+3] = roundedByte(alpha, window)
			remove := clamp(y-radius, 0, height-1)*img.Stride + x*channelCount
			add := clamp(y+radius+1, 0, height-1)*img.Stride + x*channelCount
			red += int(source[add]) - int(source[remove])
			green += int(source[add+1]) - int(source[remove+1])
			blue += int(source[add+2]) - int(source[remove+2])
			alpha += int(source[add+3]) - int(source[remove+3])
		}
	}
}

func clamp(value, low, high int) int {
	return min(max(value, low), high)
}

func roundedByte(value, count int) uint8 {
	if count == 0 {
		return 0
	}
	result := (value + count/2) / count
	return uint8(max(0, min(result, 255)))
}

func roundedByte64(value, count uint64) uint8 {
	if count == 0 {
		return 0
	}
	result := (value + count/2) / count
	return uint8(min(result, 255))
}
