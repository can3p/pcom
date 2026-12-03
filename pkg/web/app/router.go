package app

import (
	"fmt"
	"net/http"

	"github.com/can3p/gogo/util/ginhelpers"
	"github.com/can3p/gogo/util/ginhelpers/csrf"
	"github.com/can3p/pcom/pkg/admin"
	"github.com/can3p/pcom/pkg/auth"
	"github.com/can3p/pcom/pkg/logging"
	"github.com/can3p/pcom/pkg/model"
	"github.com/can3p/pcom/pkg/pgsession"
	"github.com/can3p/pcom/pkg/proofread"
	"github.com/can3p/pcom/pkg/proofread/claude"
	"github.com/can3p/pcom/pkg/service/registry"
	"github.com/can3p/pcom/pkg/util/ginhelpers/csp"
	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// NewServices builds the services from d, as New does when d.Services is
// nil. web serve builds them first, to register their background jobs.
func NewServices(d *Deps) *registry.Services {
	return registry.New(d.DB, registry.Deps{Jobs: d.Jobs, MediaStorage: d.MediaStorage, STT: d.STT, Site: siteOf(d), SenderAddress: d.Config.SenderAddress, AdminAddress: d.Config.AdminAddress, ProfileAboutMaxLength: d.Config.ProfileAboutMaxLength, CommentMaxLength: d.Config.CommentMaxLength, PostBodyMaxLength: d.Config.PostBodyMaxLength, PostSubjectMaxLength: d.Config.PostSubjectMaxLength, PromptMaxLength: d.Config.PromptMaxLength, UserStylesMaxLength: d.Config.UserStylesMaxLength, DraftExcerptLength: d.Config.DraftExcerptLength, PageSize: d.Config.PageSize, RSSLimit: d.Config.RSSLimit, MaxUploadSize: d.Config.MaxUploadSize, AvatarSize: d.Config.AvatarSize, FeedFetch: d.Config.FeedFetch, FeedPollInterval: d.Config.FeedPollInterval, Logger: d.Logger, CodeKey: d.Config.SessionSalt, Login: d.Config.Login, ProofreadModel: proofreadModel(d.Config.Proofread.Claude), ProofreadLimits: d.Config.Proofread.Limits, ProofreadModels: d.Config.Proofread.Models, Subscriptions: d.Config.Subscriptions, Notes: d.Config.Notes})
}

// New builds the gin engine: middleware, templates and every route group.
func New(d *Deps) *gin.Engine {
	db := d.DB

	if d.Services == nil {
		d.Services = NewServices(d)
	}

	if d.Guard == nil {
		d.Guard = NewAbuseGuard(d)
	}

	maxAge := d.Config.SessionMaxAge
	if maxAge == 0 {
		maxAge = pgsession.DefaultMaxAge
	}

	store := pgsession.NewStore(db, []byte(d.Config.SessionSalt))
	store.Options(sessions.Options{
		Path: "/",
		// safari wouldn't allow to save secure cookie
		// if server works on localhost
		Secure:   d.Config.SecureCookies,
		HttpOnly: true,
		MaxAge:   int(maxAge.Seconds()),
		SameSite: http.SameSiteLaxMode,
	})

	logger := d.Logger
	if logger == nil {
		logger = zap.NewNop()
	}

	router := gin.New()
	router.Use(logging.Middleware(logger))
	router.Use(bodyLimits(d.Config.MaxBodySize, d.Config.MaxUploadSize, d.Config.MaxImportSize, d.Services.Notes.Limits().CaptureMaxBytes))

	router.Use(ginhelpers.Configure(ginhelpers.Options{
		RedirectToLogin: auth.RedirectToLogin(d.Config.SessionSalt),
		ShowErrors:      d.Config.ShowErrors,
	}))

	router.MaxMultipartMemory = 8 << 20 // 8 MiB

	if d.Config.ReportPanics {
		router.Use(logging.Recovery(func(c *gin.Context, err any) {
			// not auth.GetUserData: routes outside the auth group have no
			// session, and its MustGet would panic inside the recovery
			user := auth.GetAPIUserData(c).DBUser

			if nerr := d.Services.Accounts.SendAdminMail(c, admin.ClonedCustomRecovery(c, err), user); nerr != nil {
				logging.FromContext(c).Error("failed to queue the page failure notification", zap.Error(nerr))
			}

			c.AbortWithStatus(http.StatusInternalServerError)
		}))
	} else {
		logger.Info("custom error reporter skipped")
		router.Use(logging.Recovery(func(c *gin.Context, _ any) {
			c.AbortWithStatus(http.StatusInternalServerError)
		}))
	}

	router.SetFuncMap(funcmap(d.Config.StaticAsset, siteOf(d), d.Config.DevRoutes))
	router.LoadHTMLGlob(fmt.Sprintf("%s/*.html", d.Config.HTMLDir))

	csrfCheck := csrf.CSRFMiddleware(func(c *gin.Context) string { return auth.GetUserData(c).CSRFToken })
	// Only a full key opens the API; a notes key opens the notes routes alone.
	apiGroup := router.Group("/api/v1", func(c *gin.Context) { auth.AuthAPI(c, d.Services.Accounts, model.APIKeyScopeFull) }, logUser)
	notesAPI := router.Group("/api/v1", func(c *gin.Context) {
		auth.AuthAPI(c, d.Services.Accounts, model.APIKeyScopeFull, model.APIKeyScopeNotes)
	}, logUser)
	setupNotesApi(notesAPI, d)
	r := router.Group("/", csp.New(csp.Options{HSTS: d.Config.HSTS, StaticCDN: d.Config.StaticCDN, MediaCDN: d.Config.MediaCDN}), sessions.Sessions("sess", store), func(c *gin.Context) { auth.Auth(c, d.Services.Accounts) }, logUser)
	controls := r.Group("/controls", auth.EnforceAuth)
	actions := controls.Group("/action", csrfCheck)
	nonControlsForms := r.Group("/form", csrfCheck)
	controlsForms := controls.Group("/form", csrfCheck)
	checkedPages := r.Group("/", csrfCheck)

	mountRoutes(d, router, apiGroup, r, controls, actions, nonControlsForms, controlsForms, checkedPages)

	return router
}

// proofreadModel is the Claude client of the proofread service, or nil,
// which turns the feature off, when no API key is set.
func proofreadModel(opts claude.Options) proofread.Model {
	if opts.APIKey == "" {
		return nil
	}

	return claude.New(opts)
}

// logUser adds the user ID to the request's logger once auth knows the user.
func logUser(c *gin.Context) {
	if u := auth.GetAPIUserData(c).DBUser; u != nil {
		logging.With(c, zap.String("user_id", u.ID))
	}
}
