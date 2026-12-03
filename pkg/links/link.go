package links

import (
	"github.com/can3p/gogo/links"
	"github.com/can3p/pcom/pkg/model"
)

func DefaultAuthorizedHome() string {
	return Link("feed")
}

func Link(name string, args ...string) string {
	builder := links.NewArgBuilder(args...)

	var out string
	var fragment string

	switch name {
	case "home":
		out = "/"
	case "default_authorized_home":
		out = DefaultAuthorizedHome()
	case "controls":
		out = "/controls"
	case "settings":
		out = "/controls/settings"
	case "write":
		out = "/write"
	case "write_preview":
		out = "/write/preview"
	case "feed":
		out = "/feed"
	case "explore":
		out = "/explore"
	case "privacy_policy":
		out = "/articles/privacy_policy"
	case "terms_of_service":
		out = "/articles/terms_of_service"
	case "post":
		out = "/posts/" + builder.Shift()
	case "shared_post":
		out = "/shared/" + builder.Shift()
	case "comment":
		postID := builder.Shift()
		commentID := builder.Shift()
		fragment = "comment" + postID + commentID

		out = "/posts/" + postID
	case "edit_post":
		out = "/posts/" + builder.Shift() + "/edit"
	case "post_notes_tab":
		out = "/posts/" + builder.Shift()
		fragment = "notes"
	case "post_notes":
		out = "/posts/" + builder.Shift() + "/notes"
	case "user":
		out = "/users/" + builder.Shift()
	case "user_styles":
		out = "/users/" + builder.Shift() + "/user_styles"
	case "article":
		out = "/articles/" + builder.Shift()
	case "invite":
		out = "/invite/" + builder.Shift()
	case "use_case":
		out = "/use-case/" + builder.Shift()
	case "form_signup_waiting_list":
		out = "/form/signup_waiting_list"
	case "form_signup":
		out = "/form/signup"
	case "form_accept_invite":
		out = "/form/accept_invite/" + builder.Shift()
	case "form_login":
		out = "/form/login"
	case "form_login_code":
		out = "/form/login/code"
	case "confirm_waiting_list":
		out = "/confirm_waiting_list/" + builder.Shift()
	case "form_edit_post":
		out = "/controls/form/edit_post"
	case "form_new_comment":
		out = "/controls/form/new_comment"
	case "edit_comment":
		out = "/controls/form/edit_comment/" + builder.Shift()
	case "form_save_settings":
		out = "/controls/form/save_settings"
	case "form_user_styles":
		out = "/controls/form/save_user_styles"
	case "form_save_profile":
		out = "/controls/form/save_profile"
	case "form_save_picture":
		out = "/controls/form/save_picture"
	case "form_add_user_feed":
		out = "/controls/form/add_user_feed"
	case "form_send_invite":
		out = "/controls/form/send_invite"
	case "form_change_password":
		out = "/controls/form/change_password"
	case "form_whitelist_connection":
		out = "/controls/form/whitelist_connection"
	case "form_prompt_post":
		out = "/controls/form/prompt_post"
	case "action":
		out = "/controls/action/" + builder.Shift()
	case "uploaded_media":
		out = "/user-media/" + builder.Shift()
	case "public_feed":
		out = "/rss/public"
	case "public_blog_feed":
		out = "/rss/public/" + builder.Shift()
	case "private_user_feed":
		out = "/rss/private/" + builder.Shift()
	case "subscribe":
		out = "/form/subscribe/" + builder.Shift()
	case "subscription_confirm":
		out = "/subscriptions/confirm/" + builder.Shift()
	case "subscriptions_manage":
		out = "/subscriptions/" + builder.Shift()
	case "subscription_unsubscribe":
		manageToken := builder.Shift()
		out = "/subscriptions/" + manageToken + "/unsubscribe/" + builder.Shift()
	case "subscriptions_lost":
		out = "/subscriptions"
	case "notes":
		out = "/controls/notes"
	case "notes_new":
		out = "/controls/notes/new"
	case "notes_manage":
		out = "/controls/notes/manage"
	case "notes_picker":
		out = "/controls/notes/picker"
	case "notes_share":
		out = "/controls/notes/share"
	case "notes_sw":
		out = "/controls/notes/sw.js"
	case "notes_scope":
		out = "/controls/notes/"
	case "note_edit":
		out = "/controls/notes/" + builder.Shift() + "/edit"
	case "note_audio":
		out = "/controls/notes/" + builder.Shift() + "/audio"
	case "note_status":
		out = "/controls/notes/" + builder.Shift() + "/status"
	case "note_source":
		out = "/controls/notes/sources/" + builder.Shift()
	case "note_source_edit":
		out = "/controls/notes/sources/" + builder.Shift() + "/edit"
	case "form_note_create":
		out = "/controls/form/note_create"
	case "form_note_edit":
		out = "/controls/form/note_edit/" + builder.Shift()
	case "form_note_source_add":
		out = "/controls/form/note_source_add"
	case "form_note_source_edit":
		out = "/controls/form/note_source_edit/" + builder.Shift()
	case "api_notes":
		out = "/api/v1/notes"
	case "manifest":
		out = "/site.webmanifest"
	case "login":
		out = "/login"
	case "signup":
		out = "/signup"
	case "dev":
		out = "/dev"
	case "dev_mail":
		out = "/dev/mail"
	}

	l := out + builder.BuildQueryString()

	if fragment != "" {
		l = l + "#" + fragment
	}

	return l
}

// Site is the public face of the installation: the root URL absolute links
// start with and the optional CDN that serves uploaded media.
type Site struct {
	Root     string
	MediaCDN string
}

// The media server classes of a profile picture: MediaClassAvatar for every
// size on the site, MediaClassAvatarMail, a JPEG, for mail (Outlook on Windows
// shows no WebP).
const (
	MediaClassAvatar     = "avatar"
	MediaClassAvatarMail = "avatar-mail"
)

// Avatar is the address of the user's profile picture as the site shows it,
// empty when they have none.
func (s Site) Avatar(u *model.User) string {
	return s.avatar(u, MediaClassAvatar)
}

// AvatarMail is the address of the user's profile picture for mail, empty
// when they have none.
func (s Site) AvatarMail(u *model.User) string {
	return s.avatar(u, MediaClassAvatarMail)
}

func (s Site) avatar(u *model.User, class string) string {
	fname := u.AvatarFname()
	if fname == "" {
		return ""
	}

	return s.Abs("uploaded_media", fname+"/"+class)
}

// Abs is Link with the site root in front. Uploaded media is served from
// the media CDN when one is set.
func (s Site) Abs(name string, args ...string) string {
	if name == "uploaded_media" && s.MediaCDN != "" {
		return s.MediaCDN + "/" + args[0]
	}

	return s.Root + Link(name, args...)
}
