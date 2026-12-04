package forms_test

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"testing"

	"github.com/can3p/pcom/pkg/forms"
	"github.com/can3p/pcom/pkg/repo"
	"github.com/can3p/pcom/pkg/service/media"
	"github.com/can3p/pcom/pkg/testutil"
	"github.com/can3p/pcom/pkg/testutil/factory"
	"github.com/can3p/pcom/pkg/testutil/fakestorage"
	"github.com/can3p/pcom/pkg/testutil/ginctx"
	"github.com/can3p/pcom/pkg/testutil/testdb"
	"github.com/stretchr/testify/require"
)

func TestSettingsPicture_ValidateAndSave(t *testing.T) {
	t.Parallel()

	db := testdb.New(t).DB
	ctx := context.Background()
	svc := media.New(repo.New(db), fakestorage.New())
	me := testutil.Must(factory.User(ctx, db))(t)
	other := testutil.Must(factory.User(ctx, db))(t)

	img := image.NewNRGBA(image.Rect(0, 0, 40, 40))
	for i := range img.Pix {
		img.Pix[i] = 200
	}

	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))

	mine := testutil.Must(svc.Upload(ctx, me, bytes.NewReader(buf.Bytes())))(t)
	theirs := testutil.Must(svc.Upload(ctx, other, bytes.NewReader(buf.Bytes())))(t)

	c, _ := ginctx.New(t, http.MethodPost, "/controls/form/save_picture", nil)

	// no upload yet
	form := forms.SettingsPictureNew(svc, me)
	require.Error(t, form.Validate(c))
	require.True(t, form.Errors.HasError("crop"))

	// the service refuses the square: shown under crop, form drawn again
	form = forms.SettingsPictureNew(svc, me)
	form.Input.Source, form.Input.Size = mine, 0
	require.NoError(t, form.Validate(c))

	require.NotNil(t, testutil.Must(form.Save(ctx))(t))
	require.True(t, form.Errors.HasError("crop"))
	require.Nil(t, testutil.Must(factory.GetUser(ctx, db, me.ID))(t).AvatarUploadID)

	// someone else's upload
	form = forms.SettingsPictureNew(svc, me)
	form.Input.Source, form.Input.Size = theirs, 1
	require.NoError(t, form.Validate(c))
	testutil.Must(form.Save(ctx))(t)
	require.Equal(t, "Not found.", form.FormError)
	require.Nil(t, testutil.Must(factory.GetUser(ctx, db, me.ID))(t).AvatarUploadID)

	// success
	form = forms.SettingsPictureNew(svc, me)
	form.Input.Source, form.Input.Size = mine, 1
	require.NoError(t, form.Validate(c))
	testutil.Must(form.Save(ctx))(t)
	require.Empty(t, form.FormError)
	require.NotNil(t, testutil.Must(factory.GetUser(ctx, db, me.ID))(t).AvatarUploadID)
}
