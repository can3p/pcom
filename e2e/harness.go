// Package e2e runs the real web binary against a fresh database and drives it
// over HTTP. Tests only see what a browser would see (status codes, headers,
// HTML), so they keep passing while the code behind the routes is refactored.
//
// Every test package that uses Start needs a TestMain that calls Main:
//
//	func TestMain(m *testing.M) { e2e.Main(m) }
package e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"math/bits"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/can3p/gogo/testcontainers/postgres"
	"github.com/can3p/pcom/pkg/repo"
	"github.com/can3p/pcom/pkg/service/accounts"
	"github.com/can3p/pcom/pkg/testutil/testdb"
	"github.com/can3p/pcom/pkg/testutil/tommy"
	"github.com/can3p/pcom/pkg/testutil/wiremock"
)

// SessionSalt is the SESSION_SALT of the app under test. The login code key
// comes from it, so LoginAs can ask for a code of its own.
const SessionSalt = "test"

// SubscribePowDifficulty is the leading zero bits of the proof of work the
// app under test asks of the subscribe form: low, so SolveChallenge is quick.
const SubscribePowDifficulty = 4

// SolveChallenge finds the nonce of a proof-of-work challenge the way the
// pow controller does: SHA-256 over the token and the decimal nonce must
// start with as many zero bits as the token's third field says.
func SolveChallenge(t testing.TB, token string) string {
	t.Helper()

	parts := strings.Split(token, ".")
	if len(parts) != 4 {
		t.Fatalf("e2e: %q is not a challenge", token)
	}

	difficulty, err := strconv.Atoi(parts[2])
	if err != nil {
		t.Fatalf("e2e: %q has no difficulty", token)
	}

	for n := 0; ; n++ {
		sum := sha256.Sum256([]byte(token + strconv.Itoa(n)))

		zeros := 0

		for _, b := range sum {
			if b != 0 {
				zeros += bits.LeadingZeros8(b)
				break
			}

			zeros += 8
		}

		if zeros >= difficulty {
			return strconv.Itoa(n)
		}
	}
}

var (
	// repoRoot is the module root, resolved from this file.
	repoRoot = func() string {
		_, file, _, _ := runtime.Caller(0)
		return filepath.Dir(filepath.Dir(file))
	}()

	// binPath is the web binary built by Main; empty when Main didn't build it.
	binPath string
)

// Main builds the web binary once for the test package, runs the tests and
// cleans up. With -short it builds nothing, and Start skips the test.
func Main(m *testing.M) {
	os.Exit(Run(m))
}

// Run is Main without the exit: it returns the exit code, for a TestMain
// that has its own setup and teardown around the tests.
func Run(m *testing.M) int {
	flag.Parse()

	if testing.Short() {
		return m.Run()
	}

	dir, err := os.MkdirTemp("", "pcom-e2e-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		return 1
	}
	defer func() { _ = os.RemoveAll(dir) }()

	binPath, err = buildBinary(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		return 1
	}

	code := m.Run()

	_ = postgres.Cleanup()
	_ = tommy.Cleanup()
	_ = wiremock.Cleanup()

	return code
}

// buildBinary builds ./cmd/web with coverage instrumentation. An overlay adds
// a SIGTERM handler (testdata/exit_on_sigterm.go), so a stopped server exits
// normally and writes its coverage data to GOCOVERDIR.
func buildBinary(dir string) (string, error) {
	const hookPkg = "github.com/can3p/pcom/pkg/types"

	list := exec.Command("go", "list", "./...")
	list.Dir = repoRoot

	pkgs, err := list.Output()
	if err != nil {
		return "", fmt.Errorf("listing packages: %w", err)
	}

	var coverPkgs []string
	for p := range strings.FieldsSeq(string(pkgs)) {
		if p != hookPkg {
			coverPkgs = append(coverPkgs, p)
		}
	}

	overlay := map[string]map[string]string{"Replace": {
		filepath.Join(repoRoot, "pkg", "types", "zz_e2e_exit_on_sigterm.go"): filepath.Join(repoRoot, "e2e", "testdata", "exit_on_sigterm.go"),
	}}

	overlayJSON, err := json.Marshal(overlay)
	if err != nil {
		return "", err
	}

	overlayPath := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(overlayPath, overlayJSON, 0o600); err != nil {
		return "", err
	}

	bin := filepath.Join(dir, "web")
	cmd := exec.Command("go", "build", "-cover", "-coverpkg", strings.Join(coverPkgs, ","),
		"-overlay", overlayPath, "-o", bin, "./cmd/web")
	cmd.Dir = repoRoot

	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("building ./cmd/web: %w\n%s", err, out)
	}

	return bin, nil
}

