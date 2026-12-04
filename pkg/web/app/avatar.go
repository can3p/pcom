package app

import (
	"html/template"
	"strconv"

	"github.com/can3p/pcom/pkg/links"
	"github.com/can3p/pcom/pkg/model"
)

// avatarHTML is a user's profile picture at a named size (an .avatar--<size>
// modifier in _components.scss, which holds the pixels), or, without one, the
// first letter of the username on a colour picked by the username. The name
// sits next to it everywhere, so it says nothing to a screen reader.
func avatarHTML(site links.Site, u *model.User, size string) template.HTML {
	class := "avatar avatar--" + template.HTMLEscapeString(size) + " us-avatar"

	if url := site.Avatar(u); url != "" {
		return template.HTML(`<img class="` + class + `" src="` + template.HTMLEscapeString(url) + `" alt="" loading="lazy" decoding="async">`) //nolint:gosec // every value is escaped
	}

	return template.HTML(`<span class="` + class + ` avatar-mono avatar-hue-` + strconv.Itoa(u.AvatarHue()) + `" aria-hidden="true">` + template.HTMLEscapeString(u.AvatarInitial()) + `</span>`) //nolint:gosec // every value is escaped
}
