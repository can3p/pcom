package mail

import (
	htmltemplate "html/template"

	"github.com/can3p/pcom/pkg/links"
	"github.com/can3p/pcom/pkg/markdown"
	"github.com/can3p/pcom/pkg/model"
	"github.com/can3p/pcom/pkg/postops"
	"github.com/can3p/pcom/pkg/types"
)

// NewPostInput is what the new post mail shows: the author, the post and
// the connection it is sent to.
type NewPostInput struct {
	// Site is the site the mail's links, header and footer point to.
	Site         links.Site
	From         string
	PostID       string
	ConnectionID string
	To           string
	Username     string
	// Avatar is the picture of the person the mail is from.
	Avatar  Avatar
	Subject string
	// LinkedURL is the url the post links to, empty when it has none.
	LinkedURL string
	Link      string
	// Body is the post body rendered by markdown.ToEnrichedTemplate.
	Body htmltemplate.HTML
}

// Header addresses the mail to the connection, unique per post and
// connection.
func (in NewPostInput) Header() Header {
	return Header{Site: in.Site, UniqueID: in.PostID + in.ConnectionID, From: FromPcom(in.From), To: To(in.To)}
}

var newPostMail = declare("post_notification", "new_post", newPostSamples)

// newPostBody renders the markdown body of a post for the mail.
func newPostBody(site links.Site, postID, body string, mediaReplacer types.Replacer[string]) htmltemplate.HTML {
	return markdown.ToEnrichedTemplate(body, types.ViewEmail, mediaReplacer, func(in string, add2 ...string) string {
		if in == "single_post_special" {
			args := []string{postID}
			args = append(args, add2...)

			return site.Abs("post", args...)
		}

		return site.Abs(in, add2...)
	})
}

func newPostSamples() []Sample[NewPostInput] {
	keep := func(in string) (bool, string) { return false, in }

	sample := func(subject, linkedURL, body string) NewPostInput {
		return NewPostInput{
			Site: SampleSite, From: SampleFrom, PostID: "post-1", ConnectionID: "user-2", To: "connection@example.test",
			Username: "alice", Avatar: sampleAvatar("alice", false), Subject: subject, LinkedURL: linkedURL,
			Link: SampleSite.Abs("post", "post-1"),
			Body: newPostBody(SampleSite, "post-1", body, keep),
		}
	}

	withPicture := func(in NewPostInput) NewPostInput {
		in.Avatar = sampleAvatar(in.Username, true)
		return in
	}

	const body = "This is a test post body"

	const richBody = "## A heading\n\nSome text with a [link](https://example.com/page).\n\n- first item\n- second item\n\n" +
		"```\nfmt.Println(\"hi\")\n```\n\n![an image](https://example.com/image.png)\n\n> a quote\n\n{cut}\n\nText after the cut."

	const prose = "Ivan walked, and his brain was boiling. Around him was a wet and cold autumn, the sky was not to be seen.\n\n" +
		"The brain boiled, and Ivan walked and could not stop, and did not want to.\n\n" +
		"Did he think about something? Was he replaying the events of the day before?\n\n{cut}\n\nText after the cut."

	return []Sample[NewPostInput]{
		{Name: "new_post", Input: sample("Test Post", "", body)},
		{Name: "new_post_picture", Input: withPicture(sample("Test Post", "", body))},
		{Name: "new_post_no_subject", Input: sample(postops.PostSubject(nil), "", body)},
		{Name: "new_post_with_url", Input: sample("Check out this article", "https://example.com/article", body)},
		{Name: "new_post_special_chars", Input: sample(`Test <b>bold</b> and "quotes"`, "", body)},
		{Name: "new_post_empty_body", Input: sample("Test Post", "", "")},
		{Name: "new_post_long_subject", Input: sample("A very long subject that goes on and on and on to see how the mail copes with a title that no one would reasonably write but someone surely will", "", body)},
		{Name: "new_post_rich_body", Input: sample("Test Post", "", richBody)},
		{Name: "new_post_paragraphs", Input: sample("Some day", "", prose)},
		{Name: "new_post_markup_in_body", Input: sample("Test Post", "", `Hello <script>alert(1)</script> and <a href="https://example.com/x?a=1&b=2">a link</a>`)},
	}
}

// NewPost formats the notification about a new post for one connection of its
// author. It returns nil when there is nobody to notify.
func NewPost(site links.Site, from string, mediaReplacer types.Replacer[string], user *model.User, connection *model.User, post *model.Post) *Envelope {
	// we're not sending email notifications to ourselves
	if user.ID == connection.ID {
		return nil
	}

	in := NewPostInput{
		Site:         site,
		From:         from,
		PostID:       post.ID,
		ConnectionID: connection.ID,
		To:           connection.Email,
		Username:     user.Username,
		Avatar:       avatarOf(site, user),
		Subject:      postops.PostSubject(post.Subject),
		Link:         site.Abs("post", post.ID),
		// there reason to omit body in the text version is that we should redo the logic with cut, gallery etc
		// and I have no desire to spend time on that
		Body: newPostBody(site, post.ID, post.Body, mediaReplacer),
	}

	if post.URL != nil {
		in.LinkedURL = post.URL.URL
	}

	return newPostMail.MustRender(in)
}