// trackSourcesOnce stats every file of the repository. The server is a
// separate binary, so go test's cache doesn't see its sources, templates or
// migrations; it does see files a test stats, so this makes a change to any of
// them re-run the suite instead of replaying a cached pass. It runs from Start,
// because go test records file accesses only once m.Run has begun.
var trackSourcesOnce = sync.OnceValue(func() error {
	return filepath.WalkDir(repoRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() {
			if path != repoRoot && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
				return filepath.SkipDir
			}

			return nil
		}

		_, err = os.Stat(path)

		return err
	})
})

// App is one running instance of the web binary with its own database.
type App struct {
	// URL is the server's root, such as http://127.0.0.1:41234, without a
	// trailing slash.
	URL string
	// DB is the app's database, for creating fixtures with the factories and
	// asserting on rows.
	DB *sql.DB

	tommy *tommy.Tommy

	// loginMu keeps two LoginAs of one app from interleaving: the newest
	// attempt of an address is the one LoginAs finishes.
	loginMu sync.Mutex
}

// AdminAddress is the ADMIN_ADDRESS the binary runs with: admin
// notifications are sent to it.
const AdminAddress = "admin@pcom.test"

// unsentMailSQL counts the mail the app queued and hasn't sent: the
// unfinished River jobs that send mail (mail.*) or queue it (posts.*, subscriptions.*).
const unsentMailSQL = `SELECT count(*) FROM river_job WHERE (kind LIKE 'mail.%' OR kind LIKE 'posts.%' OR kind LIKE 'subscriptions.%')
	AND state IN ('available', 'pending', 'retryable', 'running', 'scheduled')`

// WaitMailSent waits up to 5s until the app has sent all the mail it
// queued, so that what tommy holds is final: a count or an absence checked
// after it holds. It and QueuedMails are the only places e2e knows the mail
// goes through a queue (River's jobs); tests
// assert on delivered mail.
func (a *App) WaitMailSent(t testing.TB) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)

	for {
		var unsent int
		if err := a.DB.QueryRow(unsentMailSQL).Scan(&unsent); err != nil {
			t.Fatalf("e2e: counting unsent mail: %v", err)
		}

		if unsent == 0 {
			return
		}

		if time.Now().After(deadline) {
			t.Fatalf("e2e: %d mails still unsent after 5s", unsent)
		}

		time.Sleep(100 * time.Millisecond)
	}
}

// QueuedMails is how many mails (and post fan-outs) the app has queued in all, sent or not; see
// WaitMailSent.
func (a *App) QueuedMails(t testing.TB) int {
	t.Helper()

	var n int
	if err := a.DB.QueryRow(`SELECT count(*) FROM river_job WHERE kind LIKE 'mail.%' OR kind LIKE 'posts.%' OR kind LIKE 'subscriptions.%'`).Scan(&n); err != nil {
		t.Fatalf("e2e: counting queued mail: %v", err)
	}

	return n
}

// IssueLoginCode gives the newest open login attempt of email a fresh code
// without mailing it, the way the operator's command line does; it fails the
// test when email has no open attempt, so post it to /form/login first.
func (a *App) IssueLoginCode(t testing.TB, email string) string {
	t.Helper()

	ctx := context.Background()
	svc := accounts.New(repo.New(a.DB), nil, accounts.WithCodeKey(SessionSalt))

	attempt, err := svc.LatestLoginAttempt(ctx, email)
	if err != nil {
		t.Fatalf("e2e: no login attempt for %s: %v", email, err)
	}

	code, err := svc.IssueLoginCode(ctx, attempt)
	if err != nil {
		t.Fatalf("e2e: no login code for %s: %v", email, err)
	}

	return code
}

