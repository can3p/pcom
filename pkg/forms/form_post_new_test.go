package forms_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/can3p/pcom/pkg/forms"
	"github.com/can3p/pcom/pkg/links"
	"github.com/can3p/pcom/pkg/mail"
	"github.com/can3p/pcom/pkg/model"
	"github.com/can3p/pcom/pkg/service"
	"github.com/can3p/pcom/pkg/service/posts"
	"github.com/can3p/pcom/pkg/service/registry"
	"github.com/can3p/pcom/pkg/service/subscriptions"
	"github.com/can3p/pcom/pkg/testutil"
	"github.com/can3p/pcom/pkg/testutil/factory"
	"github.com/can3p/pcom/pkg/testutil/fakequeue"
	"github.com/can3p/pcom/pkg/testutil/testdb"
	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/render"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
)

// missingID is a well-formed UUID that is never inserted: the tables use
// uuid columns, so a non-uuid string would fail in the driver instead of
// reaching the not-found path.
const missingID = "00000000-0000-0000-0000-000000000000"

// postsService is the service the forms call, over db and a queue that
// records the jobs instead of inserting them.
func postsService(db *sql.DB, q *fakequeue.Queue) *posts.Service {
	return registry.New(db, registry.Deps{Jobs: q}).Posts
}

// sentMails runs the jobs the posts service enqueued on q, in order, the
// way the workers do (the post-published job enqueues its mails, which run
// in turn), and returns the mails they build.
func sentMails(t *testing.T, ctx context.Context, db *sql.DB, q *fakequeue.Queue) []*mail.Envelope {
	t.Helper()

	svc := postsService(db, q)

	var out []*mail.Envelope

	for i := 0; i < len(q.Inserted()); i++ {
		var (
			env *mail.Envelope
			err error
		)

		switch a := q.Inserted()[i].(type) {
		case posts.PublishedArgs:
			err = svc.FanOutPublished(ctx, a)
		case posts.CommentPostedArgs:
			err = svc.FanOutComment(ctx, a)
		case posts.PromptMailArgs:
			env, err = svc.RenderPrompt(ctx, a)
		case posts.PromptAnswerMailArgs:
			env, err = svc.RenderPromptAnswer(ctx, a)
		case posts.NewPostMailArgs:
			env, err = svc.RenderNewPost(ctx, a)
		case posts.CommentMailArgs:
			env, err = svc.RenderComment(ctx, a)
		default:
			t.Fatalf("unexpected job %T", a)
		}

		require.NoError(t, err)

		if env != nil {
			out = append(out, env)
		}
	}

	return out
}

// renderStub makes c.HTML a no-op: the forms' fallback save action renders
// the form, and a bare test engine has no HTML renderer.
type renderStub struct{}

func (renderStub) Instance(string, any) render.Render { return renderInstance{} }

type renderInstance struct{}

func (renderInstance) Render(http.ResponseWriter) error     { return nil }
func (renderInstance) WriteContentType(http.ResponseWriter) {}

// newCtx returns a POST context whose engine can render, so a form's save
// action can run.
func newCtx(t *testing.T) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, r := gin.CreateTestContext(w)
	r.HTMLRender = renderStub{}
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)

	return c, w
}

func fillPost(form *forms.PostForm, action forms.PostFormAction) *forms.PostForm {
	form.Input.Subject = "A subject"
	form.Input.Body = "A body"
	form.Input.Visibility = model.PostVisibilityDirectOnly
	form.Input.SaveAction = action

	return form
}

// savePost saves the form, runs the returned action and returns the response.
func savePost(t *testing.T, ctx context.Context, db *sql.DB, form *forms.PostForm) *httptest.ResponseRecorder {
	t.Helper()
	c, w := newCtx(t)
	action := testutil.Must(form.Save(ctx))(t)
	action(c, form)

	return w
}

func TestNewPostFormNew(t *testing.T) {
	t.Parallel()

	db := testdb.New(t).DB
	ctx := context.Background()
	user := testutil.Must(factory.User(ctx, db))(t)
	asker := testutil.Must(factory.User(ctx, db))(t)
	prompt := testutil.Must(factory.PostPrompt(ctx, db, asker.ID, user.ID))(t)

	for _, tc := range []struct {
		name, promptID, wantPromptID string
	}{
		{"without a prompt id", "", ""},
		{"with a prompt addressed to the user", prompt.ID, prompt.ID},
		{"with an unknown prompt id", missingID, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			form := testutil.Must(forms.NewPostFormNew(ctx, postsService(db, fakequeue.New()), user, tc.promptID))(t)
			if tc.wantPromptID == "" {
				require.Nil(t, form.Prompt)
			} else {
				require.Equal(t, tc.wantPromptID, form.Prompt.Prompt.ID)
			}
		})
	}
}

