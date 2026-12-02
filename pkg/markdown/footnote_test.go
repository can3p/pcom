package markdown

import (
	"regexp"
	"testing"

	"github.com/can3p/pcom/pkg/types"
	"github.com/stretchr/testify/require"
)

var footnoteIDPrefix = regexp.MustCompile(`p[0-9a-f]{8}-`)

// renderFootnotes renders src without the id prefix, which only depends on the source.
func renderFootnotes(t *testing.T, src string, view types.HTMLView) string {
	t.Helper()

	return footnoteIDPrefix.ReplaceAllString(renderFigures(t, src, view), "")
}

func ref(n int) string {
	return refAt(n, "")
}

func refAt(n int, idx string) string {
	s := itoa(n)
	return `<sup id="fnref` + idx + `:` + s + `"><a href="#fn:` + s + `" class="footnote-ref" role="doc-noteref">` + s + `</a></sup>`
}

func back(n int, idx string) string {
	s := itoa(n)
	return `&#160;<a href="#fnref` + idx + `:` + s + `" class="footnote-backref" role="doc-backlink">&#x21a9;&#xfe0e;</a>`
}

func itoa(n int) string {
	return string(rune('0' + n))
}

func TestFootnotes(t *testing.T) {
	t.Parallel()

	const list = `<div class="footnotes" role="doc-endnotes"><hr><ol>`
	const listEnd = `</ol></div>`

	examples := []struct {
		name string
		view types.HTMLView
		in   string
		out  string
	}{
		{
			name: "numbers and words mix, numbered by first use",
			view: types.ViewSinglePost,
			in:   "A[^why] b[^1].\n\n[^1]: One.\n[^why]: Because **bold** and [a link](https://x.org).\n",
			out: `<p>A` + ref(1) + ` b` + ref(2) + `.</p>` + list +
				`<li id="fn:1"><p>Because <strong>bold</strong> and <a href="https://x.org">a link</a>.` + back(1, "") + `</p></li>` +
				`<li id="fn:2"><p>One.` + back(2, "") + `</p></li>` + listEnd,
		},
		{
			name: "a note referenced twice gets a back link per reference",
			view: types.ViewSinglePost,
			in:   "A[^a] b[^a].\n\n[^a]: Note.\n",
			out: `<p>A` + ref(1) + ` b` + refAt(1, "1") + `.</p>` + list +
				`<li id="fn:1"><p>Note.` + back(1, "") + back(1, "1") + `</p></li>` + listEnd,
		},
		{
			name: "an unused definition is not listed",
			view: types.ViewSinglePost,
			in:   "Plain.\n\n[^a]: Never referenced.\n",
			out:  `<p>Plain.</p>`,
		},
		{
			name: "feed leaves out the notes of the cut and closes the numbers up",
			view: types.ViewFeed,
			in:   "A[^a].\n\n{cut}\nB[^b].\n{/cut}\n\nC[^c].\n\n[^a]: Na.\n[^b]: Nb.\n[^c]: Nc.\n",
			out: `<p>A` + ref(1) + `.</p><div class="post-cut-link"><a href="/single_post_special">See more</a></div>` +
				`<p>C` + ref(2) + `.</p>` + list +
				`<li id="fn:1"><p>Na.` + back(1, "") + `</p></li>` +
				`<li id="fn:2"><p>Nc.` + back(2, "") + `</p></li>` + listEnd,
		},
		{
			name: "feed keeps a note referenced both before and after the cut",
			view: types.ViewFeed,
			in:   "A[^a].\n\n{cut}\nB[^a].\n{/cut}\n\n[^a]: Na.\n",
			out: `<p>A` + ref(1) + `.</p><div class="post-cut-link"><a href="/single_post_special">See more</a></div>` + list +
				`<li id="fn:1"><p>Na.` + back(1, "") + `</p></li>` + listEnd,
		},
		{
			name: "feed without visible references has no list",
			view: types.ViewFeed,
			in:   "A.\n\n{cut}\nB[^b].\n{/cut}\n\n[^b]: Nb.\n",
			out:  `<p>A.</p><div class="post-cut-link"><a href="/single_post_special">See more</a></div>`,
		},
		{
			name: "the post page shows the notes of the cut",
			view: types.ViewSinglePost,
			in:   "A[^a].\n\n{cut}\nB[^b].\n{/cut}\n\n[^a]: Na.\n[^b]: Nb.\n",
			out: `<p>A` + ref(1) + `.</p><p>B` + ref(2) + `.</p>` + list +
				`<li id="fn:1"><p>Na.` + back(1, "") + `</p></li>` +
				`<li id="fn:2"><p>Nb.` + back(2, "") + `</p></li>` + listEnd,
		},
		{
			name: "a note only in a spoiler is hidden until the spoiler opens",
			view: types.ViewSinglePost,
			in:   "A[^a].\n\n{spoiler}\nB[^b].\n{/spoiler}\n\nC[^c].\n\n[^a]: Na.\n[^b]: Nb.\n[^c]: Nc.\n",
			out: `<p>A` + ref(1) + `.</p>` +
				`<div class="block-container-spoiler" data-controller="spoiler">` +
				`<button type="button" class="block-container-spoiler-summary" aria-expanded="false">Open Spoiler</button>` +
				`<div class="block-container-spoiler-content"><p>B` + ref(2) + `.</p></div></div>` +
				`<p>C` + ref(3) + `.</p>` + list +
				`<li id="fn:1"><p>Na.` + back(1, "") + `</p></li>` +
				`<li id="fn:2" hidden="hidden"><p>Nb.` + back(2, "") + `</p></li>` +
				`<li id="fn:3"><p>Nc.` + back(3, "") + `</p></li>` + listEnd,
		},
		{
			name: "a list of spoiler notes only is hidden as well",
			view: types.ViewFeed,
			in:   "{spoiler}\nB[^b].\n{/spoiler}\n\n[^b]: Nb.\n",
			out: `<div class="block-container-spoiler" data-controller="spoiler">` +
				`<button type="button" class="block-container-spoiler-summary" aria-expanded="false">Open Spoiler</button>` +
				`<div class="block-container-spoiler-content"><p>B` + ref(1) + `.</p></div></div>` +
				`<div class="footnotes" role="doc-endnotes" hidden="hidden"><hr><ol>` +
				`<li id="fn:1" hidden="hidden"><p>Nb.` + back(1, "") + `</p></li>` + listEnd,
		},
		{
			name: "the edit preview shows spoiler notes",
			view: types.ViewEditPreview,
			in:   "{spoiler}\nB[^b].\n{/spoiler}\n\n[^b]: Nb.\n",
			out: `<div class="block-container-edit-preview-spoiler"><div class="block-container-edit-preview-spoiler-summary">Open Spoiler</div>` +
				`<div class="block-container-edit-preview-spoiler-content"><p>B` + ref(1) + `.</p></div></div>` + list +
				`<li id="fn:1"><p>Nb.` + back(1, "") + `</p></li>` + listEnd,
		},
		{
			name: "mail leaves out the notes of the cut and the spoiler",
			view: types.ViewEmail,
			in:   "A[^a].\n\n{spoiler}\nB[^b].\n{/spoiler}\n\n{cut}\nC[^c].\n{/cut}\n\nD[^d].\n\n[^a]: Na.\n[^b]: Nb.\n[^c]: Nc.\n[^d]: Nd.\n",
			out: `<p>A` + ref(1) + `.</p>` +
				`<p><a href="/single_post_special">Got to the post page to expand spoiler</a></p>` +
				`<p><a href="/single_post_special">Check the rest of the post</a></p>` +
				`<p>D` + ref(2) + `.</p>` + list +
				`<li id="fn:1"><p>Na.` + back(1, "") + `</p></li>` +
				`<li id="fn:2"><p>Nd.` + back(2, "") + `</p></li>` + listEnd,
		},
	}

	for _, ex := range examples {
		t.Run(ex.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, ex.out, renderFootnotes(t, ex.in, ex.view))
		})
	}
}