// Mails waits for the app to send its mail and returns what was delivered to
// the address to that match accepts (nil accepts any), newest first; it
// fails the test if there is none. Every app shares one tommy, which is
// never cleared, so match picks this test's mail when to is shared, such as
// AdminAddress, or empty (any recipient).
func (a *App) Mails(t testing.TB, to string, match func(tommy.Mail) bool) []tommy.Mail {
	t.Helper()
	a.WaitMailSent(t)

	return a.tommy.Mails(t, to, match)
}

// NoMails waits for the app to send its mail and fails the test if any of it
// went to the address to and match accepts.
func (a *App) NoMails(t testing.TB, to string, match func(tommy.Mail) bool) {
	t.Helper()
	a.WaitMailSent(t)
	a.tommy.NoMails(t, to, match)
}

// SentMails waits for the app to send its mail and returns what was
// delivered to the address to that match accepts, possibly nothing.
func (a *App) SentMails(t testing.TB, to string, match func(tommy.Mail) bool) []tommy.Mail {
	t.Helper()
	a.WaitMailSent(t)

	return a.tommy.ListMails(t, to, match)
}

// S3Object returns the user media object stored under key; it fails the test
// if there is none.
func (a *App) S3Object(t testing.TB, key string) tommy.ObjectInfo {
	t.Helper()
	return a.tommy.S3Object(t, key)
}

// S3Objects lists the user media objects whose keys start with prefix.
func (a *App) S3Objects(t testing.TB, prefix string) []tommy.ObjectInfo {
	t.Helper()
	return a.tommy.S3Objects(t, prefix)
}

// ResizedVariant waits for the caching media server to store the class
// variant of the upload fname, under class/fname, and returns it. The server
// stores it in the background after serving /user-media/<fname>/<class>.
func (a *App) ResizedVariant(t testing.TB, fname, class string) tommy.ObjectInfo {
	t.Helper()
	return a.tommy.WaitS3Object(t, class+"/"+fname)
}

// Option configures Start.
type Option func(*config)

type config struct {
	env        map[string]string
	realAssets bool
	wiremock   bool
}

// WithEnv sets an extra environment variable for the binary.
func WithEnv(key, value string) Option {
	return func(c *config) { c.env[key] = value }
}

// WithRealAssets serves the frontend build in cmd/web/dist instead of the
// stub assets, for tests that run the page's JavaScript and styles in a
// browser. The build must exist: `make test-ui` runs `npm run production` first.
func WithRealAssets() Option {
	return func(c *config) { c.realAssets = true }
}

// WireMockAnthropicKey is the Anthropic API key WithWireMock gives the binary;
// stubs for /anthropic match it in the x-api-key header.
const WireMockAnthropicKey = "wiremock-anthropic-key"

// WithWireMock starts the shared WireMock container (pkg/testutil/wiremock)
// and points the binary's third-party APIs at it: proofreading calls
// <container URL>/anthropic with the key WireMockAnthropicKey, which turns
// the feature on. The stubs under that prefix are the ones registered with
// wiremock.Register.
func WithWireMock() Option {
	return func(c *config) {
		c.wiremock = true
	}
}

// resolve turns the options that need a container into environment.
func (c *config) resolve(t testing.TB) {
	t.Helper()

	if c.wiremock {
		c.env["PROOFREAD_ANTHROPIC_ENDPOINT"] = wiremock.Shared(t).URL("anthropic")
		c.env["PROOFREAD_ANTHROPIC_KEY"] = WireMockAnthropicKey
	}
}

