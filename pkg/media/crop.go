package media

import (
	"errors"
	"fmt"
	"math"

	"github.com/davidbyttow/govips/v2/vips"
)

// avatarJPEGQuality is the quality a cropped picture is stored at; the media
// server scales it down for every use, so the loss never shows.
const avatarJPEGQuality = 90

// ErrBadCrop means the square doesn't fit inside the image.
var ErrBadCrop = errors.New("the square is outside the picture")

// Crop is a square inside an image, in fractions of the image as it is shown
// (EXIF orientation applied): Left and Size of its width, Top of its height.
type Crop struct {
	Left, Top, Size float64
}

// cropSlack is how far past the edge a crop may reach and still be clamped
// back: the browser's fractions carry rounding, not intent.
const cropSlack = 0.01

// CropSquare cuts the square out of the image, scales it to size×size pixels
// and returns it as JPEG without metadata. Transparency is put on white.
func CropSquare(src []byte, c Crop, size int) ([]byte, error) {
	if err := StartVips(); err != nil {
		return nil, err
	}

	img, err := vips.NewImageFromBuffer(src)
	if err != nil {
		return nil, fmt.Errorf("load: %w", err)
	}
	defer img.Close()

	// the media server serves the photo turned by its EXIF orientation, and the
	// crop is of what it showed
	if err := img.AutoRotate(); err != nil {
		return nil, fmt.Errorf("autorotate: %w", err)
	}

	left, top, side, err := cropRect(img.Width(), img.Height(), c)
	if err != nil {
		return nil, err
	}

	if err := img.ExtractArea(left, top, side, side); err != nil {
		return nil, fmt.Errorf("extract: %w", err)
	}

	if img.HasAlpha() {
		if err := img.Flatten(&vips.Color{R: 255, G: 255, B: 255}); err != nil {
			return nil, fmt.Errorf("flatten: %w", err)
		}
	}

	if err := img.Resize(float64(size)/float64(side), vips.KernelLanczos3); err != nil {
		return nil, fmt.Errorf("resize: %w", err)
	}

	params := vips.NewJpegExportParams()
	params.Quality = avatarJPEGQuality
	params.StripMetadata = true

	out, _, err := img.ExportJpeg(params)
	if err != nil {
		return nil, fmt.Errorf("export: %w", err)
	}

	return out, nil
}

// cropRect turns the fractions into pixels of a w×h image, clamping a square
// that reaches past an edge by no more than cropSlack.
func cropRect(w, h int, c Crop) (left, top, side int, err error) {
	if c.Size <= 0 || c.Left < -cropSlack || c.Top < -cropSlack ||
		math.IsNaN(c.Left) || math.IsNaN(c.Top) || math.IsNaN(c.Size) {
		return 0, 0, 0, ErrBadCrop
	}

	side = int(math.Round(c.Size * float64(w)))
	left = int(math.Round(c.Left * float64(w)))
	top = int(math.Round(c.Top * float64(h)))

	slackW := int(math.Ceil(cropSlack * float64(w)))
	slackH := int(math.Ceil(cropSlack * float64(h)))

	if side < 1 || side > min(w, h)+min(slackW, slackH) ||
		left+side > w+slackW || top+side > h+slackH {
		return 0, 0, 0, ErrBadCrop
	}

	side = min(side, w, h)
	left = max(0, min(left, w-side))
	top = max(0, min(top, h-side))

	return left, top, side, nil
}
