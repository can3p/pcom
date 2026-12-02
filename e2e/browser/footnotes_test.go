//go:build browser

package browser_test

import (
	"context"
	"regexp"
	"testing"

	"github.com/can3p/pcom/e2e"
	"github.com/can3p/pcom/e2e/browser"
	"github.com/can3p/pcom/pkg/model"
	"github.com/can3p/pcom/pkg/testutil/factory"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func publishBody(t *testing.T, app *e2e.App, userID, body string) *model.Post {
	t.Helper()

	post, err := factory.Post(context.Background(), app.DB, userID,
		factory.Published(),
		factory.Visibility(model.PostVisibilityPublic),
		func(p *model.Post) { p.Body = body },
	)
	require.NoError(t, err)

	return post
}

func footnoteRef(scope playwright.Locator, n string) playwright.Locator {
	return scope.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: n, Exact: new(true)})
}

// On a page of several posts, each number opens its own post's note; a second click on it, Esc or the
// close button closes it.
func TestFootnotes_PopoverPerPost(t *testing.T) {
	t.Parallel()

	app := e2e.Start(t, e2e.WithRealAssets())
	user := browser.NewUser(t, app)
	publishBody(t, app, user.ID, "Alpha claim[^src].\n\n[^src]: Alpha note with **bold**.")
	publishBody(t, app, user.ID, "Beta claim[^1].\n\n[^1]: Beta note.")

	page := browser.Page(t, app, browser.As(user))
	_, err := page.Goto("/users/" + user.Username)
	require.NoError(t, err)

	alpha := page.Locator(".prose", playwright.PageLocatorOptions{HasText: "Alpha claim"})
	beta := page.Locator(".prose", playwright.PageLocatorOptions{HasText: "Beta claim"})
	pop := page.GetByRole("note")

	require.NoError(t, footnoteRef(beta, "1").Click())
	require.NoError(t, browser.Expect.Locator(pop).ToBeVisible())
	require.NoError(t, browser.Expect.Locator(pop).ToContainText("Note 1"))
	require.NoError(t, browser.Expect.Locator(pop).ToContainText("Beta note."))
	require.NoError(t, browser.Expect.Locator(pop).Not().ToContainText("↩"))
	require.NoError(t, browser.Expect.Locator(footnoteRef(beta, "1")).ToHaveAttribute("aria-expanded", "true"))

	require.NoError(t, footnoteRef(beta, "1").Click())
	require.NoError(t, browser.Expect.Locator(pop).ToBeHidden())
	require.NoError(t, browser.Expect.Locator(footnoteRef(beta, "1")).ToHaveAttribute("aria-expanded", "false"))

	require.NoError(t, footnoteRef(alpha, "1").Click())
	require.NoError(t, browser.Expect.Locator(pop).ToContainText("Alpha note with bold."))
	require.NoError(t, browser.Expect.Locator(pop.Locator("strong")).ToHaveText("bold"))
	require.NoError(t, page.Keyboard().Press("Escape"))
	require.NoError(t, browser.Expect.Locator(pop).ToBeHidden())

	require.NoError(t, footnoteRef(alpha, "1").Click())
	require.NoError(t, pop.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Close"}).Click())
	require.NoError(t, browser.Expect.Locator(pop).ToBeHidden())

	// both lists are under their posts
	require.NoError(t, browser.Expect.Locator(alpha.Locator(".footnotes")).ToContainText("Alpha note with bold."))
	require.NoError(t, browser.Expect.Locator(beta.Locator(".footnotes")).ToContainText("Beta note."))
}

// A note referenced only from a spoiler is listed once the spoiler opens.
func TestFootnotes_SpoilerNoteShowsWhenOpened(t *testing.T) {
	t.Parallel()

	app := e2e.Start(t, e2e.WithRealAssets())
	user := browser.NewUser(t, app)
	post := publishBody(t, app, user.ID, "Intro[^a].\n\n{spoiler}\nTwist[^b].\n{/spoiler}\n\n[^a]: Note a.\n[^b]: Note b.")

	page := browser.Page(t, app, browser.As(user))
	_, err := page.Goto("/posts/" + post.ID)
	require.NoError(t, err)

	noteB := page.Locator(".footnotes li", playwright.PageLocatorOptions{HasText: "Note b."})
	require.NoError(t, browser.Expect.Locator(page.Locator(".footnotes li", playwright.PageLocatorOptions{HasText: "Note a."})).ToBeVisible())
	require.NoError(t, browser.Expect.Locator(noteB).ToBeHidden())

	require.NoError(t, page.Locator(".block-container-spoiler-summary").Click())
	require.NoError(t, browser.Expect.Locator(noteB).ToBeVisible())

	content := page.Locator(".block-container-spoiler-content")
	require.NoError(t, footnoteRef(content, "2").Click())
	require.NoError(t, browser.Expect.Locator(page.GetByRole("note")).ToContainText("Note b."))
}

// On a phone the note opens as a sheet at the bottom of the screen.
func TestFootnotes_SheetOnPhone(t *testing.T) {
	t.Parallel()

	app := e2e.Start(t, e2e.WithRealAssets())
	user := browser.NewUser(t, app)
	post := publishBody(t, app, user.ID, "Claim[^a].\n\n[^a]: The note.")

	page := browser.Page(t, app, browser.As(user), browser.Configure(func(cfg *playwright.BrowserNewContextOptions) {
		cfg.Viewport = &playwright.Size{Width: 390, Height: 800}
	}))
	_, err := page.Goto("/posts/" + post.ID)
	require.NoError(t, err)

	require.NoError(t, footnoteRef(page.Locator(".prose"), "1").Click())

	pop := page.GetByRole("note")
	require.NoError(t, browser.Expect.Locator(pop).ToContainText("The note."))
	require.NoError(t, browser.Expect.Locator(pop).ToHaveClass(regexp.MustCompile(`\bfn-pop--sheet\b`)))

	// it opens with a short slide, so its place is read from its style, not measured
	require.NoError(t, browser.Expect.Locator(pop).ToHaveCSS("position", "fixed"))
	require.NoError(t, browser.Expect.Locator(pop).ToHaveCSS("bottom", "0px"))
	require.NoError(t, browser.Expect.Locator(pop).ToHaveCSS("left", "0px"))
	require.NoError(t, browser.Expect.Locator(pop).ToHaveCSS("right", "0px"))
}
