// Package markdownmedia enumerates actual Markdown and HTML image references,
// excluding examples in fenced and inline code.
package markdownmedia

import (
	"bytes"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
	"golang.org/x/net/html"
)

func URLs(source []byte) []string {
	result := []string{}
	root := goldmark.DefaultParser().Parse(text.NewReader(source))
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := node.(type) {
		case *ast.Image:
			result = append(result, string(n.Destination))
		case *ast.RawHTML:
			result = append(result, htmlImages(n.Text(source))...)
		case *ast.HTMLBlock:
			result = append(result, htmlImages(n.Text(source))...)
		}
		return ast.WalkContinue, nil
	})
	return result
}
func htmlImages(source []byte) []string {
	tokenizer := html.NewTokenizer(bytes.NewReader(source))
	result := []string{}
	for {
		kind := tokenizer.Next()
		if kind == html.ErrorToken {
			break
		}
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		token := tokenizer.Token()
		if token.Data != "img" {
			continue
		}
		for _, attr := range token.Attr {
			if attr.Key == "src" {
				result = append(result, attr.Val)
			}
		}
	}
	return result
}
