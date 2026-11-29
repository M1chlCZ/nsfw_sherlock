package engine

import (
	"bytes"
	"errors"
	"fmt"
	"image"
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
	if len(data) >= 6 && (bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a"))) {
		animation, err := gif.DecodeAll(bytes.NewReader(data))
		if err != nil {
			return nil, 0, fmt.Errorf("%w: %w", ErrUnsupportedImage, err)
		}
		total := len(animation.Image)
		if total == 0 {
			return nil, 0, fmt.Errorf("%w: the GIF has no frames", ErrUnsupportedImage)
		}
		count := min(total, maxGIFFrames)
		frames := make([]decodedFrame, 0, count)
		for i := range count {
			index := i * total / count
			frame := animation.Image[index]
			bounds := frame.Bounds()
			if limits.MaxPixels > 0 && int64(bounds.Dx())*int64(bounds.Dy()) > limits.MaxPixels {
				return nil, 0, fmt.Errorf("%w: %dx%d pixels", ErrImageTooLarge, bounds.Dx(), bounds.Dy())
			}
			frames = append(frames, decodedFrame{image: frame, index: index + 1})
		}
		return frames, total, nil
	}
	img, err := decodeImage(data, limits)
	if err != nil {
		return nil, 0, err
	}
	return []decodedFrame{{image: img, index: 1}}, 1, nil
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