func TestFootnotes_NotInComments(t *testing.T) {
	t.Parallel()

	for _, view := range []types.HTMLView{types.ViewComment, types.ViewProfile, types.ViewArticle} {
		require.NotContains(t, renderFigures(t, "A[^a].\n\n[^a]: Na.\n", view), "footnote", view)
	}
}

func TestFootnotes_IDPrefixPerSource(t *testing.T) {
	t.Parallel()

	prefixes := func(src string) []string {
		return footnoteIDPrefix.FindAllString(renderFigures(t, src, types.ViewFeed), -1)
	}

	a := prefixes("A[^1].\n\n[^1]: Na.\n")
	b := prefixes("B[^1].\n\n[^1]: Nb.\n")

	// the reference, its link, the note and the back link
	require.Len(t, a, 4)
	require.Len(t, b, 4)

	for _, p := range a {
		require.Equal(t, a[0], p)
	}

	require.NotEqual(t, a[0], b[0])
	require.Equal(t, a, prefixes("A[^1].\n\n[^1]: Na.\n"))
}

func TestReplaceImageUrls_KeepsFootnotes(t *testing.T) {
	t.Parallel()

	src := "Hello[^1] world[^note] ![](a.png).\n\n[^1]: First *note* with ![](b.png).\n[^note]: Second."

	out, err := ReplaceImageUrls(src, func(in string) (bool, string) {
		return true, "new-" + in
	})
	require.NoError(t, err)
	require.Equal(t, "Hello[^1] world[^note] ![](new-a.png).\n\n[^1]: First *note* with ![](new-b.png).\n[^note]: Second.", out)
}
