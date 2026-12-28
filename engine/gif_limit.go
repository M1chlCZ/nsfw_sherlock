package engine

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image/gif"
	"io"
	"math"
)

// maxGIFFramesToDecode bounds the work and allocations in [gif.DecodeAll].
const maxGIFFramesToDecode = 240

type gifPreflight struct {
	canvasWidth    int
	canvasHeight   int
	frames         int
	maxFramePixels int64
	totalPixels    int64
}

// validateGIFFrames checks the compressed stream before DecodeAll allocates
// a paletted buffer for every frame. The total budget is eight single-image
// pixel limits, while the frame cap also bounds many tiny frames.
func validateGIFFrames(data []byte, limits Limits) error {
	config, err := gif.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnsupportedImage, err)
	}
	info := gifPreflight{canvasWidth: config.Width, canvasHeight: config.Height}
	if err := scanGIFFrames(data, &info); err != nil {
		return fmt.Errorf("%w: %w", ErrUnsupportedImage, err)
	}
	if info.frames == 0 {
		return fmt.Errorf("%w: the GIF has no frames", ErrUnsupportedImage)
	}
	if info.frames > maxGIFFramesToDecode {
		return fmt.Errorf(
			"%w: GIF has %d frames; limit is %d",
			ErrImageTooLarge,
			info.frames,
			maxGIFFramesToDecode,
		)
	}
	if info.canvasWidth <= 0 || info.canvasHeight <= 0 {
		return fmt.Errorf("%w: the GIF has no canvas", ErrUnsupportedImage)
	}
	if limits.MaxPixels <= 0 {
		return nil
	}
	if int64(info.canvasWidth)*int64(info.canvasHeight) > limits.MaxPixels ||
		info.maxFramePixels > limits.MaxPixels {
		return fmt.Errorf("%w: GIF dimensions exceed the pixel limit", ErrImageTooLarge)
	}
	if gifPixelBudgetExceeded(info.totalPixels, limits.MaxPixels) {
		return fmt.Errorf("%w: GIF decoded pixel budget exceeded", ErrImageTooLarge)
	}
	return nil
}

// validateDecodedGIFFrames repeats the allocation limits after decoding so a
// parser differential cannot pass unbounded frame statistics to compositing.
func validateDecodedGIFFrames(animation *gif.GIF, limits Limits) error {
	if len(animation.Image) > maxGIFFramesToDecode {
		return fmt.Errorf(
			"%w: GIF has %d frames; limit is %d",
			ErrImageTooLarge,
			len(animation.Image),
			maxGIFFramesToDecode,
		)
	}
	if limits.MaxPixels <= 0 {
		return nil
	}
	var totalPixels int64
	for _, frame := range animation.Image {
		bounds := frame.Bounds()
		pixels := int64(bounds.Dx()) * int64(bounds.Dy())
		if pixels > limits.MaxPixels {
			return fmt.Errorf("%w: GIF dimensions exceed the pixel limit", ErrImageTooLarge)
		}
		if pixels > 0 && totalPixels > math.MaxInt64-pixels {
			return fmt.Errorf("%w: GIF decoded pixel budget exceeded", ErrImageTooLarge)
		}
		totalPixels += pixels
	}
	if gifPixelBudgetExceeded(totalPixels, limits.MaxPixels) {
		return fmt.Errorf("%w: GIF decoded pixel budget exceeded", ErrImageTooLarge)
	}
	return nil
}

// gifPixelBudgetExceeded avoids multiplying a configured limit, which could
// overflow, when comparing the cumulative decoded pixels with eight images.
func gifPixelBudgetExceeded(totalPixels, maxPixels int64) bool {
	return totalPixels > maxPixels && (totalPixels-1)/maxPixels >= maxGIFFrames
}

