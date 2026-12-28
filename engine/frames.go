package engine

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/gif"
)

// maxGIFFrames bounds how many frames of an animated GIF are analyzed.
const maxGIFFrames = 8

type decodedFrame struct {
	image image.Image
	index int
}

func decodeFrames(data []byte, limits Limits) ([]decodedFrame, int, error) {
	if limits.MaxBytes > 0 && int64(len(data)) > limits.MaxBytes {
		return nil, 0, fmt.Errorf("%w: %d bytes", ErrImageTooLarge, len(data))
	}
	if isGIF(data) {
		return decodeGIFFrames(data, limits)
	}
	img, err := decodeImage(data, limits)
	if err != nil {
		return nil, 0, err
	}
	return []decodedFrame{{image: img, index: 1}}, 1, nil
}

func isGIF(data []byte) bool {
	return len(data) >= 6 &&
		(bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a")))
}

func decodeGIFFrames(data []byte, limits Limits) ([]decodedFrame, int, error) {
	if err := validateGIFFrames(data, limits); err != nil {
		return nil, 0, err
	}
	animation, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %w", ErrUnsupportedImage, err)
	}
	total := len(animation.Image)
	if total == 0 {
		return nil, 0, fmt.Errorf("%w: the GIF has no frames", ErrUnsupportedImage)
	}
	if err := validateDecodedGIFFrames(animation, limits); err != nil {
		return nil, 0, err
	}
	canvasWidth, canvasHeight := gifCanvasSize(animation)
	if canvasWidth <= 0 || canvasHeight <= 0 {
		return nil, 0, fmt.Errorf("%w: the GIF has no canvas", ErrUnsupportedImage)
	}
	if limits.MaxPixels > 0 && int64(canvasWidth)*int64(canvasHeight) > limits.MaxPixels {
		return nil, 0, fmt.Errorf("%w: %dx%d pixels", ErrImageTooLarge, canvasWidth, canvasHeight)
	}
	count := min(total, maxGIFFrames)
	indices := make([]int, count)
	slots := make(map[int]int, count)
	for i := range count {
		index := i * total / count
		indices[i] = index
		slots[index] = i
	}
	frames := make([]decodedFrame, count)
	canvas := image.NewRGBA(image.Rect(0, 0, canvasWidth, canvasHeight))
	var previous *image.RGBA
	for i := 0; i <= indices[count-1]; i++ {
		if i > 0 {
			applyDisposal(canvas, animation, i-1, previous)
		}
		snapshot := image.NewRGBA(canvas.Bounds())
		draw.Draw(snapshot, snapshot.Bounds(), canvas, image.Point{}, draw.Src)
		frame := animation.Image[i]
		draw.Draw(canvas, frame.Bounds(), frame, frame.Bounds().Min, draw.Over)
		if slot, ok := slots[i]; ok {
			rendered := image.NewRGBA(canvas.Bounds())
			draw.Draw(rendered, rendered.Bounds(), canvas, image.Point{}, draw.Src)
			frames[slot] = decodedFrame{image: rendered, index: i + 1}
		}
		previous = snapshot
	}
	return frames, total, nil
}

func gifCanvasSize(animation *gif.GIF) (int, int) {
	width, height := animation.Config.Width, animation.Config.Height
	if width > 0 && height > 0 {
		return width, height
	}
	for _, frame := range animation.Image {
		bounds := frame.Bounds()
		width = max(width, bounds.Max.X)
		height = max(height, bounds.Max.Y)
	}
	return width, height
}

func applyDisposal(canvas *image.RGBA, animation *gif.GIF, index int, previous *image.RGBA) {
	switch disposalAt(animation, index) {
	case gif.DisposalBackground:
		frame := animation.Image[index]
		draw.Draw(
			canvas,
			frame.Bounds().Intersect(canvas.Bounds()),
			image.Transparent,
			image.Point{},
			draw.Src,
		)
	case gif.DisposalPrevious:
		if previous != nil {
			draw.Draw(canvas, canvas.Bounds(), previous, image.Point{}, draw.Src)
		}
	}
}

func disposalAt(animation *gif.GIF, index int) byte {
	if index < 0 || index >= len(animation.Disposal) {
		return gif.DisposalNone
	}
	return animation.Disposal[index]
}

// DecodeFrame returns one frame of an image. The index is 1-based; an index
// outside the sampled frames falls back to the first frame. It is used by the
// annotation endpoint to draw boxes on the frame that produced the verdict.
func DecodeFrame(data []byte, index int, limits Limits) (image.Image, error) {
	frames, _, err := decodeFrames(data, limits)
	if err != nil {
		return nil, err
	}
	if len(frames) == 0 {
		return nil, errors.New("engine: no frames")
	}
	for _, frame := range frames {
		if frame.index == index {
			return frame.image, nil
		}
	}
	return frames[0].image, nil
}