func TestEditPostFormNew(t *testing.T) {
	t.Parallel()

	db := testdb.New(t).DB
	ctx := context.Background()
	author := testutil.Must(factory.User(ctx, db))(t)
	other := testutil.Must(factory.User(ctx, db))(t)
	post := testutil.Must(factory.Post(ctx, db, author.ID))(t)

	form := testutil.Must(forms.EditPostFormNew(ctx, postsService(db, fakequeue.New()), author, post.ID))(t)
	require.Equal(t, post.ID, form.Post.ID)

	_, err := forms.EditPostFormNew(ctx, postsService(db, fakequeue.New()), other, post.ID)
	require.ErrorIs(t, err, service.ErrNotFound, "another user's post")
	_, err = forms.EditPostFormNew(ctx, postsService(db, fakequeue.New()), author, missingID)
	require.ErrorIs(t, err, service.ErrNotFound, "an unknown post")
}

// Another tab deleted the post: a form made before the delete and one made
// after it both answer a save with the notice, and save the text as a new
// draft when the author picks that.
func TestPostForm_Save_DeletedPost(t *testing.T) {
	t.Parallel()

	db := testdb.New(t).DB
	ctx := context.Background()
	svc := postsService(db, fakequeue.New())
	author := testutil.Must(factory.User(ctx, db))(t)
	post := testutil.Must(factory.Post(ctx, db, author.ID))(t)

	before := fillPost(testutil.Must(forms.EditPostFormNew(ctx, svc, author, post.ID))(t), forms.PostFormActionAutosave)
	require.NoError(t, svc.Delete(ctx, author, post.ID))
	after := fillPost(testutil.Must(forms.EditPostFormNew(ctx, svc, author, post.ID))(t), forms.PostFormActionSavePost)
	require.Nil(t, after.Post)

	for name, form := range map[string]*forms.PostForm{"made before": before, "made after": after} {
		form.Input.PostRev = 1
		c, _ := newCtx(t)
		require.NoError(t, form.Validate(c), name)
		w := savePost(t, ctx, db, form)

		require.Equal(t, "#last_draft_save", w.Header().Get("HX-Retarget"), name)
		require.Equal(t, post.ID, form.TemplateData()["PostID"], name)
		require.NotNil(t, form.TemplateData()["Conflict"], name)
	}

	require.Empty(t, testutil.Must(factory.ListPosts(ctx, db, author.ID))(t))

	copied := fillPost(testutil.Must(forms.EditPostFormNew(ctx, svc, author, post.ID))(t), forms.PostFormActionSaveCopy)
	copied.Input.PostRev = 1
	w := savePost(t, ctx, db, copied)

	list := testutil.Must(factory.ListPosts(ctx, db, author.ID))(t)
	require.Len(t, list, 1)
	require.Equal(t, "A body", list[0].Body)
	require.Equal(t, links.Link("edit_post", list[0].ID), w.Header().Get("HX-Redirect"))
}

