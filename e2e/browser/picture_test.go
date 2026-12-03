//go:build browser

package browser_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/can3p/pcom/e2e"
	"github.com/can3p/pcom/e2e/browser"
	"github.com/can3p/pcom/pkg/testutil/factory"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

// pictureFile writes a 300x200 PNG (wider than tall, so the crop has room to
// move) and returns its path.
func pictureFile(t *testing.T) string {
	t.Helper()

	img := image.NewRGBA(image.Rect(0, 0, 300, 200))
	for y := range 200 {
		for x := range 300 {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 120, A: 255})
		}
	}

	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))

	path := filepath.Join(t.TempDir(), "me.png")
	require.NoError(t, os.WriteFile(path, buf.Bytes(), 0o600))

	return path
}

// The profile picture: upload, crop, save, cancel and remove.
func TestPicture_UploadCancelRemove(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	app := e2e.Start(t, e2e.WithRealAssets())
	user := browser.NewUser(t, app)

	page := browser.Page(t, app, browser.As(user))
	acceptDialogs(page)

	_, err := page.Goto("/controls/settings")
	require.NoError(t, err)

	form := page.GetByTestId("picture-form")
	upload := form.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Upload picture"})
	stage := form.GetByRole("img", playwright.LocatorGetByRoleOptions{Name: "The picture inside the circle"})
	file := form.GetByLabel("Picture file")
	zoom := form.GetByLabel("Zoom")
	save := form.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save picture"})

	// Cancel first: the cropper opens and closes, nothing is saved.
	require.NoError(t, browser.Expect.Locator(upload).ToBeVisible())
	require.NoError(t, file.SetInputFiles(pictureFile(t)))
	require.NoError(t, browser.Expect.Locator(stage).ToBeVisible())
	require.NoError(t, browser.Expect.Locator(zoom).ToBeVisible())

	require.NoError(t, form.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Cancel"}).Click())
	require.NoError(t, browser.Expect.Locator(stage).ToBeHidden())
	require.NoError(t, browser.Expect.Locator(upload).ToBeVisible())

	u, err := factory.GetUser(ctx, app.DB, user.ID)
	require.NoError(t, err)
	require.Nil(t, u.AvatarUploadID)

	// Upload, move, zoom, save.
	require.NoError(t, file.SetInputFiles(pictureFile(t)))
	require.NoError(t, browser.Expect.Locator(stage).ToBeVisible())

	require.NoError(t, stage.Focus())

	for range 5 {
		require.NoError(t, stage.Press("ArrowLeft"))
	}

	require.NoError(t, zoom.Fill("2"))
	require.NoError(t, save.Click())

	require.NoError(t, browser.Expect.Locator(form.GetByText("Saved")).ToBeVisible())

	current := form.GetByRole("img", playwright.LocatorGetByRoleOptions{Name: "Your picture"})
	require.NoError(t, browser.Expect.Locator(current).ToBeVisible())
	require.NoError(t, browser.Expect.Locator(current).ToHaveAttribute("src", regexp.MustCompile(`/avatar$`)))
	require.NoError(t, browser.Expect.Locator(form.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Change picture"})).ToBeVisible())
	require.NoError(t, browser.Expect.Locator(stage).ToBeHidden())

	require.Eventually(t, func() bool {
		v, err := current.Evaluate(`el => el.complete && el.naturalWidth > 0`, nil)
		return err == nil && v == true
	}, 10*time.Second, 100*time.Millisecond, "the saved picture loads")

	u, err = factory.GetUser(ctx, app.DB, user.ID)
	require.NoError(t, err)
	require.NotNil(t, u.AvatarUploadID)

	up, err := factory.GetMediaUploadByFname(ctx, app.DB, u.AvatarFname())
	require.NoError(t, err)
	require.Equal(t, *u.AvatarUploadID, up.ID)
	require.Equal(t, "image/jpeg", up.ContentType)

	// Remove: the page reloads without a picture.
	require.NoError(t, form.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove"}).Click())
	require.NoError(t, browser.Expect.Locator(form.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Upload picture"})).ToBeVisible())
	require.NoError(t, browser.Expect.Locator(form.GetByRole("img", playwright.LocatorGetByRoleOptions{Name: "Your picture"})).ToHaveCount(0))

	u, err = factory.GetUser(ctx, app.DB, user.ID)
	require.NoError(t, err)
	require.Nil(t, u.AvatarUploadID)
}