// Start runs the web binary against a fresh database and returns once it
// serves GET / with 200. The process is stopped when the test ends, and its
// output is logged if the test failed.
func Start(t testing.TB, opts ...Option) *App {
	t.Helper()

	if binPath == "" {
		if testing.Short() {
			t.Skip("e2e: skipped in -short mode")
		}

		t.Fatal("e2e: the web binary was not built; call e2e.Main from TestMain")
	}

	if err := trackSourcesOnce(); err != nil {
		t.Fatalf("e2e: %v", err)
	}

	cfg := config{env: map[string]string{}}
	for _, o := range opts {
		o(&cfg)
	}

	cfg.resolve(t)

	db := testdb.New(t)
	work := workDir(t, cfg.realAssets)
	// freePort releases the port before the binary binds it, so another
	// process can take it in between; the binary then exits at startup, and
	// Start tries again on a new port.
	for attempt := 1; ; attempt++ {
		url, err := startBinary(t, work, db.URL, cfg.env)
		if err == nil {
			return &App{URL: url, DB: db.DB, tommy: tommy.Shared(t)}
		}

		if !errors.Is(err, errPortTaken) || attempt == 3 {
			t.Fatalf("e2e: %v", err)
		}
	}
}

// errPortTaken: the binary exited at startup because its port was in use.
var errPortTaken = errors.New("the port was taken before the web binary bound it")

// startBinary starts the web binary on a free port and waits until it serves
// GET /. It returns the binary's root URL.
func startBinary(t testing.TB, work, dbURL string, extraEnv map[string]string) (string, error) {
	t.Helper()

	port := freePort(t)
	url := fmt.Sprintf("http://127.0.0.1:%d", port)

	tm := tommy.Shared(t)

	// The binary is configured only through the environment variables of
	// `web serve --help`, as in production; development values where
	// production defaults don't fit plain-HTTP localhost.
	env := map[string]string{
		"PORT":               fmt.Sprint(port),
		"DATABASE_URL":       dbURL,
		"SESSION_SALT":       SessionSalt,
		"SITE_ROOT":          url,
		"GIN_MODE":           "release",
		"SENDER_ADDRESS":     "pcom@pcom.test",
		"ADMIN_ADDRESS":      AdminAddress,
		"MJ_APIKEY_PUBLIC":   "test",
		"MJ_APIKEY_PRIVATE":  "test",
		"MJ_API_BASE":        tm.MailjetURL,
		"JOBS_POLL_INTERVAL": "100ms",
		"EMAIL_MX_TIMEOUT":   "0", // no DNS: test domains don't resolve

		// the feeds tests subscribe to are served on 127.0.0.1
		"RSS_ALLOW_PRIVATE_ADDRESSES": "true",

		// A challenge a test solves in microseconds, and a form it may submit
		// at once (zero would keep the default, so one nanosecond).
		"SUBSCRIBE_POW_DIFFICULTY": strconv.Itoa(SubscribePowDifficulty),
		"SUBSCRIBE_MIN_FILL_TIME":  "1ns",

		"SECURE_COOKIES":    "false",
		"HSTS":              "false",
		"STATIC_CACHE":      "false",
		"MEDIA_PERMA_CACHE": "false",
		"SHOW_ERRORS":       "true",
		"REPORT_PANICS":     "false",
		"LOG_LEVEL":         "debug",

		"USER_MEDIA_ENDPOINT":   tm.S3URL,
		"USER_MEDIA_BUCKET":     tommy.Bucket,
		"USER_MEDIA_REGION":     "us-east-1",
		"USER_MEDIA_KEY":        "test",
		"USER_MEDIA_SECRET":     "test",
		"USER_MEDIA_PATH_STYLE": "true",
	}
	if dir := coverDir(); dir != "" {
		env["GOCOVERDIR"] = dir
	}
	maps.Copy(env, extraEnv)

	cmd := exec.Command(binPath, "serve")
	cmd.Dir = work
	cmd.Env = processEnv(env)

	out := &syncBuffer{}
	cmd.Stdout = out
	cmd.Stderr = out

	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("starting the web binary: %w", err)
	}

	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()

	if err := waitReady(url, exited, out); err != nil {
		stop(cmd, exited)
		return "", err
	}

	t.Cleanup(func() {
		stop(cmd, exited)

		if t.Failed() {
			t.Logf("e2e: web binary output:\n%s", out.String())
		}
	})

	return url, nil
}

