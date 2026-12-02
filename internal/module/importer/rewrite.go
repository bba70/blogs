package importer

import (
	"bytes"
	"sort"

	markdown "github.com/teekennedy/goldmark-markdown"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
	"golang.org/x/net/html"
)

// HTML source edits are applied by AST spans, so code samples and prose that
// happen to mention the same asset path are not modified.
func rewriteImages(source []byte, replacements map[string]string) (string, error) {
	if len(replacements) == 0 {
		return string(source), nil
	}
	// Keep GFM constructs as source text during the CommonMark rewrite. The
	// Markdown renderer has no GFM node renderers; enabling those AST nodes here
	// would panic or inject an HTML table into the saved Markdown.
	md := goldmark.New(goldmark.WithRenderer(markdown.NewRenderer()))
	root := md.Parser().Parse(text.NewReader(source))
	type edit struct {
		start, stop int
		content     []byte
	}
	edits := []edit{}
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		start, stop := -1, -1
		switch n := node.(type) {
		case *ast.RawHTML:
			if n.Segments.Len() > 0 {
				start = n.Segments.At(0).Start
				stop = n.Segments.At(n.Segments.Len() - 1).Stop
			}
		case *ast.HTMLBlock:
			lines := n.Lines()
			if lines.Len() > 0 {
				start = lines.At(0).Start
				stop = lines.At(lines.Len() - 1).Stop
				if n.HasClosure() {
					stop = n.ClosureLine.Stop
				}
			}
		}
		if start >= 0 {
			edits = append(edits, edit{start, stop, rewriteHTMLImages(source[start:stop], replacements)})
		}
		return ast.WalkContinue, nil
	})
	sort.Slice(edits, func(i, j int) bool { return edits[i].start > edits[j].start })
	for _, e := range edits {
		source = append(append(append([]byte{}, source[:e.start]...), e.content...), source[e.stop:]...)
	}
	root = md.Parser().Parse(text.NewReader(source))
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			if n, ok := node.(*ast.Image); ok {
				if target, exists := replacements[string(n.Destination)]; exists {
					n.Destination = []byte(target)
				}
			}
		}
		return ast.WalkContinue, nil
	})
	var result bytes.Buffer
	if err := md.Renderer().Render(&result, source, root); err != nil {
		return "", err
	}
	return result.String(), nil
}
func rewriteHTMLImages(source []byte, replacements map[string]string) []byte {
	tokenizer := html.NewTokenizer(bytes.NewReader(source))
	var output bytes.Buffer
	for {
		kind := tokenizer.Next()
		if kind == html.ErrorToken {
			break
		}
		raw := append([]byte{}, tokenizer.Raw()...)
		if kind == html.StartTagToken || kind == html.SelfClosingTagToken {
			token := tokenizer.Token()
			changed := false
			if token.Data == "img" {
				for i, attr := range token.Attr {
					if attr.Key == "src" {
						if target, ok := replacements[attr.Val]; ok {
							token.Attr[i].Val = target
							changed = true
						}
					}
				}
			}
			if changed {
				output.WriteString(token.String())
				continue
			}
		}
		output.Write(raw)
	}
	return output.Bytes()
}