func TestPostForm_Validate(t *testing.T) {
	t.Parallel()

	db := testdb.New(t).DB
	ctx := context.Background()
	user := testutil.Must(factory.User(ctx, db))(t)
	other := testutil.Must(factory.User(ctx, db))(t)
	post := testutil.Must(factory.Post(ctx, db, user.ID))(t)

	for _, tc := range []struct {
		name    string
		edit    func(*forms.PostForm)
		wantErr string // field with an error; "" means valid
		wantIs  error
	}{
		{name: "valid input"},
		{name: "empty save action defaults to autosave", edit: func(f *forms.PostForm) { f.Input.SaveAction = "" }},
		{name: "take over", edit: func(f *forms.PostForm) { f.Input.SaveAction = forms.PostFormActionTakeOver }},
		{name: "valid url", edit: func(f *forms.PostForm) { f.Input.URL = "https://example.test/article" }},
		{name: "subject too long", edit: func(f *forms.PostForm) { f.Input.Subject = strings.Repeat("a", 101) }, wantErr: "subject"},
		{name: "body too long", edit: func(f *forms.PostForm) { f.Input.Body = strings.Repeat("a", posts.DefaultPostBodyMaxLength+1) }, wantErr: "body"},
		{name: "invalid url", edit: func(f *forms.PostForm) { f.Input.URL = "not-a-url" }, wantErr: "url"},
		{name: "invalid visibility", edit: func(f *forms.PostForm) { f.Input.Visibility = "bogus" }, wantErr: "visibility"},
		{
			name: "invalid save action", edit: func(f *forms.PostForm) { f.Input.SaveAction = "bogus" }, wantErr: "save_action",
		},
		{name: "the author editing their post", edit: func(f *forms.PostForm) { f.Post = post }},
		// Built without EditPostFormNew, whose ownership check would reject
		// it first, to reach Validate's own capability check.
		{name: "a stranger editing the post", edit: func(f *forms.PostForm) { f.User = other; f.Post = post }, wantIs: service.ErrForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			form := fillPost(testutil.Must(forms.NewPostFormNew(ctx, postsService(db, fakequeue.New()), user, ""))(t), forms.PostFormActionAutosave)
			if tc.edit != nil {
				tc.edit(form)
			}

			c, _ := newCtx(t)
			err := form.Validate(c)
			switch {
			case tc.wantIs != nil:
				require.ErrorIs(t, err, tc.wantIs)
			case tc.wantErr != "":
				require.Error(t, err)
				require.True(t, form.Errors.HasError(tc.wantErr))
			default:
				require.NoError(t, err)
			}
		})
	}
}

