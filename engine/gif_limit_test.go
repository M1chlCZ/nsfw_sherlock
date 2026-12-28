package engine

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"testing"
)

func gifWithFrames(t *testing.T, count, width, height int) []byte {
	t.Helper()
	palette := color.Palette{color.Black, color.White}
	animation := &gif.GIF{
		Image:  make([]*image.Paletted, count),
		Delay:  make([]int, count),
		Config: image.Config{ColorModel: palette, Width: width, Height: height},
	}
	for index := range animation.Image {
		animation.Image[index] = image.NewPaletted(image.Rect(0, 0, width, height), palette)
	}
	var buffer bytes.Buffer
	if err := gif.EncodeAll(&buffer, animation); err != nil {
		t.Fatalf("encode gif: %v", err)
	}
	return buffer.Bytes()
}

func TestGIFFrameCountLimit(t *testing.T) {
	data := gifWithFrames(t, maxGIFFramesToDecode+1, 1, 1)
	_, _, err := decodeGIFFrames(data, Limits{})
	if !errors.Is(err, ErrImageTooLarge) {
		t.Fatalf("decodeGIFFrames() error = %v, want ErrImageTooLarge", err)
	}
}

func TestGIFDecodedPixelBudget(t *testing.T) {
	data := gifWithFrames(t, maxGIFFrames+1, 2, 2)
	_, _, err := decodeGIFFrames(data, Limits{MaxPixels: 4})
	if !errors.Is(err, ErrImageTooLarge) {
		t.Fatalf("decodeGIFFrames() error = %v, want ErrImageTooLarge", err)
	}
}

func TestGIFSamplingStillSupportsLongerAnimations(t *testing.T) {
	data := gifWithFrames(t, maxGIFFrames+1, 1, 1)
	frames, total, err := decodeGIFFrames(data, Limits{MaxPixels: 1000})
	if err != nil {
		t.Fatalf("decodeGIFFrames() error = %v", err)
	}
	if total != maxGIFFrames+1 || len(frames) != maxGIFFrames {
		t.Fatalf("frames = %d/%d, want %d/%d", len(frames), total, maxGIFFrames, maxGIFFrames+1)
	}
}

func gifPayload(data []byte) []byte {
	offset := 13
	if data[10]&0x80 != 0 {
		offset += gifColorTableSize(data[10])
	}
	return data[offset : len(data)-1]
}

func gifWithHiddenFramesAfterExtension(t *testing.T, extension []byte) []byte {
	t.Helper()
	visible := gifWithFrames(t, 1, 1, 1)
	hidden := gifWithFrames(t, maxGIFFramesToDecode+1, 1, 1)
	var data bytes.Buffer
	data.Write(visible[:len(visible)-1])
	data.Write(extension)
	data.Write(gifPayload(hidden))
	data.Write([]byte{0x3b})
	return data.Bytes()
}

func TestGIFPreflightCountsFramesAfterExtensionHeaders(t *testing.T) {
	application := []byte{0x21, 0xff, 0x00, 0x3b}
	application = append(application, make([]byte, 59)...)
	application = append(application, 0x00)
	plainText := []byte{0x21, 0x01, 0x00, 0x3b}
	plainText = append(plainText, make([]byte, 11)...)
	plainText = append(plainText, 0x00)

	for _, test := range []struct {
		name      string
		extension []byte
	}{
		{name: "application", extension: application},
		{name: "plain text", extension: plainText},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := gifWithHiddenFramesAfterExtension(t, test.extension)
			animation, err := gif.DecodeAll(bytes.NewReader(data))
			if err != nil {
				t.Fatalf("constructed GIF does not decode: %v", err)
			}
			if len(animation.Image) != maxGIFFramesToDecode+2 {
				t.Fatalf("constructed GIF has %d frames, want %d", len(animation.Image), maxGIFFramesToDecode+2)
			}

			_, _, err = decodeGIFFrames(data, Limits{MaxPixels: 1000})
			if !errors.Is(err, ErrImageTooLarge) {
				t.Fatalf("decodeGIFFrames() error = %v, want ErrImageTooLarge", err)
			}
		})
	}
}
