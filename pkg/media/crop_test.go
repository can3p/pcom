package media

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCropRect(t *testing.T) {
	t.Parallel()

	nan := math.NaN()

	tests := []struct {
		name            string
		w, h            int
		c               Crop
		left, top, side int
		wantErr         bool
	}{
		{name: "inside", w: 200, h: 100, c: Crop{Left: 0.5, Top: 0.25, Size: 0.25}, left: 100, top: 25, side: 50},
		{name: "whole short side", w: 200, h: 100, c: Crop{Left: 0, Top: 0, Size: 0.5}, left: 0, top: 0, side: 100},
		{name: "portrait image", w: 100, h: 200, c: Crop{Left: 0, Top: 0.5, Size: 1}, left: 0, top: 100, side: 100},
		{name: "slack past the right edge is clamped", w: 100, h: 100, c: Crop{Left: 0.505, Top: 0, Size: 0.5}, left: 50, top: 0, side: 50},
		{name: "slack past the bottom edge is clamped", w: 100, h: 100, c: Crop{Left: 0, Top: 0.505, Size: 0.5}, left: 0, top: 50, side: 50},
		{name: "slightly negative origin is clamped", w: 100, h: 100, c: Crop{Left: -0.005, Top: -0.005, Size: 0.5}, left: 0, top: 0, side: 50},
		{name: "slightly oversized square is clamped", w: 100, h: 100, c: Crop{Left: 0, Top: 0, Size: 1.005}, left: 0, top: 0, side: 100},
		{name: "reaches far past the right edge", w: 100, h: 100, c: Crop{Left: 0.6, Top: 0, Size: 0.5}, wantErr: true},
		{name: "reaches far past the bottom edge", w: 100, h: 100, c: Crop{Left: 0, Top: 0.6, Size: 0.5}, wantErr: true},
		{name: "taller than the image", w: 200, h: 100, c: Crop{Left: 0, Top: 0, Size: 0.7}, wantErr: true},
		{name: "negative origin", w: 100, h: 100, c: Crop{Left: -0.1, Top: 0, Size: 0.5}, wantErr: true},
		{name: "negative top", w: 100, h: 100, c: Crop{Left: 0, Top: -0.1, Size: 0.5}, wantErr: true},
		{name: "zero size", w: 100, h: 100, c: Crop{Size: 0}, wantErr: true},
		{name: "negative size", w: 100, h: 100, c: Crop{Size: -0.5}, wantErr: true},
		{name: "size under one pixel", w: 100, h: 100, c: Crop{Size: 0.001}, wantErr: true},
		{name: "NaN size", w: 100, h: 100, c: Crop{Size: nan}, wantErr: true},
		{name: "NaN left", w: 100, h: 100, c: Crop{Left: nan, Size: 0.5}, wantErr: true},
		{name: "NaN top", w: 100, h: 100, c: Crop{Top: nan, Size: 0.5}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			left, top, side, err := cropRect(tt.w, tt.h, tt.c)
			if tt.wantErr {
				require.ErrorIs(t, err, ErrBadCrop)
				return
			}

			require.NoError(t, err)
			require.Equal(t, [3]int{tt.left, tt.top, tt.side}, [3]int{left, top, side})
		})
	}
}

var (
	red  = color.NRGBA{R: 255, A: 255}
	blue = color.NRGBA{B: 255, A: 255}
)

// halves is a w×h image whose left half is red and right half blue.
func halves(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			if x < w/2 {
				img.SetNRGBA(x, y, red)
			} else {
				img.SetNRGBA(x, y, blue)
			}
		}
	}

	return img
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()

	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))

	return buf.Bytes()
}

func encodeJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()

	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, img, &jpeg.Options{Quality: 100}))

	return buf.Bytes()
}

// withOrientation inserts an EXIF APP1 segment with the orientation tag right
// after the SOI marker of a JPEG.
func withOrientation(t *testing.T, jpg []byte, orientation byte) []byte {
	t.Helper()

	app1 := []byte{
		0xFF, 0xE1, 0x00, 0x22, // APP1, length 34
		'E', 'x', 'i', 'f', 0, 0,
		'M', 'M', 0x00, 0x2A, 0x00, 0x00, 0x00, 0x08, // TIFF header, IFD at 8
		0x00, 0x01, // one entry
		0x01, 0x12, 0x00, 0x03, 0x00, 0x00, 0x00, 0x01, 0x00, orientation, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, // no next IFD
	}

	out := append([]byte{}, jpg[:2]...)
	out = append(out, app1...)

	return append(out, jpg[2:]...)
}