func TestPostForm_Save_NewPost(t *testing.T) {
	t.Parallel()

	db := testdb.New(t).DB
	ctx := context.Background()

	// A new post's text goes to the author's scratch pad: the autosave and
	// every action that is not Save as Draft or Publish write the pad and
	// swap only the status, and no post and no mail comes of it.
	for _, action := range []forms.PostFormAction{
		forms.PostFormActionMakeDraft,
		forms.PostFormActionAutosave,
		"",
	} {
		t.Run("pad action "+string(action), func(t *testing.T) {
			t.Parallel()

			author := testutil.Must(factory.User(ctx, db))(t)
			sender := fakequeue.New()
			form := fillPost(testutil.Must(forms.NewPostFormNew(ctx, postsService(db, sender), author, ""))(t), action)
			w := savePost(t, ctx, db, form)

			require.Empty(t, testutil.Must(factory.ListPosts(ctx, db, author.ID))(t))
			require.Equal(t, "#last_draft_save", w.Header().Get("HX-Retarget"))
			require.Empty(t, w.Header().Get("HX-Replace-Url"))
			require.Empty(t, w.Header().Get("HX-Trigger"))
			require.Equal(t, 1, form.Input.ScratchRev)
			require.Empty(t, sentMails(t, ctx, db, sender))

			pad := testutil.Must(postsService(db, sender).Scratch(ctx, author, ""))(t)
			require.Equal(t, "A body", pad.Body)
		})
	}

	for _, action := range []forms.PostFormAction{forms.PostFormActionSavePost, forms.PostFormActionPublish} {
		t.Run("action "+string(action), func(t *testing.T) {
			t.Parallel()

			author := testutil.Must(factory.User(ctx, db))(t)
			conn := testutil.Must(factory.User(ctx, db))(t)
			connect(t, ctx, db, author.ID, conn.ID)

			sender := fakequeue.New()
			svc := postsService(db, sender)

			// the pad is emptied by the post made from it
			testutil.Must(svc.Save(ctx, author, posts.SaveInput{Body: "typed", Visibility: model.PostVisibilityDirectOnly, Action: posts.ActionAutosave}))(t)

			form := fillPost(testutil.Must(forms.NewPostFormNew(ctx, svc, author, ""))(t), action)
			form.Input.ScratchRev = 1
			w := savePost(t, ctx, db, form)

			posts := testutil.Must(factory.ListPosts(ctx, db, author.ID))(t)
			require.Len(t, posts, 1)
			post := posts[0]
			require.True(t, testutil.Must(svc.Scratch(ctx, author, ""))(t).IsEmpty())

			if action == forms.PostFormActionPublish {
				require.NotNil(t, post.PublishedAt)
				require.Equal(t, links.Link("post", post.ID), w.Header().Get("HX-Redirect"))
				sent := sentMails(t, ctx, db, sender)
				require.Len(t, sent, 1)
				require.Equal(t, "post_notification", sent[0].Type)
				require.Equal(t, conn.Email, sent[0].Mail.To[0].Address)

				return
			}

			// Save as Draft retargets the status instead of redirecting.
			require.Nil(t, post.PublishedAt)
			require.Equal(t, "#last_draft_save", w.Header().Get("HX-Retarget"))
			require.Equal(t, links.Link("edit_post", post.ID), w.Header().Get("HX-Replace-Url"))
			require.Contains(t, w.Header().Get("HX-Trigger"), "draft_saved")
			require.Empty(t, sentMails(t, ctx, db, sender))
		})
	}

	t.Run("discard empties the pad and goes to the controls", func(t *testing.T) {
		t.Parallel()

		author := testutil.Must(factory.User(ctx, db))(t)
		svc := postsService(db, fakequeue.New())
		testutil.Must(svc.Save(ctx, author, posts.SaveInput{Body: "typed", Visibility: model.PostVisibilityDirectOnly, Action: posts.ActionAutosave}))(t)

		form := fillPost(testutil.Must(forms.NewPostFormNew(ctx, svc, author, ""))(t), forms.PostFormActionDelete)
		form.Input.ScratchRev = 1
		w := savePost(t, ctx, db, form)

		require.Equal(t, links.Link("controls"), w.Header().Get("HX-Redirect"))
		require.Empty(t, testutil.Must(factory.ListPosts(ctx, db, author.ID))(t))
		require.True(t, testutil.Must(svc.Scratch(ctx, author, ""))(t).IsEmpty())
	})

	// Another tab wrote the pad since this form saw it: nothing is written,
	// the notice is swapped into the status, and "Keep mine" writes anyway.
	t.Run("a stale tab gets the notice, and can take over", func(t *testing.T) {
		t.Parallel()

		author := testutil.Must(factory.User(ctx, db))(t)
		svc := postsService(db, fakequeue.New())
		testutil.Must(svc.Save(ctx, author, posts.SaveInput{Body: "theirs", Visibility: model.PostVisibilityDirectOnly, Action: posts.ActionAutosave}))(t)

		stale := fillPost(testutil.Must(forms.NewPostFormNew(ctx, svc, author, ""))(t), forms.PostFormActionAutosave)
		w := savePost(t, ctx, db, stale)

		require.Equal(t, "#last_draft_save", w.Header().Get("HX-Retarget"))
		require.NotNil(t, stale.TemplateData()["Conflict"])
		require.Equal(t, "theirs", testutil.Must(svc.Scratch(ctx, author, ""))(t).Body)

		mine := fillPost(testutil.Must(forms.NewPostFormNew(ctx, svc, author, ""))(t), forms.PostFormActionTakeOver)
		savePost(t, ctx, db, mine)

		require.Nil(t, mine.TemplateData()["Conflict"])
		require.Equal(t, "A body", testutil.Must(svc.Scratch(ctx, author, ""))(t).Body)
		require.Equal(t, 2, mine.Input.ScratchRev)
	})

	for _, url := range []string{"", "https://example.test/article"} {
		t.Run("url "+url, func(t *testing.T) {
			t.Parallel()

			author := testutil.Must(factory.User(ctx, db))(t)
			form := fillPost(testutil.Must(forms.NewPostFormNew(ctx, postsService(db, fakequeue.New()), author, ""))(t), forms.PostFormActionSavePost)
			form.Input.URL = url
			savePost(t, ctx, db, form)

			posts := testutil.Must(factory.ListPosts(ctx, db, author.ID))(t)
			require.Len(t, posts, 1)
			require.Equal(t, url != "", posts[0].URLID != nil)
		})
	}

	// A prompt is linked to the post when the pad becomes one, but dismissed
	// and answered by mail only once the post is published.
	for _, publish := range []bool{true, false} {
		t.Run(fmt.Sprintf("answering a prompt, publish=%v", publish), func(t *testing.T) {
			t.Parallel()

			asker := testutil.Must(factory.User(ctx, db))(t)
			author := testutil.Must(factory.User(ctx, db))(t)
			// only a direct connection may prompt, and read the answer
			connect(t, ctx, db, asker.ID, author.ID)
			prompt := testutil.Must(factory.PostPrompt(ctx, db, asker.ID, author.ID))(t)

			action := forms.PostFormActionSavePost
			if publish {
				action = forms.PostFormActionPublish
			}
			sender := fakequeue.New()
			form := fillPost(testutil.Must(forms.NewPostFormNew(ctx, postsService(db, sender), author, prompt.ID))(t), action)
			require.NotNil(t, form.Prompt)
			savePost(t, ctx, db, form)

			posts := testutil.Must(factory.ListPosts(ctx, db, author.ID))(t)
			require.Len(t, posts, 1)
			stored := testutil.Must(factory.GetPostPrompt(ctx, db, prompt.ID))(t)
			require.Equal(t, posts[0].ID, lo.FromPtr(stored.PostID))
			require.Equal(t, publish, stored.DismissedAt != nil)

			var answeredTo []string
			for _, s := range sentMails(t, ctx, db, sender) {
				if s.Type == "post_prompt_answer" {
					answeredTo = append(answeredTo, s.Mail.To[0].Address)
				}
			}
			if publish {
				require.Equal(t, []string{asker.Email}, answeredTo)
			} else {
				require.Empty(t, answeredTo)
			}
		})
	}
}

