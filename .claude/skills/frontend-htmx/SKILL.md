---
name: frontend-htmx
description: Conventions for pcom's frontend - Go HTML templates, htmx (hx-boost, json-enc, response headers), Stimulus controllers including the generic action controller, CSRF, the design system (tokens, components, dark mode), the renderHumanTime helper, and checking a change with the browser test suite (make test-ui). Use before changing or adding anything under cmd/web/client/ (html, js, scss) or a handler that returns htmx responses.
---

# Frontend (templates, JS, styles)

## Frontend Architecture

### Technology Stack
- **htmx** - AJAX requests and page transitions
- **Stimulus.js** - JavaScript controllers
- **Go Templates** - Server-side HTML rendering
- **SCSS design system** - pcom's own tokens and components (no CSS framework; see "Design system")
- **Build** - `cmd/web/build.js`: esbuild bundles, Sass compiles the styles, `dist/manifest.json` maps asset
  names to hashed files (`npm run build`, `production` or `watch` in `cmd/web`). Every
  `client/js/controllers/<name>_controller.js` is registered as `<name>` (`_` becomes `-`) without an import
  list to edit. `npm run lint` is oxlint (`.oxlintrc.json`); CI fails on any warning.

### htmx Configuration
Located in `cmd/web/client/js/index.js`:
- `htmx.config.includeIndicatorStyles = false` - CSP compliance
- `htmx.config.allowScriptTags = false` - Security and Turbo-like behavior
- `hx-boost="true"` on `<body>` enables smooth page transitions
  - Boost hides broken fragment endpoints: a link with its own `hx-target`/`hx-swap` is fetched in place
    even without `hx-get`, and a full-page response pasted into a list still "shows" the new items. A
    "load more" or partial-swap browser test must assert the page structure isn't duplicated (one navbar,
    one heading) and that earlier content stays; prove it by making the handler return the full page.
- `hx-ext="head-support"` auto-merges `<head>` elements during navigation
- `json-enc` extension for JSON payloads (sets `Content-Type: application/json`, stringifies parameters)

### Bundle size
`TestFirstVisitWeight` (`e2e/browser/weight_test.go`) caps the gzipped JS every first visit loads. A
controller that only one page needs and that is large (the editor's grammar panel and Notes tab, the notes
page) is a small stub in
`controllers/` whose `connect()` does `await import("../<area>/<file>.js")`, so the rest is a separate chunk
fetched only where the controller appears. `main.js` is an ES module (`type="module"` in `footer.html`), so
its chunks load relative to it, from `/static` or `STATIC_CDN` alike. Raising the budget instead needs the owner's reason.