func scanGIFFrames(data []byte, info *gifPreflight) error {
	if len(data) < 13 {
		return io.ErrUnexpectedEOF
	}
	offset := 13 // Header and logical screen descriptor.
	if data[10]&0x80 != 0 {
		offset += gifColorTableSize(data[10])
		if offset > len(data) {
			return io.ErrUnexpectedEOF
		}
	}
	for offset < len(data) {
		marker := data[offset]
		offset++
		switch marker {
		case 0x3b: // Trailer.
			return nil
		case 0x21: // Extension introducer and label.
			if offset >= len(data) {
				return io.ErrUnexpectedEOF
			}
			label := data[offset]
			offset++
			var err error
			offset, err = skipGIFExtension(data, offset, label)
			if err != nil {
				return err
			}
		case 0x2c: // Image descriptor.
			if len(data)-offset < 9 {
				return io.ErrUnexpectedEOF
			}
			left := int(binary.LittleEndian.Uint16(data[offset : offset+2]))
			top := int(binary.LittleEndian.Uint16(data[offset+2 : offset+4]))
			width := int(binary.LittleEndian.Uint16(data[offset+4 : offset+6]))
			height := int(binary.LittleEndian.Uint16(data[offset+6 : offset+8]))
			packed := data[offset+8]
			offset += 9
			if packed&0x80 != 0 {
				offset += gifColorTableSize(packed)
				if offset > len(data) {
					return io.ErrUnexpectedEOF
				}
			}
			if offset >= len(data) {
				return io.ErrUnexpectedEOF
			}
			offset++ // LZW minimum code size.
			var err error
			offset, err = skipGIFSubBlocks(data, offset)
			if err != nil {
				return err
			}
			pixels := int64(width) * int64(height)
			info.frames++
			info.totalPixels += pixels
			info.maxFramePixels = max(info.maxFramePixels, pixels)
			info.canvasWidth = max(info.canvasWidth, left+width)
			info.canvasHeight = max(info.canvasHeight, top+height)
		default:
			return fmt.Errorf("gif: unknown block type: 0x%.2x", marker)
		}
	}
	return io.ErrUnexpectedEOF
}

// skipGIFExtension follows the block widths used by image/gif's decoder.
// In particular, an application extension's zero size byte is a header, not
// the terminator of the extension.
func skipGIFExtension(data []byte, offset int, label byte) (int, error) {
	switch label {
	case 0x01: // Plain text: a fixed 13-byte header, then sub-blocks.
		if len(data)-offset < 13 {
			return 0, io.ErrUnexpectedEOF
		}
		return skipGIFSubBlocks(data, offset+13)
	case 0xf9: // Graphic control: size, flags, delay, transparent index, terminator.
		if len(data)-offset < 6 {
			return 0, io.ErrUnexpectedEOF
		}
		if data[offset] != 4 || data[offset+5] != 0 {
			return 0, fmt.Errorf("gif: invalid graphic control extension")
		}
		return offset + 6, nil
	case 0xfe: // Comment: sub-blocks only.
		return skipGIFSubBlocks(data, offset)
	case 0xff: // Application: size byte and header, then sub-blocks.
		if offset >= len(data) {
			return 0, io.ErrUnexpectedEOF
		}
		size := int(data[offset])
		offset++
		if size > len(data)-offset {
			return 0, io.ErrUnexpectedEOF
		}
		return skipGIFSubBlocks(data, offset+size)
	default:
		return 0, fmt.Errorf("gif: unknown extension 0x%.2x", label)
	}
}

func gifColorTableSize(packed byte) int {
	return 3 * (1 << ((packed & 0x07) + 1))
}

func skipGIFSubBlocks(data []byte, offset int) (int, error) {
	for {
		if offset >= len(data) {
			return 0, io.ErrUnexpectedEOF
		}
		size := int(data[offset])
		offset++
		if size == 0 {
			return offset, nil
		}
		if size > len(data)-offset {
			return 0, io.ErrUnexpectedEOF
		}
		offset += size
	}
}