// The "Email this post" box overrides the default: checked, it mails a
// published post that turns public (no mail by default); unchecked, it
// declines the mail a first publish sends by default.
func TestPostForm_Save_NotifySubscribers(t *testing.T) {
	t.Parallel()

	db := testdb.New(t).DB
	ctx := context.Background()

	for _, tc := range []struct {
		name            string
		published       bool // a published post turning public, else a first publish
		offered, notify bool
		wantMailed      bool
	}{
		{name: "checked on a post turning public", published: true, offered: true, notify: true, wantMailed: true},
		{name: "unchecked on a first publish", offered: true},
		{name: "not offered on a first publish", wantMailed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			author := testutil.Must(factory.User(ctx, db, factory.Subscribable()))(t)
			testutil.Must(factory.EmailSubscription(ctx, db, author.ID, "reader-"+author.ID+"@example.test"))(t)

			q := fakequeue.New()
			svc := postsService(db, q)

			var form *forms.PostForm
			if tc.published {
				post := testutil.Must(factory.Post(ctx, db, author.ID, factory.Published(), factory.Visibility(model.PostVisibilitySecondDegree)))(t)
				form = fillPost(testutil.Must(forms.EditPostFormNew(ctx, svc, author, post.ID))(t), forms.PostFormActionSavePost)
			} else {
				form = fillPost(testutil.Must(forms.NewPostFormNew(ctx, svc, author, ""))(t), forms.PostFormActionPublish)
			}

			form.Input.Visibility = model.PostVisibilityPublic
			form.Input.NotifyOffered = tc.offered
			form.Input.NotifySubscribers = tc.notify
			savePost(t, ctx, db, form)

			require.Len(t, fakequeue.Of[subscriptions.PostPublishedArgs](q), lo.Ternary(tc.wantMailed, 1, 0))
		})
	}
}

func TestPostForm_Save_ExistingPost(t *testing.T) {
	t.Parallel()

	db := testdb.New(t).DB
	ctx := context.Background()

	for _, tc := range []struct {
		name          string
		published     bool
		action        forms.PostFormAction
		wantPublished bool
		wantDeleted   bool
		wantHeader    string // header name
		wantLink      func(postID string) string
		wantMail      bool
	}{
		{name: "make draft un-publishes", published: true, action: forms.PostFormActionMakeDraft},
		{
			name: "publish redirects and notifies", action: forms.PostFormActionPublish, wantPublished: true,
			wantHeader: "HX-Redirect", wantLink: func(id string) string { return links.Link("post", id) }, wantMail: true,
		},
		{
			name: "publish on a published post keeps its date without re-notifying", published: true, action: forms.PostFormActionPublish,
			wantPublished: true, wantHeader: "HX-Redirect", wantLink: func(id string) string { return links.Link("post", id) },
		},
		{
			name: "save on a published post redirects without re-notifying", published: true, action: forms.PostFormActionSavePost,
			wantPublished: true, wantHeader: "HX-Redirect", wantLink: func(id string) string { return links.Link("post", id) },
		},
		{name: "save on a draft keeps it a draft", action: forms.PostFormActionSavePost, wantHeader: "HX-Retarget", wantLink: func(string) string { return "#last_draft_save" }},
		{name: "autosave on a draft keeps it a draft", action: forms.PostFormActionAutosave, wantHeader: "HX-Retarget", wantLink: func(string) string { return "#last_draft_save" }},
		{
			name: "delete removes the post", action: forms.PostFormActionDelete, wantDeleted: true,
			wantHeader: "HX-Redirect", wantLink: func(string) string { return links.Link("controls") },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			author := testutil.Must(factory.User(ctx, db))(t)
			conn := testutil.Must(factory.User(ctx, db))(t)
			connect(t, ctx, db, author.ID, conn.ID)
			var opts []factory.PostOpt
			if tc.published {
				opts = append(opts, factory.Published())
			}
			post := testutil.Must(factory.Post(ctx, db, author.ID, opts...))(t)
			// read back, as the zone is lost on the way through Postgres
			before := testutil.Must(factory.GetPost(ctx, db, post.ID))(t)

			sender := fakequeue.New()
			form := fillPost(testutil.Must(forms.EditPostFormNew(ctx, postsService(db, sender), author, post.ID))(t), tc.action)
			w := savePost(t, ctx, db, form)

			if tc.wantHeader != "" {
				require.Equal(t, tc.wantLink(post.ID), w.Header().Get(tc.wantHeader))
			}
			if tc.wantDeleted {
				require.Empty(t, testutil.Must(factory.ListPosts(ctx, db, author.ID))(t))
			} else {
				stored := testutil.Must(factory.GetPost(ctx, db, post.ID))(t)
				require.Equal(t, tc.wantPublished, stored.PublishedAt != nil)
				if tc.published && tc.wantPublished {
					require.True(t, lo.FromPtr(before.PublishedAt).Equal(lo.FromPtr(stored.PublishedAt)), "publish date must not move")
				}
			}
			if tc.wantMail {
				sent := sentMails(t, ctx, db, sender)
				require.Len(t, sent, 1)
				require.Equal(t, conn.Email, sent[0].Mail.To[0].Address)
			} else {
				require.Empty(t, sentMails(t, ctx, db, sender))
			}
		})
	}
}

