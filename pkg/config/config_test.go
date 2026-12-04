package config_test

import (
	"fmt"
	"github.com/can3p/pcom/pkg/service/connections"
	"github.com/can3p/pcom/pkg/service/posts"
	"maps"
	"os"
	"sort"
	"testing"
	"time"

	"github.com/can3p/gogo/settings"
	"github.com/can3p/pcom/pkg/abuse"
	"github.com/can3p/pcom/pkg/config"
	"github.com/can3p/pcom/pkg/emailaddr"
	"github.com/can3p/pcom/pkg/feedops/reader"
	"github.com/can3p/pcom/pkg/jobs"
	"github.com/can3p/pcom/pkg/media/server/storage/s3"
	"github.com/can3p/pcom/pkg/pgsession"
	"github.com/can3p/pcom/pkg/proofread"
	"github.com/can3p/pcom/pkg/proofread/claude"
	"github.com/can3p/pcom/pkg/service/accounts"
	"github.com/can3p/pcom/pkg/service/feeds"
	"github.com/can3p/pcom/pkg/service/media"
	"github.com/can3p/pcom/pkg/service/notes"
	proofreadsvc "github.com/can3p/pcom/pkg/service/proofread"
	"github.com/can3p/pcom/pkg/service/subscriptions"
	"github.com/can3p/pcom/pkg/web/app"
	"github.com/jessevdk/go-flags"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zapcore"
)

// serveOnly records the parsed settings instead of serving.
type serveOnly struct {
	config.Serve
}

func (*serveOnly) Execute([]string) error { return nil }

func newServeParser() (*flags.Parser, *serveOnly) {
	p := config.NewParser()
	cmd := &serveOnly{}

	if _, err := p.AddCommand("serve", "", "", cmd); err != nil {
		panic(err)
	}

	return p, cmd
}

// envKeys lists every environment variable the serve settings read.
func envKeys(t *testing.T) map[string]*flags.Option {
	t.Helper()

	p, _ := newServeParser()
	keys := map[string]*flags.Option{}

	var walk func(g *flags.Group)
	walk = func(g *flags.Group) {
		for _, o := range g.Options() {
			require.NotEmpty(t, o.EnvKeyWithNamespace(), "--%s has no env: tag", o.LongNameWithNamespace())
			keys[o.EnvKeyWithNamespace()] = o
		}

		for _, sub := range g.Groups() {
			walk(sub)
		}
	}
	walk(p.Find("serve").Group)

	return keys
}

// required is the smallest environment serve starts with.
var required = map[string]string{
	"DATABASE_URL":      "postgres://db/pcom",
	"SITE_ROOT":         "https://pcom.test",
	"SESSION_SALT":      "salt-value",
	"SENDER_ADDRESS":    "pcom@pcom.test",
	"MJ_APIKEY_PUBLIC":  "mj-public",
	"MJ_APIKEY_PRIVATE": "mj-private-value",

	"USER_MEDIA_ENDPOINT": "http://tommy:9000",
	"USER_MEDIA_BUCKET":   "pcom-media",
	"USER_MEDIA_REGION":   "eu-west-1",
	"USER_MEDIA_KEY":      "media-key",
	"USER_MEDIA_SECRET":   "media-secret",
}

// parseServe parses `serve` with exactly env set: every other variable the
// settings read is unset.
func parseServe(t *testing.T, env map[string]string, args ...string) (*config.Serve, error) {
	t.Helper()

	for k := range envKeys(t) {
		t.Setenv(k, "") // restores the old value when the test ends
		require.NoError(t, os.Unsetenv(k))
	}

	for k, v := range env {
		t.Setenv(k, v)
	}

	p, cmd := newServeParser()
	_, err := settings.Parse(p, append([]string{"serve"}, args...))

	return &cmd.Serve, err
}

func with(extra map[string]string) map[string]string {
	env := maps.Clone(required)
	maps.Copy(env, extra)

	return env
}

