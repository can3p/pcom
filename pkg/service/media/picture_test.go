package media_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"testing"

	mediapkg "github.com/can3p/pcom/pkg/media"
	"github.com/can3p/pcom/pkg/model"
	"github.com/can3p/pcom/pkg/repo"
	"github.com/can3p/pcom/pkg/service"
	"github.com/can3p/pcom/pkg/service/media"
	"github.com/can3p/pcom/pkg/testutil"
	"github.com/can3p/pcom/pkg/testutil/factory"
	"github.com/can3p/pcom/pkg/testutil/fakestorage"
	"github.com/can3p/pcom/pkg/testutil/testdb"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
)

// halvesPNG is a 100×50 PNG, red on the left and blue on the right.
func halvesPNG(t *testing.T) []byte {
	t.Helper()

	img := image.NewNRGBA(image.Rect(0, 0, 100, 50))
	for y := range 50 {
		for x := range 100 {
			if x < 50 {
				img.SetNRGBA(x, y, color.NRGBA{R: 255, A: 255})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{B: 255, A: 255})
			}
		}
	}

	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))

	return buf.Bytes()
}

// pictureWorld is a user with an uploaded 100×50 picture in storage.
type pictureWorld struct {
	db      repo.Executor
	storage *fakestorage.Storage
	svc     *media.Service
	user    *model.User
	source  string
}

func newPictureWorld(t *testing.T, opts ...media.Option) *pictureWorld {
	t.Helper()

	ctx := context.Background()
	db := testdb.New(t).DB
	storage := fakestorage.New()
	svc := media.New(repo.New(db), storage, opts...)
	user := testutil.Must(factory.User(ctx, db))(t)

	source := testutil.Must(svc.Upload(ctx, user, bytes.NewReader(halvesPNG(t))))(t)

	return &pictureWorld{db: db, storage: storage, svc: svc, user: user, source: source}
}

func (w *pictureWorld) avatarID(t *testing.T) *string {
	t.Helper()

	return testutil.Must(factory.GetUser(context.Background(), w.db, w.user.ID))(t).AvatarUploadID
}

func TestSetPicture_Success(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newPictureWorld(t, media.WithAvatarSize(32))

	require.NoError(t, w.svc.SetPicture(ctx, w.user, w.source, mediapkg.Crop{Left: 0.5, Top: 0, Size: 0.5}))

	id := w.avatarID(t)
	require.NotNil(t, id)
	require.Equal(t, *id+".jpg", w.user.AvatarFname())

	row := testutil.Must(factory.GetMediaUploadByFname(ctx, w.db, *id+".jpg"))(t)
	require.Equal(t, *id, row.ID)
	require.Equal(t, w.user.ID, lo.FromPtr(row.UserID))
	require.Equal(t, "image/jpeg", row.ContentType)
	require.NotEqual(t, w.source, row.UploadedFname, "the source stays a separate upload")

	r, _, contentType, err := w.storage.DownloadFile(ctx, *id+".jpg")
	require.NoError(t, err)
	defer func() { _ = r.Close() }()
	require.Equal(t, "image/jpeg", contentType)

	img, err := jpeg.Decode(r)
	require.NoError(t, err)
	require.Equal(t, 32, img.Bounds().Dx())
	require.Equal(t, 32, img.Bounds().Dy())

	red, _, blue, _ := img.At(16, 16).RGBA()
	require.Less(t, red>>8, uint32(40), "the right half is blue")
	require.Greater(t, blue>>8, uint32(200))

	// the source is untouched
	exists := testutil.Must(w.storage.ObjectExists(ctx, w.source))(t)
	require.True(t, exists)
}

func TestSetPicture_DefaultSize(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newPictureWorld(t)

	require.NoError(t, w.svc.SetPicture(ctx, w.user, w.source, mediapkg.Crop{Size: 0.5}))

	r, _, _, err := w.storage.DownloadFile(ctx, *w.avatarID(t)+".jpg")
	require.NoError(t, err)
	defer func() { _ = r.Close() }()

	cfg, err := jpeg.DecodeConfig(r)
	require.NoError(t, err)
	require.Equal(t, media.DefaultAvatarSize, cfg.Width)
}