func decodeJPEG(t *testing.T, b []byte) image.Image {
	t.Helper()

	img, err := jpeg.Decode(bytes.NewReader(b))
	require.NoError(t, err)

	return img
}

// requireColor checks the pixel at (x, y) is close to want.
func requireColor(t *testing.T, img image.Image, x, y int, want color.NRGBA) {
	t.Helper()

	r, g, b, _ := img.At(x, y).RGBA()
	got := [3]int{int(r >> 8), int(g >> 8), int(b >> 8)}

	for i, w := range [3]int{int(want.R), int(want.G), int(want.B)} {
		require.InDelta(t, w, got[i], 24, "pixel (%d,%d) is %v, want about %v", x, y, got, want)
	}
}

func TestCropSquare_Region(t *testing.T) {
	t.Parallel()

	src := encodePNG(t, halves(100, 50))

	tests := []struct {
		name string
		c    Crop
		want color.NRGBA
	}{
		{"left half", Crop{Left: 0, Top: 0, Size: 0.5}, red},
		{"right half", Crop{Left: 0.5, Top: 0, Size: 0.5}, blue},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			out, err := CropSquare(src, tt.c, 20)
			require.NoError(t, err)

			cfg, format, err := image.DecodeConfig(bytes.NewReader(out))
			require.NoError(t, err)
			require.Equal(t, "jpeg", format)
			require.Equal(t, 20, cfg.Width)
			require.Equal(t, 20, cfg.Height)

			img := decodeJPEG(t, out)
			requireColor(t, img, 2, 2, tt.want)
			requireColor(t, img, 17, 17, tt.want)
		})
	}
}

func TestCropSquare_StraddlesBoundary(t *testing.T) {
	t.Parallel()

	// a 50px square at x=25 covers the red/blue edge at x=50
	out, err := CropSquare(encodePNG(t, halves(100, 50)), Crop{Left: 0.25, Top: 0, Size: 0.5}, 20)
	require.NoError(t, err)

	img := decodeJPEG(t, out)
	requireColor(t, img, 2, 10, red)
	requireColor(t, img, 17, 10, blue)
}

func TestCropSquare_BadCrop(t *testing.T) {
	t.Parallel()

	src := encodePNG(t, halves(100, 50))

	_, err := CropSquare(src, Crop{Left: 0.9, Top: 0, Size: 0.5}, 20)
	require.ErrorIs(t, err, ErrBadCrop)
}

func TestCropSquare_Unreadable(t *testing.T) {
	t.Parallel()

	_, err := CropSquare([]byte("not an image"), Crop{Size: 0.5}, 20)
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrBadCrop)
}

func TestCropSquare_Autorotates(t *testing.T) {
	t.Parallel()

	// stored 40×20 with red left, blue right; orientation 6 shows it turned
	// 90° clockwise: 20×40, red on top, blue at the bottom
	src := withOrientation(t, encodeJPEG(t, halves(40, 20)), 6)

	tests := []struct {
		name string
		c    Crop
		want color.NRGBA
	}{
		{"top of the shown image", Crop{Left: 0, Top: 0, Size: 1}, red},
		{"bottom of the shown image", Crop{Left: 0, Top: 0.5, Size: 1}, blue},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// a square this size and place only exists in the rotated image
			out, err := CropSquare(src, tt.c, 16)
			require.NoError(t, err)

			img := decodeJPEG(t, out)
			require.Equal(t, 16, img.Bounds().Dx())
			requireColor(t, img, 8, 8, tt.want)
		})
	}
}

func TestCropSquare_FlattensAlphaOnWhite(t *testing.T) {
	t.Parallel()

	img := image.NewNRGBA(image.Rect(0, 0, 40, 40))
	for y := range 40 {
		for x := range 40 {
			if x < 20 {
				img.SetNRGBA(x, y, color.NRGBA{R: 255, A: 255})
			} // right half stays fully transparent
		}
	}

	out, err := CropSquare(encodePNG(t, img), Crop{Left: 0, Top: 0, Size: 1}, 20)
	require.NoError(t, err)

	got := decodeJPEG(t, out)
	requireColor(t, got, 3, 10, red)
	requireColor(t, got, 16, 10, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
}

func TestCropSquare_StripsMetadata(t *testing.T) {
	t.Parallel()

	src := withOrientation(t, encodeJPEG(t, halves(40, 40)), 1)

	out, err := CropSquare(src, Crop{Size: 1}, 16)
	require.NoError(t, err)
	require.False(t, bytes.Contains(out, []byte("Exif")), "metadata must be stripped")
}
