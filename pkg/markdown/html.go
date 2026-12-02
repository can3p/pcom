package markdown

import (
	"bytes"
	"html/template"
	"regexp"

	"github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/can3p/pcom/pkg/markdown/mdext"
	"github.com/can3p/pcom/pkg/markdown/mdext/blocktags"
	"github.com/can3p/pcom/pkg/markdown/mdext/figure"
	"github.com/can3p/pcom/pkg/markdown/mdext/footnote"
	"github.com/can3p/pcom/pkg/markdown/mdext/headershift"
	"github.com/can3p/pcom/pkg/markdown/mdext/lazyload"
	"github.com/can3p/pcom/pkg/markdown/mdext/linkrenderer"
	"github.com/can3p/pcom/pkg/markdown/mdext/strikethrough"
	"github.com/can3p/pcom/pkg/markdown/mdext/videoembed"
	"github.com/can3p/pcom/pkg/types"
	"github.com/yuin/goldmark"
	highlighting "github.com/yuin/goldmark-highlighting/v2"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"
)

// Same thing as https://github.com/yuin/goldmark/blob/master/extension/linkify.go#L16
// but with closing brace excluded.
// Note: proper fix is probably something else
var urlRegexpNoClosingBrace = regexp.MustCompile(`^(?:http|https|ftp)://[-a-zA-Z0-9@:%._\+~#=]{1,256}\.[a-z]+(?::\d+)?(?:[/#?][-a-zA-Z0-9@:%_+.~#$!?&/=\(;,'">\^{}\[\]` + "`" + `]*)?`)

func NewParser(view types.HTMLView, mediaReplacer types.Replacer[string], link types.Link) goldmark.Markdown {
	extensions := []goldmark.Extender{
		extension.NewLinkify(
			extension.WithLinkifyAllowedProtocols([][]byte{
				[]byte("http:"),
				[]byte("https:"),
			}),
			extension.WithLinkifyURLRegexp(urlRegexpNoClosingBrace),
		),
		mdext.NewHandle(),
		videoembed.NewVideoEmbedExtender(view),
		headershift.NewHeaderShiftExtender(1),
		strikethrough.New(),
	}

	// Only add syntax highlighting for feed, single post and preview views
	if view == types.ViewFeed || view == types.ViewSinglePost || view == types.ViewEditPreview {
		extensions = append(extensions, highlighting.NewHighlighting(
			highlighting.WithStyle("github"),
			highlighting.WithFormatOptions(
				html.WithClasses(true),
			),
		))
	}

	blockParsers := util.PrioritizedSlice{}

	nodeRenderers := util.PrioritizedSlice{
		// we let gallery block do it's own business
		util.Prioritized(lazyload.NewImgLazyLoadRenderer(view, mediaReplacer, func(n ast.Node) bool {
			t, ok := n.(*blocktags.BlockTag)

			if !ok {
				return false
			}

			return t.BlockTagName == "gallery"
		}), 500),
		util.Prioritized(mdext.NewUserHandleRenderer(
			func(in []byte) (bool, []byte) {
				return true, []byte(link("user", string(in)))
			}), 500),
	}

	// Add custom link renderer for RSS feed view to open links in new tab
	if view == types.ViewFeed {
		nodeRenderers = append(nodeRenderers, util.Prioritized(linkrenderer.NewLinkRenderer(true), 500))
	}

	if view == types.ViewEditPreview || view == types.ViewFeed || view == types.ViewSinglePost || view == types.ViewEmail || view == types.ViewRSS {
		extensions = append(extensions, blocktags.NewBlockTagExtender(view, link), figure.New(view), footnote.New(view))
	}

	return goldmark.New(
		goldmark.WithExtensions(extensions...),
		goldmark.WithParserOptions(
			parser.WithBlockParsers(blockParsers...),
		),
		goldmark.WithRendererOptions(
			renderer.WithNodeRenderers(nodeRenderers...),
		),
	)
}

func ToEnrichedTemplate(s string, view types.HTMLView, mediaReplacer types.Replacer[string], link types.Link) template.HTML {
	text := Parse(s, view, mediaReplacer, link)

	var buf bytes.Buffer
	if err := text.Render(&buf); err != nil {
		panic(err)
	}

	// goldmark without html.WithUnsafe drops raw HTML from the source and
	// escapes the text it renders.
	return template.HTML(buf.String()) //nolint:gosec // see above
}