// coverDir is where the binary writes coverage data: the test's own
// -test.gocoverdir under `go test -cover` (which is what `make cover`
// passes), or else GOCOVERDIR from the environment.
func coverDir() string {
	if f := flag.Lookup("test.gocoverdir"); f != nil && f.Value.String() != "" {
		return f.Value.String()
	}

	return os.Getenv("GOCOVERDIR")
}

// processEnv is the test's environment with the given overrides.
func processEnv(overrides map[string]string) []string {
	var env []string

	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if _, ok := overrides[key]; ok {
			continue
		}

		env = append(env, kv)
	}

	for k, v := range overrides {
		env = append(env, k+"="+v)
	}

	return env
}

// workDir makes the binary's working directory: templates and articles
// through a `client` symlink, and either the real `dist` through a symlink or
// a stub `dist` whose manifest names every asset the templates ask for,
// because static_asset panics on unknown keys.
func workDir(t testing.TB, realAssets bool) string {
	t.Helper()

	work := t.TempDir()

	if err := os.Symlink(filepath.Join(repoRoot, "cmd", "web", "client"), filepath.Join(work, "client")); err != nil {
		t.Fatal(err)
	}

	if realAssets {
		dist := filepath.Join(repoRoot, "cmd", "web", "dist")
		if _, err := os.Stat(filepath.Join(dist, "manifest.json")); err != nil {
			t.Fatalf("e2e: no frontend build in %s; run `npm run production` in cmd/web (make test-ui does): %v", dist, err)
		}

		if err := os.Symlink(dist, filepath.Join(work, "dist")); err != nil {
			t.Fatal(err)
		}

		return work
	}

	keys, err := templateAssets(filepath.Join(repoRoot, "cmd", "web", "client", "html"))
	if err != nil {
		t.Fatal(err)
	}

	// Assets the Go code asks for rather than a template: the
	// /user-media/favicon.ico redirect, the icons of /site.webmanifest and the
	// notes service worker.
	keys = append(keys, "static/favicon.ico", "static/android-chrome-192x192.png", "static/android-chrome-512x512.png", "notes_sw.js")

	manifest := map[string]string{}

	for _, key := range keys {
		manifest[key] = key

		path := filepath.Join(work, "dist", filepath.FromSlash(key))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte("/* e2e stub */\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(work, "dist", "manifest.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}

	return work
}

var staticAssetRE = regexp.MustCompile(`static_asset\s+"([^"]+)"`)

// templateAssets returns every key passed to static_asset in the templates.
func templateAssets(dir string) ([]string, error) {
	seen := map[string]bool{}
	var keys []string

	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".html") {
			return err
		}

		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		for _, m := range staticAssetRE.FindAllStringSubmatch(string(data), -1) {
			if !seen[m[1]] {
				seen[m[1]] = true
				keys = append(keys, m[1])
			}
		}

		return nil
	})

	if err == nil && len(keys) == 0 {
		err = errors.New("no static_asset keys found in the templates")
	}

	return keys, err
}

func freePort(t testing.TB) int {
	t.Helper()

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()

	return l.Addr().(*net.TCPAddr).Port
}

func waitReady(url string, exited <-chan struct{}, out *syncBuffer) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	for {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url+"/", nil)
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}

		select {
		case <-exited:
			if strings.Contains(out.String(), "address already in use") {
				return errPortTaken
			}

			return fmt.Errorf("the web binary exited during startup:\n%s", out.String())
		case <-ctx.Done():
			return fmt.Errorf("the web binary did not serve GET / with 200 within 30s (last error: %w):\n%s", err, out.String())
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// stop sends SIGTERM, so a coverage build writes its data, and kills the
// process if it hasn't exited after a few seconds.
func stop(cmd *exec.Cmd, exited <-chan struct{}) {
	_ = cmd.Process.Signal(syscall.SIGTERM)

	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		<-exited
	}
}

// syncBuffer collects the process output, written from exec's copying
// goroutines and read by the test.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
