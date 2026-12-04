package mail

import (
	"github.com/can3p/pcom/pkg/links"
	"github.com/can3p/pcom/pkg/model"
)

// Avatar is the picture of the person a mail is from, beside the line that
// names them: the "avatar" template of templates/_avatar.html. It is the only
// image a mail's own templates show (docs/product.md). Without a picture, or
// when the mail client blocks images, the cell shows Initial on the colour of
// Hue.
type Avatar struct {
	// URL is the picture's address in the mail class, empty without one.
	URL     string
	Initial string
	// Hue is 1 to model.AvatarHues, a .mail-avatar-hue-N rule of mail.css.
	Hue int
}

// avatarOf is the avatar of u in mail.
func avatarOf(site links.Site, u *model.User) Avatar {
	return Avatar{URL: site.AvatarMail(u), Initial: u.AvatarInitial(), Hue: u.AvatarHue()}
}

// sampleAvatar is the avatar of the samples: a picture when withPicture, else
// the initial of username.
func sampleAvatar(username string, withPicture bool) Avatar {
	u := &model.User{Username: username}
	if withPicture {
		u.AvatarUploadID = new("0190e7a4-5a1e-7000-8000-000000000001")
	}

	return avatarOf(SampleSite, u)
}
