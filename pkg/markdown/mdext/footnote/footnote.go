// Package footnote turns on footnotes ([^label] references and [^label]: definitions) and keeps the notes
// list in step with what a view shows.
//
// A label is only a name: notes are numbered in the order their first visible reference appears, so
// [^1] and [^why] mix freely and the author never renumbers. A note whose references all sit in text the
// view leaves out (a {cut} in the feed, a cut or a spoiler in mail and RSS) is not rendered, and the
// numbers close up. A note referenced only from a spoiler the reader has not opened yet is rendered with
// the hidden attribute (and its list too, when it holds only such notes); the spoiler controller shows
// them when the spoiler opens.
//
// Ids carry a prefix taken from a hash of the source, so several posts on one page don't share them.
package footnote

import (
	"fmt"
	"hash/fnv"

	"github.com/can3p/pcom/pkg/markdown/mdext/blocktags"
	"github.com/can3p/pcom/pkg/types"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	fnast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// prefixAttr is the document attribute that holds the id prefix for the footnotes of that document.
const prefixAttr = "footnote-id-prefix"

type extender struct {
	view types.HTMLView
}

// New returns the footnote extension for a view.
func New(view types.HTMLView) goldmark.Extender {
	return &extender{view: view}
}

func (e *extender) Extend(m goldmark.Markdown) {
	extension.NewFootnote(extension.WithFootnoteIDPrefixFunction(idPrefix)).Extend(m)
	// after goldmark's own footnote transformer (999), which builds the list
	m.Parser().AddOptions(parser.WithASTTransformers(util.Prioritized(&transformer{view: e.view}, 1000)))
}

func idPrefix(n ast.Node) []byte {
	if doc := n.OwnerDocument(); doc != nil {
		if v, ok := doc.AttributeString(prefixAttr); ok {
			if b, ok := v.([]byte); ok {
				return b
			}
		}
	}

	return nil
}

type visibility int

const (
	shown visibility = iota
	// in a spoiler the reader opens on the page
	inSpoiler
	// in text the view leaves out
	left
)

// blockVisibility says how the view shows the content of a block tag.
func blockVisibility(view types.HTMLView, tag string) visibility {
	switch tag {
	case "cut":
		if view == types.ViewFeed || view == types.ViewEmail || view == types.ViewRSS {
			return left
		}
	case "spoiler":
		if view == types.ViewEmail || view == types.ViewRSS {
			return left
		}

		// the edit preview shows a spoiler's content open
		if view == types.ViewFeed || view == types.ViewSinglePost {
			return inSpoiler
		}
	}

	return shown
}

type transformer struct {
	view types.HTMLView
}

func (t *transformer) Transform(doc *ast.Document, reader text.Reader, _ parser.Context) {
	var list *fnast.FootnoteList
	if last := doc.LastChild(); last != nil {
		list, _ = last.(*fnast.FootnoteList)
	}

	if list == nil {
		return
	}

	h := fnv.New32a()
	_, _ = h.Write(reader.Source())
	doc.SetAttributeString(prefixAttr, fmt.Appendf(nil, "p%08x-", h.Sum32()))

	type ref struct {
		link *fnast.FootnoteLink
		vis  visibility
	}

	var refs []ref

	var walk func(n ast.Node, vis visibility)
	walk = func(n ast.Node, vis visibility) {
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			switch c := c.(type) {
			case *fnast.FootnoteList:
				continue
			case *fnast.FootnoteLink:
				refs = append(refs, ref{link: c, vis: vis})
				continue
			case *blocktags.BlockTag:
				walk(c, max(vis, blockVisibility(t.view, c.BlockTagName)))
				continue
			}

			walk(c, vis)
		}
	}
	walk(doc, shown)

	// a note takes the number and the visibility of its most visible references, numbered in the order
	// of the first visible one
	newIndex := map[int]int{}
	noteVis := map[int]visibility{}
	refCount := map[int]int{}

	for _, r := range refs {
		if r.vis == left {
			continue
		}

		old := r.link.Index
		if _, ok := newIndex[old]; !ok {
			newIndex[old] = len(newIndex) + 1
			noteVis[old] = r.vis
		}

		noteVis[old] = min(noteVis[old], r.vis)
		refCount[old]++
	}

	seen := map[int]int{}

	for _, r := range refs {
		if r.vis == left {
			continue
		}

		old := r.link.Index
		r.link.Index = newIndex[old]
		r.link.RefCount = refCount[old]
		r.link.RefIndex = seen[old]
		seen[old]++
	}

	allHidden := true

	for n := list.FirstChild(); n != nil; {
		next := n.NextSibling()
		fn := n.(*fnast.Footnote)
		old := fn.Index

		idx, ok := newIndex[old]
		if !ok {
			list.RemoveChild(list, fn)
			n = next

			continue
		}

		fn.Index = idx
		relink(fn, idx, refCount[old])

		if noteVis[old] == inSpoiler {
			fn.SetAttributeString("hidden", []byte("hidden"))
		} else {
			allHidden = false
		}

		n = next
	}

	list.Count = len(newIndex)
	if list.Count == 0 {
		doc.RemoveChild(doc, list)
		return
	}

	list.SortChildren(func(a, b ast.Node) int {
		return a.(*fnast.Footnote).Index - b.(*fnast.Footnote).Index
	})

	if allHidden {
		list.SetAttributeString("hidden", []byte("hidden"))
	}
}

// relink replaces the back links goldmark added to a note with one per visible reference.
func relink(fn *fnast.Footnote, index, count int) {
	var container ast.Node = fn
	if last := fn.LastChild(); last != nil && ast.IsParagraph(last) {
		container = last
	}

	for c := container.FirstChild(); c != nil; {
		next := c.NextSibling()
		if _, ok := c.(*fnast.FootnoteBacklink); ok {
			container.RemoveChild(container, c)
		}
		c = next
	}

	for i := range count {
		bl := fnast.NewFootnoteBacklink(index)
		bl.RefCount = count
		bl.RefIndex = i
		container.AppendChild(container, bl)
	}
}
