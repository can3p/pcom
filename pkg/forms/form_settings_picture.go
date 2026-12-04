package forms

import (
	"context"

	"github.com/can3p/gogo/forms"
	"github.com/can3p/pcom/pkg/media"
	"github.com/can3p/pcom/pkg/model"
	mediasvc "github.com/can3p/pcom/pkg/service/media"
	"github.com/gin-gonic/gin"
)

// SettingsPictureInput is a square of an uploaded image: the upload's file
// name and the square in fractions of the image (see media.Crop).
type SettingsPictureInput struct {
	Source string  `form:"source"`
	Left   float64 `form:"left"`
	Top    float64 `form:"top"`
	Size   float64 `form:"size"`
}

// SettingsPicture makes a square of an image the user has uploaded their
// profile picture. The settings page uploads the image and picks the square;
// the template shows the current picture of User.
type SettingsPicture struct {
	*forms.FormBase[SettingsPictureInput]
	Media *mediasvc.Service
	User  *model.User
}

func SettingsPictureNew(media *mediasvc.Service, u *model.User) *SettingsPicture {
	return &SettingsPicture{
		FormBase: &forms.FormBase[SettingsPictureInput]{
			Name:         "settings_picture",
			FormTemplate: "form--settings-picture.html",
			Input:        &SettingsPictureInput{},
			ExtraTemplateData: map[string]any{
				"Owner": u,
			},
		},
		Media: media,
		User:  u,
	}
}

func (f *SettingsPicture) Validate(c *gin.Context) error {
	if f.Input.Source == "" {
		f.AddError("crop", "Upload a picture first.")
	}

	return f.Errors.PassedValidation()
}

func (f *SettingsPicture) Save(c context.Context) (forms.FormSaveAction, error) {
	crop := media.Crop{Left: f.Input.Left, Top: f.Input.Top, Size: f.Input.Size}

	if err := f.Media.SetPicture(c, f.User, f.Input.Source, crop); err != nil {
		return refused(f, err)
	}

	return f.FormBase.Save(c)
}