A page that must open fast on a phone loads its own build entry instead of `main.js`: the notes capture
page (`/controls/notes/new`) ends with `footer--chrome.html` and `capture.js` (Stimulus, its controller and
the header's menu toggle), has its own row in `TestFirstVisitWeight`, and has neither htmx nor the action
controller, so its controller makes its own requests. A boosted link to such a page gets `HX-Redirect` so the
page loads whole.

A service worker is a build entry too (`notes_sw` for `client/js/notes/sw.js`), so it shares modules with
its page (`client/js/notes/store.js`, the IndexedDB queue) instead of copying them. The app serves it from its
scope, `/controls/notes/sw.js`, reading the built file from `dist` through the asset manifest: a worker's
script must be same-origin, so it can't come from `/static` or the CDN.

### Template Structure
- Each page includes `{{ template "header.html" . }}` (contains `<html>`, `<head>`, `<body>`, nav)
- Each page includes `{{ template "footer.html" . }}` (closing tags, scripts)
- **What a viewer may do is a capability, never a template condition.** Show a control with
  `{{ if .Capabilities.CanX }}` from the view type (`postops.PostCapabilities`,
  `postops.CommentCapabilities`, ...). Don't compare ids (`eq $.User.DBUser.ID .UserID`) or combine
  permissions in the template: add a field computed in Go, next to the rule the service enforces, with a
  unit test. A control and the form it opens use the same capability.
- **Every internal URL comes from `{{ link "<name>" args… }}`** (`pkg/links/link.go`), hx-* and Stimulus URL
  values included: "Internal URLs come from the link helper" in `docs/architecture.md`.
- **Static files get a content hash.** `cmd/web/build.js` copies `client/static/*` to `static/<name>.<hash>.<ext>`
  (possibly on `STATIC_CDN`), so a template names them only through `{{ static_asset "static/<name>" }}`;
  a literal `/static/...` path is a 404. A file that needs a fixed URL on the app's origin is served by a
  route instead: the web app manifest is `pkg/web/app/site.webmanifest`, served at `/site.webmanifest`
  with its icons' `src` turned into asset URLs. An asset that only Go code asks for goes into the e2e
  harness's stub list (`workDir` in `e2e/harness.go`), since `static_asset` panics on an unknown name.

### CSRF Protection
- Token passed via `hx-headers='{"X-CSRFToken": "{{ .User.CSRFToken }}"}'` on `<body>` tag
- **Two POSTs take no token.** `POST /subscriptions/:manage_token/unsubscribe/:subscription_id` is the
  one-click unsubscribe of a mail client, authorized by the token in its URL (in `excludedRoutes` of
  `e2e/guards_test.go`). `POST /controls/notes/share` is the share target of the installed app, because the
  phone posts the share sheet's form and can't add a token. Its safety rests on two things together: the
  session cookie is `SameSite=Lax`, so a cross-site POST arrives without a session and lands on the login
  page (without saving a session, so the user stays logged in); and the capture page's service worker (`client/js/notes/sw.js`), which sees the share first,
  sends it on to the server and queues it (to upload later with the session's token) only when the network
  fails, within the server's caps. A worker that queued every share would turn a forged one into a note;
  `TestNotesShare_CrossSiteCreatesNothing` guards this. The route creates only a note of the session's own
  user and reads nothing back to the sender. It is mounted on `controls` (no `csrfCheck`) and listed in
  `csrfExempt` in `e2e/guards_test.go`, which `TestGuards_CSRFRequired` skips. A new exemption needs the
  same argument, written down next to the route.

### Action Controller Pattern
**Location**: `cmd/web/client/js/controllers/action_controller.js`

Generic controller for server actions with confirmation dialogs:
- **Values**: `action`, `prompt`, `promptField`, `skipReload`
- **Behavior**: Calls `/controls/action/{action}` via `runAction()` with JSON payload
- **`connect()`**: Automatically adds `json-enc` extension to element
- **`skipReload`**: When `true`, skips page reload on success (allows htmx response headers to control behavior)

**runAction Implementation** (`cmd/web/client/js/lib.js`):
- Uses `htmx.ajax()` instead of `fetch()` to enable htmx response header interpretation
- Reads `hx-target` and `hx-swap` attributes from element
- Constructs URL as `/controls/action/{name}` and payload from element dataset
- Merges CSRF headers from `<body hx-headers>`
- Returns promise that resolves on success or rejects with error

**Usage Pattern**:
```html
<div id="item-{{ .ID }}">
  <button data-controller="action"
          data-action="action#run"
          data-action-action-value="delete_item"
          data-action-prompt-value="Confirm?"
          data-action-skip-reload-value="true"
          data-id="{{ .ID }}"
          hx-target="#item-{{ .ID }}"
          hx-swap="delete">Delete</button>
</div>
```

Server can control behavior via htmx response headers (`HX-Reswap`, `HX-Redirect`, etc.)

## Checking a frontend change

The browser suite (`e2e/browser`; `docs/testing.md` has the "Browser tests" section with a worked example)
runs the real app with freshly built assets in Chromium. It fails on console errors, uncaught exceptions,
CSP violations and failed or 404/5xx requests on every page, so an inline script or a style without the
nonce shows up without a dedicated test. A test that provokes an error on purpose exempts it with
`browser.Allow`.

- `make test-ui RUN='<TestName>'` while iterating; `HEADED=1 SLOWMO=250` to watch it run. The target runs
  `npm run production` first. Run the whole suite once before committing.
- On a failure, the report prints a trace and a screenshot path. `make ui-trace F=<path>` opens the trace
  (DOM snapshot per step, network, console). Look at the screenshot before reading any HTML.
- A change to a controller, a template's interactive parts or an htmx attribute comes with a browser test in
  the matching `e2e/browser/<area>_test.go`. Assert what the user sees and the DB state, never htmx
  internals (events, `hx-*` attributes, request headers), so the test survives an htmx upgrade and catches
  one that breaks the page. Only server rules that don't need the page's JavaScript (access control,
  guards, API, RSS, headers) belong in the cheaper `e2e/` HTTP tests, which don't imitate htmx.
- Locate by role, label and text (`page.GetByRole("button", …{Name: "Publish"})`). Where that's ambiguous,
  add a `data-testid` to the template.
- Wait with auto-waiting locator assertions, never sleeps. After an htmx action, assert on the swapped
  element, not on the network.
- The post form autosaves on `change delay:2s, keyup delay:2s` and sends the form as it is when the delay
  ends, so typing followed by a click within two seconds saves the click's result too. A test proving that
  an action saves waits for the save of the typing before it (the saved body in the DB, or
  `page.ExpectResponse`), or the keyup's save makes it pass without the action's trigger.
- The autosave of a new post writes the author's scratch pad (`post_scratches`, one row per user and prompt)
  instead of creating a post, so no `posts` row appears. A test waits for that save by the pad's `revision` in the
  DB (`padOf` in `e2e/browser/writing_test.go`), not by a post.
- `hx-include` must name an element present on every page that renders the trigger: a selector that matches
  nothing makes htmx log a console error, and the browser suite fails every test on that page. Keep the field in
  the form that sends it, not in a fragment that arrives later.
- View state a reader may reload or link to (which tab of a page is open) lives in the address (`#notes`, a query
  parameter), not in `localStorage`. Change it with `history.replaceState` so tab clicks don't fill the back
  button.
- An uploaded image's address carries its size class: `/user-media/<fname>/thumb` or `/full`. The bare
  `/user-media/<fname>` answers 404; the markdown renderer adds the class for post images, a template has to
  add it itself.
- The preview link opens the saved post, so it doesn't follow its href directly: `postform#preview` fires
  the form's `postform:save` trigger at once and opens the preview when that save is back.

Handlers behind htmx endpoints are thin (see the layering note in `AGENTS.md`): they call a service and set
the response headers. Don't put queries into a handler to feed a template.

## Design system

Source is `cmd/web/client/scss/`; `index.scss` imports the partials. There is no Bootstrap and no icon font.

- **Tokens** live in `_tokens.scss`: colors, spacing, shape and type. A new rule reads a token, never a literal
  color. Light (paper) is the default; the warm dark theme redefines the same tokens under
  `prefers-color-scheme: dark` and under `data-theme="dark"`. Dark mode is only a token override, so a rule
  that uses tokens needs no dark variant.
- **Type**: Golos Text, self-hosted (`@fontsource/golos-text`), weights 400 (text), 600 (labels, buttons) and
  800 (titles) only, Latin and Cyrillic subsets only. Navigation and actions use the system monospace stack.
  Don't add a weight or a subset: the `@font-face` list in `_tokens.scss` and the `rel="preload"` links in
  `header.html` (400 and 800, Latin and Cyrillic) change together.
- **Components** are in `_components.scss`: `.btn` with `.btn-primary`, `.btn-secondary`, `.btn-danger`;
  `.field`; `.meta`; `.acts`; `.item`; `.box`; `.status`; `.nav`; `.toast`; the editor toolbar. Reuse them
  before adding a rule.
- **Item actions**: items (posts, comments, feed items) are not boxed. One `.acts` row of text actions sits
  under each item (comments, reply, edit, share, delete); don't add buttons elsewhere on an item.
- **Form results**: a form saves in place. Its result (`Saved` / `Not saved`) shows in a `.status` next to
  the form's button and field errors show under the field. A form result is never a toast; a toast is only
  for an action without a form. The form behind it is a `pkg/forms` type run by `DefaultHandler`, and its
  template reads that form's data (`.Input`, `.Errors.<field>`, `.FormError`); see "Forms" in
  `docs/architecture.md`. The note editor saves on every pause in typing, so its
  form targets only its `.status`, errors included, and the field being typed in is never swapped. The post
  editor autosaves too, but only its successful draft save is retargeted to the status; a refused save
  swaps the whole form.
- **Autofill off on written text**: a form whose fields hold text the user writes or the server's saved
  text (a post, a note, a comment, a note capture, custom CSS) has `autocomplete="off"` on the `<form>`.
  Firefox and Safari refill fields on a reload, and a refilled stale text is autosaved or sent again over
  the server's. A field where the browser's memory helps (email, login code, a recipient picked from a
  list) keeps its own `autocomplete` value.
- **Area styles** live in their own partial: `_posts`, `_settings`, `_editor`, `_auth`, `_controls`,
  `_syntax`. Shared pieces go to `_components.scss`, element defaults to `_base.scss`.
- **User style hooks**: the `us-*` classes in templates are the contract for users' own CSS (listed in
  `docs/guide/settings.md`). Keep them on their elements; other classes may change freely.
- **Guards**: `TestTemplatesAndControllersUseNoBootstrapClasses` and `TestTemplatesKeepUserStyleHooks`
  (`pkg/web/app`) and `TestFirstVisitWeight` (`e2e/browser`: per page CSS 25 KB, fonts 70 KB, JS 50 KB
  gzipped, on the production build that `make test-ui` makes).

## Date/Time Rendering

Use `renderHumanTime` template helper to display timestamps with relative time and full timestamp on hover:

```html
{{ renderHumanTime .CreatedAt $.User.DBUser }}
```

**Output**: `<span title="Mon, 15 Jan 2024 12:30">5 minutes ago</span>`

- First argument: `time.Time` value to display
- Second argument: `*core.User` for timezone localization (can be nil for UTC)
- Implementation: `pkg/util/date`

Post, comment and feed-item dates use `renderDate` (same arguments) instead: a `<time>` whose text is the
calendar date (`15 Jan`, `15 Jan 2024` for an earlier year) in the user's timezone, and relative text only
within `date.RecentWindow`. The tooltip holds the full timestamp with timezone and the relative time. Use
`renderHumanTime` for operational times (last fetched, last used, next fetch).
