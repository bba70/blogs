package importer

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"github.com/bba70/blogs/internal/pkg/markdownmedia"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

func safePath(name string) bool {
	return name != "" && name == path.Clean(name) && !strings.HasPrefix(name, "/") && !strings.ContainsAny(name, "\\:\x00") && name != ".." && !strings.HasPrefix(name, "../")
}
func readLimited(reader io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, ErrInvalid
	}
	return data, nil
}
func imageAsset(name string, data []byte) (Asset, error) {
	if len(data) > 5<<20 {
		return Asset{}, ErrInvalid
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > 20_000_000 {
		return Asset{}, ErrInvalid
	}
	types := map[string]string{"jpeg": "image/jpeg", "png": "image/png", "gif": "image/gif"}
	mime, ok := types[format]
	if !ok {
		return Asset{}, ErrInvalid
	}
	if !regexp.MustCompile(`^assets/[a-f0-9]{64}\.(jpg|png|gif)$`).MatchString(name) {
		return Asset{}, ErrInvalid
	}
	expectedExtension := map[string]string{"jpeg": ".jpg", "png": ".png", "gif": ".gif"}[format]
	if path.Ext(name) != expectedExtension || strings.TrimSuffix(path.Base(name), expectedExtension) != hash(data) {
		return Asset{}, ErrInvalid
	}
	if _, _, err = image.Decode(bytes.NewReader(data)); err != nil {
		return Asset{}, ErrInvalid
	}
	return Asset{Path: name, SHA256: hash(data), MediaType: mime, Size: len(data), Content: data}, nil
}
func Parse(name string, data []byte) (*Preview, error) {
	if len(data) == 0 || len(data) > MaxUpload {
		return nil, ErrInvalid
	}
	p := &Preview{ID: newID(), FileHash: hash(data), Warnings: []string{}, BlockingErrors: []string{}, Assets: []Asset{}, Status: "preview", SourceTrust: "none"}
	ext := strings.ToLower(path.Ext(name))
	var markdown []byte
	if ext == ".md" {
		p.FileType = "md"
		if len(data) > MaxMarkdown {
			return nil, ErrInvalid
		}
		markdown = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
		p.Manifest = Manifest{SchemaVersion: 1, Title: strings.TrimSuffix(path.Base(name), path.Ext(name)), Tags: []string{}, Assets: []Asset{}}
	} else if ext == ".zip" {
		p.FileType = "zip"
		reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil || len(reader.File) > 100 {
			return nil, ErrInvalid
		}
		entries := map[string][]byte{}
		seenEntries := map[string]bool{}
		total := 0
		for _, file := range reader.File {
			if seenEntries[file.Name] {
				return nil, ErrInvalid
			}
			seenEntries[file.Name] = true
			// ZIP writers commonly emit an explicit assets directory. It has no
			// payload and is never extracted; accept only that exact directory.
			if file.FileInfo().IsDir() {
				if file.Name != "assets/" || file.UncompressedSize64 != 0 {
					return nil, ErrInvalid
				}
				continue
			}
			if !safePath(file.Name) || !file.Mode().IsRegular() || file.Flags&1 != 0 {
				return nil, ErrInvalid
			}
			if _, ok := entries[file.Name]; ok {
				return nil, ErrInvalid
			}
			limit := int64(5 << 20)
			switch file.Name {
			case "article.md":
				limit = MaxMarkdown
			case "manifest.json":
				limit = 64 << 10
			default:
				if !strings.HasPrefix(file.Name, "assets/") {
					return nil, ErrInvalid
				}
			}
			if file.UncompressedSize64 > uint64(limit) || (file.CompressedSize64 > 0 && file.UncompressedSize64 > file.CompressedSize64*200) {
				return nil, ErrInvalid
			}
			stream, err := file.Open()
			if err != nil {
				return nil, ErrInvalid
			}
			body, readErr := readLimited(stream, limit)
			closeErr := stream.Close()
			if readErr != nil || closeErr != nil {
				return nil, ErrInvalid
			}
			total += len(body)
			if total > MaxUpload {
				return nil, ErrInvalid
			}
			entries[file.Name] = body
		}
		markdown = entries["article.md"]
		manifest := entries["manifest.json"]
		if len(markdown) == 0 || len(manifest) == 0 || !utf8.Valid(manifest) {
			return nil, ErrInvalid
		}
		dec := json.NewDecoder(bytes.NewReader(manifest))
		dec.DisallowUnknownFields()
		if err = dec.Decode(&p.Manifest); err != nil {
			return nil, ErrInvalid
		}
		if dec.Decode(new(any)) != io.EOF {
			return nil, ErrInvalid
		}
		if p.Manifest.SchemaVersion != 1 || p.Manifest.ContentSHA256 != hash(markdown) || len(p.Manifest.Assets) > 30 {
			return nil, ErrInvalid
		}
		declared := map[string]bool{}
		for _, asset := range p.Manifest.Assets {
			if !strings.HasPrefix(asset.Path, "assets/") || !safePath(asset.Path) || declared[asset.Path] {
				return nil, ErrInvalid
			}
			declared[asset.Path] = true
			body, ok := entries[asset.Path]
			if !ok {
				return nil, ErrInvalid
			}
			actual, err := imageAsset(asset.Path, body)
			if err != nil || actual.SHA256 != asset.SHA256 || actual.Size != asset.Size || actual.MediaType != asset.MediaType {
				return nil, ErrInvalid
			}
			p.Assets = append(p.Assets, actual)
		}
		if len(entries) != len(p.Assets)+2 {
			return nil, ErrInvalid
		}
		if p.Manifest.CoverPath != "" && !declared[p.Manifest.CoverPath] {
			return nil, ErrInvalid
		}
		if p.Manifest.SourceURL != "" {
			u, err := url.Parse(p.Manifest.SourceURL)
			if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || strings.Contains(u.Path, "cgi-bin") {
				return nil, ErrInvalid
			}
			for _, key := range []string{"token", "ticket", "key", "pass_ticket", "tempkey"} {
				if u.Query().Has(key) {
					return nil, ErrInvalid
				}
			}
			p.SourceTrust = "declared"
		}
	} else {
		return nil, ErrInvalid
	}
	if !utf8.Valid(markdown) || bytes.IndexByte(markdown, 0) >= 0 {
		return nil, ErrInvalid
	}
	p.Markdown = string(markdown)
	if strings.HasPrefix(p.Markdown, "---\n") || strings.HasPrefix(p.Markdown, "---\r\n") || strings.HasPrefix(p.Markdown, "+++\n") {
		p.Warnings = append(p.Warnings, "front_matter_preserved")
	}
	root := goldmark.DefaultParser().Parse(text.NewReader(markdown))
	if p.FileType == "md" {
		_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
			if heading, ok := node.(*ast.Heading); ok && entering && heading.Level == 1 {
				p.Manifest.Title = string(heading.Text(markdown))
				return ast.WalkStop, nil
			}
			return ast.WalkContinue, nil
		})
	}
	references := markdownmedia.URLs(markdown)
	assets := map[string]bool{}
	for _, asset := range p.Assets {
		assets[asset.Path] = true
	}
	external := false
	for _, reference := range references {
		u, err := url.Parse(reference)
		if err != nil {
			p.BlockingErrors = append(p.BlockingErrors, "invalid_image_reference")
			continue
		}
		if u.Scheme == "https" && u.Host != "" && u.User == nil {
			external = true
			continue
		}
		if u.Scheme != "" || u.Host != "" || !safePath(reference) || !assets[reference] {
			p.BlockingErrors = append(p.BlockingErrors, "missing_or_unsafe_image")
		}
	}
	if external {
		p.Warnings = append(p.Warnings, "external_images_require_confirmation")
	}
	meta, _ := json.Marshal(struct {
		Manifest Manifest
		Markdown string
	}{p.Manifest, p.Markdown})
	p.Version = hash(meta)
	return p, nil
}
