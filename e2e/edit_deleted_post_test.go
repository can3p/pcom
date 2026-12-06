package e2e_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"github.com/can3p/pcom/e2e"
	"github.com/can3p/pcom/pkg/links"
	"github.com/can3p/pcom/pkg/model"
	"github.com/can3p/pcom/pkg/testutil"
	"github.com/can3p/pcom/pkg/testutil/factory"
	"github.com/stretchr/testify/require"
)

// A tab still editing a post that another tab deleted is told so on its next
// save, and can keep its text as a new draft; somebody else sending the same
// saves learns nothing.
func TestEditPost_DeletedInAnotherTab(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	app := e2e.Start(t)
	author, c := newLoggedIn(t, app)
	_, stranger := newLoggedIn(t, app)
	post := testutil.Must(factory.Post(ctx, app.DB, author.ID, factory.Published()))(t)

	save := func(c *e2e.Client, action string) *e2e.Response {
		return c.PostForm("/controls/form/edit_post", url.Values{
			"post_id": {post.ID}, "post_rev": {"1"}, "subject": {"Mine"}, "body": {"typed in the other tab"},
			"visibility": {string(model.PostVisibilityDirectOnly)}, "save_action": {action},
		})
	}

	require.Equal(t, links.Link("controls"), save(c, "delete").RequireStatus(http.StatusOK).Header.Get("HX-Redirect"))

	for _, action := range []string{"autosave", "save_post", "publish", "take_over", "delete"} {
		stranger.PostForm("/controls/form/edit_post", url.Values{
			"post_id": {post.ID}, "save_action": {action}, "visibility": {string(model.PostVisibilityDirectOnly)},
		}).RequireStatus(http.StatusNotFound)

		res := save(c, action).RequireStatus(http.StatusOK)
		require.Equal(t, "#last_draft_save", res.Header.Get("HX-Retarget"), action)

		notice := res.Doc().Find("[data-save-conflict]")
		require.Contains(t, notice.Text(), "This post was deleted on another device or tab", action)

		var choices []string
		notice.Find("button").Each(func(_ int, b *goquery.Selection) {
			choices = append(choices, strings.TrimSpace(b.Text()))
		})
		require.Equal(t, []string{"Save mine as a new draft"}, choices, action)
	}

	require.Empty(t, testutil.Must(factory.ListPosts(ctx, app.DB, author.ID))(t))
	save(stranger, "save_copy").RequireStatus(http.StatusNotFound)

	res := save(c, "save_copy").RequireStatus(http.StatusOK)

	list := testutil.Must(factory.ListPosts(ctx, app.DB, author.ID))(t)
	require.Len(t, list, 1)
	require.Equal(t, "typed in the other tab", list[0].Body)
	require.Nil(t, list[0].PublishedAt)
	require.Equal(t, links.Link("edit_post", list[0].ID), res.Header.Get("HX-Redirect"))
}
