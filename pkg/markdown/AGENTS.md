# Markdown rendering

Read this before changing `pkg/markdown/` or the `markdown_*` template functions.

## Architecture
- **Library**: goldmark (extensible markdown parser)
- **Location**: `pkg/markdown/`
- **Entry point**: `ToEnrichedTemplate()` in `pkg/markdown/html.go`

## View Types
Defined in `pkg/types/types.go`:
- `ViewFeed` - RSS feed items (links open in new tab)
- `ViewSinglePost` - Individual post view
- `ViewEditPreview` - Post editor preview
- `ViewComment` - Comment rendering
- `ViewProfile` - "About" text of a profile (own case, same behavior as comments)
- `ViewArticle` - Article view
- `ViewEmail` - Email notifications
- `ViewRSS` - RSS feed output

## Template Functions
Defined in `pkg/web/app/funcmap.go`:
- `markdown_feed` - Renders feed items with `ViewFeed`
- `markdown_single_post` - Renders posts with `ViewSinglePost`
- `markdown_edit_preview` - Renders editor preview with `ViewEditPreview`
- `markdown_comment` - Renders comments with `ViewComment`
- `markdown_profile` - Renders the profile "About" text with `ViewProfile`
- `markdown_article` - Renders articles with `ViewArticle`

## Custom Renderers
Located in `pkg/markdown/mdext/`:
- **linkrenderer** - Custom link renderer, adds `target="_blank" rel="noopener noreferrer"` for `ViewFeed`
- **lazyload** - Lazy loading for images
- **blocktags** - Custom block tags (gallery, etc.)
- **figure** - An image alone on its line becomes `<figure>` with the following lines of its paragraph as
  `<figcaption>`; inside `{gallery}` every image is a figure and everything up to the next image is its
  caption, which the gallery controller turns into slides. Only in the views that have block tags; mail and
  RSS get the elements without classes, because mail.css styles elements and drops unknown classes.
  `markdown.StandaloneImages` lists the images this rule makes figures of (`figure.ImageLines`), with their
  source and byte range; a note's photos are those images, so find them with it, never by matching lines
- **headershift** - Shifts header levels (h1→h2, etc.)
- **videoembed** - Embeds videos from URLs
- **handle** - Renders @username mentions
- **footnote** - goldmark's footnotes (`[^label]`, `[^label]: note`), in the views that have block tags. A
  transformer after goldmark's renumbers the notes by their first visible reference, leaves out notes whose
  references are all in text the view drops (a cut in the feed; a cut or a spoiler in mail and RSS) and marks
  `hidden` the notes referenced only from a spoiler the reader opens (`spoiler_controller.js` shows them).
  Ids are prefixed with a hash of the source, so several posts on one page don't share them. The popover is
  `footnote_controller.js` on `<body>`; the editor's footnote button is in `mdeditor_controller.js`
- **strikethrough** - `~~text~~` becomes `<del>text</del>` in every view. Only double tildes: goldmark's own
  `extension.Strikethrough` also strikes single tildes, which hits prose like "~5 to ~10 minutes"

## Extensions
Configured in `NewParser()`:
- **Linkify** - Auto-converts URLs to links (custom regex excludes closing braces)
- **Raw HTML** - Not rendered (goldmark's default, no `html.WithUnsafe()`): tags like `<s>` or `<del>` are dropped
- **Syntax highlighting** - Only for feed, single post, and edit preview views
- Custom node renderers registered via `util.Prioritized()` with priority 500

## Adding Custom Renderers
1. Create renderer in `pkg/markdown/mdext/<name>/`
2. Implement `renderer.NodeRenderer` interface with `RegisterFuncs()`
3. Register in `NewParser()` via `nodeRenderers` slice
4. Conditionally add based on view type if needed