func TestSetPicture_ReplacesPicture(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newPictureWorld(t)

	require.NoError(t, w.svc.SetPicture(ctx, w.user, w.source, mediapkg.Crop{Size: 0.5}))
	first := *w.avatarID(t)

	require.NoError(t, w.svc.SetPicture(ctx, w.user, w.source, mediapkg.Crop{Size: 0.5}))
	require.NotEqual(t, first, *w.avatarID(t))
}

func TestSetPicture_Refusals(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newPictureWorld(t)
	other := testutil.Must(factory.User(ctx, w.db))(t)
	foreign := testutil.Must(w.svc.Upload(ctx, other, bytes.NewReader(halvesPNG(t))))(t)

	unreadable := testutil.Must(factory.MediaUpload(ctx, w.db, w.user.ID))(t)
	require.NoError(t, w.storage.UploadFile(ctx, unreadable.UploadedFname, []byte("not an image"), "image/png"))

	tests := []struct {
		name    string
		actor   *model.User
		source  string
		crop    mediapkg.Crop
		wantErr error
		field   string
	}{
		{name: "nil actor", actor: nil, source: w.source, crop: mediapkg.Crop{Size: 0.5}, wantErr: service.ErrNeedsLogin},
		{name: "somebody else's upload", actor: w.user, source: foreign, crop: mediapkg.Crop{Size: 0.5}, wantErr: service.ErrNotFound},
		{name: "unknown file", actor: w.user, source: "missing.png", crop: mediapkg.Crop{Size: 0.5}, wantErr: service.ErrNotFound},
		{name: "square outside the picture", actor: w.user, source: w.source, crop: mediapkg.Crop{Left: 0.8, Size: 0.5}, field: "crop"},
		{name: "zero size", actor: w.user, source: w.source, crop: mediapkg.Crop{}, field: "crop"},
		{name: "unreadable image", actor: w.user, source: unreadable.UploadedFname, crop: mediapkg.Crop{Size: 0.5}, field: "crop"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := w.svc.SetPicture(ctx, tt.actor, tt.source, tt.crop)
			require.Error(t, err)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
			} else {
				var verr *service.ValidationError
				require.ErrorAs(t, err, &verr)
				require.Equal(t, tt.field, verr.Field)
			}

			require.Nil(t, w.avatarID(t), "a refused picture changes nothing")
		})
	}

	rows := testutil.Must(factory.ListMediaUploads(ctx, w.db, w.user.ID))(t)
	require.Len(t, rows, 2, "no row is left behind: the source and the planted one")
}

func TestSetPicture_UploadFailureKeepsOldPicture(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newPictureWorld(t)

	require.NoError(t, w.svc.SetPicture(ctx, w.user, w.source, mediapkg.Crop{Size: 0.5}))
	old := *w.avatarID(t)

	w.storage.FailUploadWith(io.ErrClosedPipe)

	require.Error(t, w.svc.SetPicture(ctx, w.user, w.source, mediapkg.Crop{Size: 0.5}))
	require.Equal(t, old, *w.avatarID(t))
}

func TestSetPicture_DownloadFailure(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newPictureWorld(t)
	w.storage.FailDownloadWith(io.ErrClosedPipe)

	require.ErrorIs(t, w.svc.SetPicture(ctx, w.user, w.source, mediapkg.Crop{Size: 0.5}), io.ErrClosedPipe)
	require.Nil(t, w.avatarID(t))
}

func TestRemovePicture(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newPictureWorld(t)

	require.ErrorIs(t, w.svc.RemovePicture(ctx, nil), service.ErrNeedsLogin)

	require.NoError(t, w.svc.SetPicture(ctx, w.user, w.source, mediapkg.Crop{Size: 0.5}))
	id := *w.avatarID(t)

	require.NoError(t, w.svc.RemovePicture(ctx, w.user))
	require.Nil(t, w.avatarID(t))
	require.Empty(t, w.user.AvatarFname())

	// the file stays, as every upload does
	exists := testutil.Must(w.storage.ObjectExists(ctx, id+".jpg"))(t)
	require.True(t, exists)

	// removing again is fine
	require.NoError(t, w.svc.RemovePicture(ctx, w.user))
}