func TestServe_EveryVariable(t *testing.T) {
	type row struct {
		env   string
		value string
		get   func(*config.Serve) any
		def   any // with the variable unset; nil for required variables
		want  any
	}

	rows := []row{
		{"DATABASE_URL", "postgres://other/db", func(s *config.Serve) any { return s.Database.URL }, nil, "postgres://other/db"},
		{"SITE_ROOT", "https://other.test", func(s *config.Serve) any { return s.Web.SiteRoot }, nil, "https://other.test"},
		{"SESSION_SALT", "other-salt", func(s *config.Serve) any { return s.Web.SessionSalt.Reveal() }, nil, "other-salt"},
		{"PORT", "9123", func(s *config.Serve) any { return s.Web.Port }, 8080, 9123},
		{"GIN_MODE", "release", func(s *config.Serve) any { return s.Web.GinMode }, "", "release"},
		{"HTML_DIR", "tpl", func(s *config.Serve) any { return s.Web.HTMLDir }, "client/html", "tpl"},
		{"FORCE_SIGNUP", "true", func(s *config.Serve) any { return s.Web.ForceSignup.On() }, false, true},
		{"STATIC_CDN", "https://cdn.test", func(s *config.Serve) any { return s.Web.StaticCDN }, "", "https://cdn.test"},
		{"SESSION_MAX_AGE", "48h", func(s *config.Serve) any { return s.Web.SessionMaxAge }, pgsession.DefaultMaxAge, 48 * time.Hour},
		{"SESSION_CLEANUP_INTERVAL", "5m", func(s *config.Serve) any { return s.Web.SessionCleanupInterval }, pgsession.DefaultCleanupInterval, 5 * time.Minute},
		{"SECURE_COOKIES", "false", func(s *config.Serve) any { return s.Web.SecureCookies.On() }, true, false},
		{"HSTS", "false", func(s *config.Serve) any { return s.Web.HSTS.On() }, true, false},
		{"STATIC_CACHE", "false", func(s *config.Serve) any { return s.Web.StaticCache.On() }, true, false},
		{"MEDIA_PERMA_CACHE", "false", func(s *config.Serve) any { return s.Web.MediaPermaCache.On() }, true, false},
		{"SHOW_ERRORS", "true", func(s *config.Serve) any { return s.Web.ShowErrors.On() }, false, true},
		{"REPORT_PANICS", "false", func(s *config.Serve) any { return s.Web.ReportPanics.On() }, true, false},
		{"LOG_LEVEL", "debug", func(s *config.Serve) any { return s.Web.ZapLevel() }, zapcore.InfoLevel, zapcore.DebugLevel},
		{"LOG_FORMAT", "console", func(s *config.Serve) any { return s.Web.LogFormat }, "json", "console"},
		{"ENABLE_PPROF", "true", func(s *config.Serve) any { return s.Web.EnablePprof.On() }, false, true},
		{"DEV_ROUTES", "true", func(s *config.Serve) any { return s.Web.DevRoutes.On() }, false, true},
		{"DEV_TOMMY_URL", "http://localhost:1/ui/", func(s *config.Serve) any { return s.Web.DevTommyURL }, "", "http://localhost:1/ui/"},
		{"DEV_S3_URL", "http://localhost:2", func(s *config.Serve) any { return s.Web.DevS3URL }, "", "http://localhost:2"},
		{"DEV_POSTGRES_URL", "postgres://u:p@localhost:3/db", func(s *config.Serve) any { return s.Web.DevPostgresURL }, "", "postgres://u:p@localhost:3/db"},
		{"PAGE_SIZE", "10", func(s *config.Serve) any { return s.Limits.PageSize }, 30, 10},
		{"RSS_LIMIT", "20", func(s *config.Serve) any { return s.Limits.RSSLimit }, 50, 20},
		{"SENDER_ADDRESS", "other@pcom.test", func(s *config.Serve) any { return s.Mail.SenderAddress }, nil, "other@pcom.test"},
		{"ADMIN_ADDRESS", "admin@pcom.test", func(s *config.Serve) any { return s.Mail.AdminAddress }, "", "admin@pcom.test"},
		{"JOBS_POLL_INTERVAL", "250ms", func(s *config.Serve) any { return s.Jobs.PollInterval }, jobs.DefaultPollInterval, 250 * time.Millisecond},
		{"JOBS_WORKERS", "3", func(s *config.Serve) any { return s.Jobs.Workers }, jobs.DefaultWorkers, 3},
		{"JOBS_RETENTION", "2h", func(s *config.Serve) any { return s.Jobs.Retention }, jobs.DefaultRetention, 2 * time.Hour},
		{"EMAIL_RETRY_INTERVALS", "1s,2s", func(s *config.Serve) any { return s.Mail.RetryIntervals }, []time.Duration{10 * time.Second, 60 * time.Second, 30 * time.Minute}, []time.Duration{time.Second, 2 * time.Second}},
		{"MJ_APIKEY_PUBLIC", "other-public", func(s *config.Serve) any { return s.Mail.Mailjet.ApiKeyPublic }, nil, "other-public"},
		{"MJ_APIKEY_PRIVATE", "other-private", func(s *config.Serve) any { return s.Mail.Mailjet.ApiKeyPrivate.Reveal() }, nil, "other-private"},
		{"MJ_API_BASE", "http://tommy:8822", func(s *config.Serve) any { return s.Mail.Mailjet.BaseURL }, "", "http://tommy:8822"},
		{"MJ_TIMEOUT", "5s", func(s *config.Serve) any { return s.Mail.Mailjet.Timeout }, 30 * time.Second, 5 * time.Second},
		{"USER_MEDIA_ENDPOINT", "http://tommy:9000", func(s *config.Serve) any { return s.Media.Endpoint }, nil, "http://tommy:9000"},
		{"USER_MEDIA_BUCKET", "pcom-media", func(s *config.Serve) any { return s.Media.Bucket }, nil, "pcom-media"},
		{"USER_MEDIA_REGION", "eu-west-1", func(s *config.Serve) any { return s.Media.Region }, nil, "eu-west-1"},
		{"USER_MEDIA_KEY", "media-key", func(s *config.Serve) any { return s.Media.Key }, nil, "media-key"},
		{"USER_MEDIA_SECRET", "media-secret", func(s *config.Serve) any { return s.Media.Secret.Reveal() }, nil, "media-secret"},
		{"USER_MEDIA_PATH_STYLE", "true", func(s *config.Serve) any { return s.Media.PathStyle.On() }, false, true},
		{"PROFILE_ABOUT_MAX_LENGTH", "300", func(s *config.Serve) any { return s.Limits.ProfileAboutMaxLength }, accounts.DefaultProfileAboutMaxLength, 300},
		{"COMMENT_MAX_LENGTH", "500", func(s *config.Serve) any { return s.Limits.CommentMaxLength }, posts.DefaultCommentMaxLength, 500},
		{"POST_BODY_MAX_LENGTH", "900", func(s *config.Serve) any { return s.Limits.PostBodyMaxLength }, posts.DefaultPostBodyMaxLength, 900},
		{"POST_SUBJECT_MAX_LENGTH", "50", func(s *config.Serve) any { return s.Limits.PostSubjectMaxLength }, posts.DefaultPostSubjectMaxLength, 50},
		{"PROMPT_MAX_LENGTH", "700", func(s *config.Serve) any { return s.Limits.PromptMaxLength }, posts.DefaultPromptMaxLength, 700},
		{"DRAFT_EXCERPT_LENGTH", "40", func(s *config.Serve) any { return s.Limits.DraftExcerptLength }, connections.DefaultDraftExcerptLength, 40},
		{"USER_STYLES_MAX_LENGTH", "800", func(s *config.Serve) any { return s.Limits.UserStylesMaxLength }, accounts.DefaultUserStylesMaxLength, 800},
		{"USER_MEDIA_CDN", "https://media.test", func(s *config.Serve) any { return s.Media.CDN }, "", "https://media.test"},
		{"LOGIN_CODE_LIFETIME", "5m", func(s *config.Serve) any { return s.Login.CodeLifetime }, accounts.DefaultLoginLimits.CodeLifetime, 5 * time.Minute},
		{"LOGIN_CODE_TRIES", "3", func(s *config.Serve) any { return s.Login.CodeTries }, accounts.DefaultLoginLimits.CodeTries, 3},
		{"LOGIN_CODES_MAILED", "2", func(s *config.Serve) any { return s.Login.CodesMailed }, accounts.DefaultLoginLimits.CodesMailed, 2},
		{"LOGIN_CODES_MAILED_WINDOW", "30m", func(s *config.Serve) any { return s.Login.CodesMailedWindow }, accounts.DefaultLoginLimits.CodesMailedWindow, 30 * time.Minute},
		{"LOGIN_WRONG_TRIES", "20", func(s *config.Serve) any { return s.Login.WrongTries }, accounts.DefaultLoginLimits.WrongTries, 20},
		{"LOGIN_WRONG_TRIES_WINDOW", "2h", func(s *config.Serve) any { return s.Login.WrongTriesWindow }, accounts.DefaultLoginLimits.WrongTriesWindow, 2 * time.Hour},
		{"LOGIN_UNCONFIRMED_LIFETIME", "48h", func(s *config.Serve) any { return s.Login.UnconfirmedLifetime }, accounts.DefaultLoginLimits.UnconfirmedLifetime, 48 * time.Hour},
		{"PROOFREAD_ANTHROPIC_KEY", "sk-test", func(s *config.Serve) any { return s.Proofread.AnthropicKey.Reveal() }, "", "sk-test"},
		{"PROOFREAD_ANTHROPIC_ENDPOINT", "http://wiremock:8080", func(s *config.Serve) any { return s.Proofread.AnthropicEndpoint }, claude.DefaultEndpoint, "http://wiremock:8080"},
		{"PROOFREAD_GRAMMAR_MODEL", "claude-x", func(s *config.Serve) any { return s.Proofread.GrammarModel }, proofreadsvc.DefaultGrammarModel, "claude-x"},
		{"PROOFREAD_GRAMMAR_EFFORT", "high", func(s *config.Serve) any { return proofread.Effort(s.Proofread.GrammarEffort) }, proofreadsvc.DefaultGrammarEffort, proofread.EffortHigh},
		{"PROOFREAD_STYLE_MODEL", "claude-y", func(s *config.Serve) any { return s.Proofread.StyleModel }, proofreadsvc.DefaultStyleModel, "claude-y"},
		{"PROOFREAD_STYLE_EFFORT", "low", func(s *config.Serve) any { return proofread.Effort(s.Proofread.StyleEffort) }, proofreadsvc.DefaultStyleEffort, proofread.EffortLow},
		{"PROOFREAD_GRAMMAR_PER_HOUR", "4", func(s *config.Serve) any { return s.Proofread.GrammarPerHour }, proofreadsvc.DefaultGrammarPerHour, 4},
		{"PROOFREAD_STYLE_PER_HOUR", "2", func(s *config.Serve) any { return s.Proofread.StylePerHour }, proofreadsvc.DefaultStylePerHour, 2},
		{"PROOFREAD_SITE_DAILY_REQUESTS", "500", func(s *config.Serve) any { return s.Proofread.SiteDailyRequests }, proofreadsvc.DefaultSiteDailyRequests, 500},
		{"PROOFREAD_NOTE_MAX_LENGTH", "300", func(s *config.Serve) any { return s.Proofread.NoteMaxLength }, proofreadsvc.DefaultNoteMaxLength, 300},
		{"PROOFREAD_TIMEOUT", "30s", func(s *config.Serve) any { return s.Proofread.Timeout }, claude.DefaultTimeout, 30 * time.Second},
		{"PROOFREAD_GRAMMAR_MAX_TOKENS", "1000", func(s *config.Serve) any { return s.Proofread.GrammarMaxTokens }, claude.DefaultGrammarMaxTokens, 1000},
		{"PROOFREAD_STYLE_MAX_TOKENS", "2000", func(s *config.Serve) any { return s.Proofread.StyleMaxTokens }, claude.DefaultStyleMaxTokens, 2000},
		{"LOGIN_PRUNE_EVERY", "10m", func(s *config.Serve) any { return s.Login.PruneEvery }, accounts.DefaultLoginLimits.PruneEvery, 10 * time.Minute},
		{"READ_HEADER_TIMEOUT", "3s", func(s *config.Serve) any { return s.Web.ReadHeaderTimeout }, app.DefaultReadHeaderTimeout, 3 * time.Second},
		{"READ_TIMEOUT", "30s", func(s *config.Serve) any { return s.Web.ReadTimeout }, app.DefaultReadTimeout, 30 * time.Second},
		{"WRITE_TIMEOUT", "200s", func(s *config.Serve) any { return s.Web.WriteTimeout }, app.DefaultWriteTimeout, 200 * time.Second},
		{"IDLE_TIMEOUT", "30s", func(s *config.Serve) any { return s.Web.IdleTimeout }, app.DefaultIdleTimeout, 30 * time.Second},
		{"SHUTDOWN_TIMEOUT", "10s", func(s *config.Serve) any { return s.Web.ShutdownTimeout }, 4 * time.Second, 10 * time.Second},
		{"MAX_BODY_SIZE", "2048", func(s *config.Serve) any { return s.Limits.MaxBodySize }, int64(app.DefaultMaxBodySize), int64(2048)},
		{"MAX_UPLOAD_SIZE", "4096", func(s *config.Serve) any { return s.Limits.MaxUploadSize }, int64(media.DefaultMaxUploadSize), int64(4096)},
		{"AVATAR_SIZE", "256", func(s *config.Serve) any { return s.Limits.AvatarSize }, media.DefaultAvatarSize, 256},
		{"MAX_IMPORT_SIZE", "8192", func(s *config.Serve) any { return s.Limits.MaxImportSize }, int64(app.DefaultMaxImportSize), int64(8192)},
		{"RSS_POLL_INTERVAL", "1m", func(s *config.Serve) any { return s.Feeds.PollInterval }, feeds.DefaultPollInterval, time.Minute},
		{"RSS_FETCH_TIMEOUT", "2s", func(s *config.Serve) any { return s.Feeds.FetchTimeout }, reader.DefaultFeedTimeout, 2 * time.Second},
		{"RSS_IMAGE_TIMEOUT", "5s", func(s *config.Serve) any { return s.Feeds.ImageTimeout }, reader.DefaultMediaTimeout, 5 * time.Second},
		{"RSS_MAX_FEED_SIZE", "1024", func(s *config.Serve) any { return s.Feeds.MaxFeedSize }, int64(reader.DefaultMaxFeedSize), int64(1024)},
		{"RSS_ALLOW_PRIVATE_ADDRESSES", "true", func(s *config.Serve) any { return s.Feeds.AllowPrivateAddresses.On() }, false, true},
		{"EMAIL_MX_TIMEOUT", "0s", func(s *config.Serve) any { return s.Email.MXTimeout }, emailaddr.DefaultMXTimeout, time.Duration(0)},
		{"EMAIL_MX_CACHE", "5m", func(s *config.Serve) any { return s.Email.MXCache }, emailaddr.DefaultCacheTTL, 5 * time.Minute},
		{"EMAIL_MX_CACHE_SIZE", "50", func(s *config.Serve) any { return s.Email.MXCacheSize }, emailaddr.DefaultCacheSize, 50},
		{"EMAIL_ALLOW_DISPOSABLE", "true", func(s *config.Serve) any { return s.Email.AllowDisposable.On() }, false, true},
		{"USER_MEDIA_TIMEOUT", "5s", func(s *config.Serve) any { return s.Media.Timeout }, s3.DefaultTimeout, 5 * time.Second},
		{"SUBSCRIBE_CONFIRM_LIFETIME", "24h", func(s *config.Serve) any { return s.Subscriptions.ConfirmLifetime }, subscriptions.DefaultConfirmLifetime, 24 * time.Hour},
		{"SUBSCRIBE_CONFIRMS_PER_ADDRESS", "5", func(s *config.Serve) any { return s.Subscriptions.ConfirmsPerAddress }, subscriptions.DefaultConfirmsPerAddress, 5},
		{"SUBSCRIBE_MANAGE_LINKS_PER_ADDRESS", "6", func(s *config.Serve) any { return s.Subscriptions.ManageLinksPerAddress }, subscriptions.DefaultManageLinksPerAddress, 6},
		{"SUBSCRIBE_CONFIRMS_PER_HOUR", "7", func(s *config.Serve) any { return s.Subscriptions.ConfirmsPerHour }, subscriptions.DefaultConfirmsPerHour, 7},
		{"SUBSCRIBE_DOMAIN_LOOKUPS_PER_HOUR", "8", func(s *config.Serve) any { return s.Subscriptions.DomainLookupsPerHour }, subscriptions.DefaultDomainLookupsPerHour, 8},
		{"SUBSCRIBE_POW_DIFFICULTY", "12", func(s *config.Serve) any { return s.Subscriptions.PowDifficulty }, abuse.DefaultPowDifficulty, 12},
		{"SUBSCRIBE_POW_MAX_AGE", "5m", func(s *config.Serve) any { return s.Subscriptions.PowMaxAge }, abuse.DefaultPowMaxAge, 5 * time.Minute},
		{"SUBSCRIBE_MIN_FILL_TIME", "0s", func(s *config.Serve) any { return s.Subscriptions.MinFillTime }, abuse.DefaultMinFillTime, time.Duration(0)},
		{"SUBSCRIBE_PRUNE_EVERY", "10m", func(s *config.Serve) any { return s.Subscriptions.PruneEvery }, subscriptions.DefaultPruneEvery, 10 * time.Minute},
		{"NOTE_BODY_MAX_LENGTH", "900", func(s *config.Serve) any { return s.Notes.BodyMaxLength }, notes.DefaultBodyMaxLength, 900},
		{"NOTE_TAG_MAX_LENGTH", "20", func(s *config.Serve) any { return s.Notes.TagMaxLength }, notes.DefaultTagMaxLength, 20},
		{"NOTE_TAGS_MAX", "5", func(s *config.Serve) any { return s.Notes.TagsMax }, notes.DefaultTagsMax, 5},
		{"NOTE_SOURCE_TITLE_MAX_LENGTH", "120", func(s *config.Serve) any { return s.Notes.SourceTitleMaxLength }, notes.DefaultSourceTitleMaxLength, 120},
		{"NOTE_PHOTO_MAX_DIMENSION", "1024", func(s *config.Serve) any { return s.Notes.PhotoMaxDimension }, notes.DefaultPhotoMaxDimension, 1024},
		{"NOTE_AUDIO_MAX_DURATION", "5m", func(s *config.Serve) any { return s.Notes.AudioMaxDuration }, notes.DefaultAudioMaxDuration, 5 * time.Minute},
		{"NOTE_AUDIO_MAX_BYTES", "4096", func(s *config.Serve) any { return s.Notes.AudioMaxBytes }, int64(notes.DefaultAudioMaxBytes), int64(4096)},
		{"NOTE_AUDIO_BITRATE", "16000", func(s *config.Serve) any { return s.Notes.AudioBitrate }, notes.DefaultAudioBitrate, 16000},
		{"NOTE_CAPTURE_MAX_BYTES", "8192", func(s *config.Serve) any { return s.Notes.CaptureMaxBytes }, int64(notes.DefaultCaptureMaxBytes), int64(8192)},
		{"NOTE_QUOTE_SOURCE_WINDOW", "1h", func(s *config.Serve) any { return s.Notes.QuoteSourceWindow }, notes.DefaultQuoteSourceWindow, time.Hour},
		{"NOTE_PANEL_TAGS", "3", func(s *config.Serve) any { return s.Notes.PanelTags }, notes.DefaultPanelTags, 3},
		{"NOTE_ATTACH_POSTS", "4", func(s *config.Serve) any { return s.Notes.AttachPosts }, notes.DefaultAttachPosts, 4},
		{"STT_PROVIDER", "openai-compat", func(s *config.Serve) any { return s.STT.Provider }, "", "openai-compat"},
		{"STT_TIMEOUT", "30s", func(s *config.Serve) any { return s.STT.Timeout }, notes.DefaultSTTTimeout, 30 * time.Second},
		{"STT_WORKERS", "4", func(s *config.Serve) any { return s.STT.Workers }, notes.DefaultSTTWorkers, 4},
		{"STT_ATTEMPTS", "3", func(s *config.Serve) any { return s.STT.Attempts }, notes.DefaultSTTAttempts, 3},
		{"STT_MINUTES_PER_DAY", "15", func(s *config.Serve) any { return s.STT.MinutesPerDay }, notes.DefaultSTTMinutesPerDay, 15},
		{"STT_SITE_MINUTES_PER_DAY", "600", func(s *config.Serve) any { return s.STT.SiteMinutesPerDay }, notes.DefaultSTTSiteMinutesPerDay, 600},
		{"STT_OPENAI_COMPAT_ENDPOINT", "http://wiremock:8080/stt", func(s *config.Serve) any { return s.STT.OpenAICompat.Endpoint }, notes.DefaultSTTEndpoint, "http://wiremock:8080/stt"},
		{"STT_OPENAI_COMPAT_MODEL", "whisper-x", func(s *config.Serve) any { return s.STT.OpenAICompat.Model }, notes.DefaultSTTModel, "whisper-x"},
		{"STT_OPENAI_COMPAT_KEY", "stt-key", func(s *config.Serve) any { return s.STT.OpenAICompat.Key.Reveal() }, "", "stt-key"},
	}

	keys := envKeys(t)
	tested := map[string]bool{}

	for _, r := range rows {
		tested[r.env] = true

		t.Run(r.env, func(t *testing.T) {
			_, ok := keys[r.env]
			require.True(t, ok, "no setting reads $%s", r.env)

			got, err := parseServe(t, with(map[string]string{r.env: r.value}))
			require.NoError(t, err)
			require.Equal(t, r.want, r.get(got), "with $%s=%s", r.env, r.value)

			if r.def == nil {
				require.True(t, keys[r.env].Required, "$%s has no default, so it must be required", r.env)
				return
			}

			env := with(nil)
			delete(env, r.env)

			got, err = parseServe(t, env)
			require.NoError(t, err)
			require.Equal(t, r.def, r.get(got), "with $%s unset", r.env)
		})
	}

	var untested []string
	for k := range keys {
		if !tested[k] {
			untested = append(untested, k)
		}
	}
	sort.Strings(untested)
	require.Empty(t, untested, "every setting needs a row in this table")
}