// Another tab saved the post since this form saw it: nothing is written, even
// on Publish, the notice is swapped into the status, and the notice's choices
// write the post anyway or make a new draft of the text.
func TestPostForm_Save_StalePost(t *testing.T) {
	t.Parallel()

	db := testdb.New(t).DB
	ctx := context.Background()
	svc := postsService(db, fakequeue.New())
	author := testutil.Must(factory.User(ctx, db))(t)
	post := testutil.Must(factory.Post(ctx, db, author.ID, factory.Published(), factory.WithBody("first")))(t)

	other := fillPost(testutil.Must(forms.EditPostFormNew(ctx, svc, author, post.ID))(t), forms.PostFormActionAutosave)
	other.Input.Body = "theirs"
	other.Input.PostRev = 1
	savePost(t, ctx, db, other)
	require.Equal(t, 2, other.Input.PostRev)

	bodyOf := func() string {
		return testutil.Must(factory.ListPosts(ctx, db, author.ID))(t)[0].Body
	}

	for _, action := range []forms.PostFormAction{forms.PostFormActionAutosave, forms.PostFormActionPublish} {
		stale := fillPost(testutil.Must(forms.EditPostFormNew(ctx, svc, author, post.ID))(t), action)
		stale.Input.PostRev = 1
		w := savePost(t, ctx, db, stale)

		require.Equal(t, "#last_draft_save", w.Header().Get("HX-Retarget"), action)
		require.NotNil(t, stale.TemplateData()["Conflict"], action)
		require.Equal(t, 1, stale.Input.PostRev, action)
		require.Equal(t, "theirs", bodyOf(), action)
	}

	copied := fillPost(testutil.Must(forms.EditPostFormNew(ctx, svc, author, post.ID))(t), forms.PostFormActionSaveCopy)
	copied.Input.PostRev = 1
	w := savePost(t, ctx, db, copied)

	list := testutil.Must(factory.ListPosts(ctx, db, author.ID))(t)
	require.Len(t, list, 2)

	var copy *model.Post
	for _, p := range list {
		if p.ID != post.ID {
			copy = p
		} else {
			require.Equal(t, "theirs", p.Body)
		}
	}

	require.Equal(t, "A body", copy.Body)
	require.Nil(t, copy.PublishedAt)
	require.Equal(t, links.Link("edit_post", copy.ID), w.Header().Get("HX-Redirect"))

	mine := fillPost(testutil.Must(forms.EditPostFormNew(ctx, svc, author, post.ID))(t), forms.PostFormActionTakeOver)
	mine.Input.PostRev = 1
	w = savePost(t, ctx, db, mine)

	require.Equal(t, "#last_draft_save", w.Header().Get("HX-Retarget"))
	require.Nil(t, mine.TemplateData()["Conflict"])
	require.Equal(t, 3, mine.Input.PostRev)

	stored := testutil.Must(factory.ListPosts(ctx, db, author.ID))(t)
	for _, p := range stored {
		if p.ID == post.ID {
			require.Equal(t, "A body", p.Body)
			require.NotNil(t, p.PublishedAt)
		}
	}
}