func TestServe_RequiredVariables(t *testing.T) {
	for env, opt := range envKeys(t) {
		if !opt.Required {
			continue
		}

		t.Run(env, func(t *testing.T) {
			for _, value := range []string{"unset", ""} {
				vars := with(nil)
				if value == "unset" {
					delete(vars, env)
				} else {
					vars[env] = value
				}

				_, err := parseServe(t, vars)
				require.ErrorContains(t, err, "$"+env, "with $%s %s", env, value)
			}
		})
	}
}

func TestServe_SecretsDontPrint(t *testing.T) {
	got, err := parseServe(t, with(map[string]string{"USER_MEDIA_SECRET": "media-secret-value", "PROOFREAD_ANTHROPIC_KEY": "anthropic-key-value", "STT_OPENAI_COMPAT_KEY": "stt-key-value"}))
	require.NoError(t, err)

	for _, format := range []string{"%v", "%+v", "%#v", "%s"} {
		out := fmt.Sprintf(format, *got)
		for _, secret := range []string{"salt-value", "mj-private-value", "media-secret-value", "anthropic-key-value", "stt-key-value"} {
			require.NotContains(t, out, secret, format)
		}
	}
}

func TestServe_Validate(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		err  string
	}{
		{name: "transcription off needs no key"},
		{name: "a selected backend needs its key", env: map[string]string{"STT_PROVIDER": "openai-compat"}, err: "$STT_OPENAI_COMPAT_KEY"},
		{name: "a selected backend with its key", env: map[string]string{"STT_PROVIDER": "openai-compat", "STT_OPENAI_COMPAT_KEY": "k"}},
		{name: "a key alone selects nothing", env: map[string]string{"STT_OPENAI_COMPAT_KEY": "k"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseServe(t, with(tc.env))
			require.NoError(t, err)

			if tc.err == "" {
				require.NoError(t, got.Validate())
			} else {
				require.ErrorContains(t, got.Validate(), tc.err)
			}
		})
	}

	_, err := parseServe(t, with(map[string]string{"STT_PROVIDER": "whisper.cpp"}))
	require.Error(t, err, "an unknown backend")
}

func TestSwitch(t *testing.T) {
	showErrors := func(s *config.Serve) bool { return s.Web.ShowErrors.On() }
	hsts := func(s *config.Serve) bool { return s.Web.HSTS.On() }

	cases := []struct {
		name string
		env  map[string]string
		args []string
		get  func(*config.Serve) bool
		want bool
		err  string
	}{
		{name: "flag alone turns it on", args: []string{"--show-errors"}, get: showErrors, want: true},
		{name: "flag turns a default-on switch off", args: []string{"--hsts=false"}, get: hsts, want: false},
		{name: "1 is true", env: map[string]string{"SHOW_ERRORS": "1"}, get: showErrors, want: true},
		{name: "0 is false", env: map[string]string{"HSTS": "0"}, get: hsts, want: false},
		{name: "empty is an error, not a default", env: map[string]string{"SHOW_ERRORS": ""}, err: "want true or false"},
		{name: "garbage is an error", env: map[string]string{"SHOW_ERRORS": "yes please"}, err: "want true or false"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseServe(t, with(tc.env), tc.args...)
			if tc.err != "" {
				require.ErrorContains(t, err, tc.err)
				return
			}

			require.NoError(t, err)
			require.Equal(t, tc.want, tc.get(got))
		})
	}
}
