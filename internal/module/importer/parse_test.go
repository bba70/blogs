package importer

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"
)

func sampleImage(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 200, A: 255})
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
func zipFixture(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for name, content := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
func validBundle(t *testing.T) (map[string][]byte, Manifest) {
	img := sampleImage(t)
	name := "assets/" + hash(img) + ".png"
	content := []byte("# 中文标题\n\n正文。\n\n![图][photo]\n\n[photo]: " + name + "\n\n```md\n![示例](" + name + ")\n```\n\n<img src=\"" + name + "\" alt=\"封面\">\n")
	asset, err := imageAsset(name, img)
	if err != nil {
		t.Fatal(err)
	}
	manifest := Manifest{SchemaVersion: 1, Title: "中文标题", ContentSHA256: hash(content), Assets: []Asset{asset}, CoverPath: name, Tags: []string{"中文"}}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	return map[string][]byte{"article.md": content, "manifest.json": raw, name: img}, manifest
}
func TestParseMarkdownAndZIP(t *testing.T) {
	p, err := Parse("fallback.md", append([]byte{0xef, 0xbb, 0xbf}, []byte("# 中文标题\n\n正文")...))
	if err != nil || p.Manifest.Title != "中文标题" || len(p.BlockingErrors) != 0 {
		t.Fatalf("md=%+v %v", p, err)
	}
	p, err = Parse("unsafe.md", []byte{0xff, 0xfe})
	if err != ErrInvalid {
		t.Fatalf("invalid utf8=%v", err)
	}
	p, err = Parse("relative.md", []byte("![missing](../outside.png)\n![ref][r]\n\n[r]: file:///secret\n<img src='data:image/png;base64,xx'>"))
	if err != nil || len(p.BlockingErrors) != 3 {
		t.Fatalf("missing refs=%+v %v", p, err)
	}
	files, manifest := validBundle(t)
	files["assets/"] = nil
	p, err = Parse("article.zip", zipFixture(t, files))
	if err != nil || len(p.Assets) != 1 || len(p.BlockingErrors) != 0 {
		t.Fatalf("zip=%+v %v", p, err)
	}
	rewritten, err := rewriteImages([]byte(p.Markdown), map[string]string{manifest.CoverPath: "/api/v1/media/fixture.png"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(rewritten, "/api/v1/media/fixture.png") != 2 || !strings.Contains(rewritten, "![示例]("+manifest.CoverPath+")") {
		t.Fatalf("rewrite changed code or lost images: %s", rewritten)
	}
	if !strings.Contains(rewritten, "中文标题") || !strings.Contains(rewritten, "正文。") {
		t.Fatal("text lost")
	}
}
func TestZIPRejectsTraversalSymlinkDuplicateAndCorruption(t *testing.T) {
	for _, name := range []string{"../escape", "/absolute", "C:/secret", "assets\\escape.png", "assets/../escape.png"} {
		files, _ := validBundle(t)
		files[name] = []byte("bad")
		if _, err := Parse("bundle.zip", zipFixture(t, files)); err != ErrInvalid {
			t.Fatalf("accepted %q", name)
		}
	}
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	header := &zip.FileHeader{Name: "article.md"}
	header.SetMode(os.ModeSymlink | 0o777)
	f, _ := w.CreateHeader(header)
	_, _ = f.Write([]byte("/secret"))
	_ = w.Close()
	if _, err := Parse("bundle.zip", out.Bytes()); err != ErrInvalid {
		t.Fatal("symlink accepted")
	}
	out.Reset()
	w = zip.NewWriter(&out)
	for range 2 {
		f, _ := w.Create("article.md")
		_, _ = f.Write([]byte("# title"))
	}
	_ = w.Close()
	if _, err := Parse("bundle.zip", out.Bytes()); err != ErrInvalid {
		t.Fatal("duplicate accepted")
	}
	files, _ := validBundle(t)
	files["article.md"] = []byte("tampered")
	if _, err := Parse("bundle.zip", zipFixture(t, files)); err != ErrInvalid {
		t.Fatal("bad hash accepted")
	}
}

func TestRealArtifactWhenProvided(t *testing.T) {
	name := os.Getenv("BLOGS_TEST_IMPORT_ARTIFACT")
	if name == "" {
		t.Skip("real artifact not provided")
	}
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := Parse("article.zip", data)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.BlockingErrors) > 0 || len(preview.Assets) == 0 {
		t.Fatalf("real artifact blocked: %v", preview.BlockingErrors)
	}
	replacements := map[string]string{}
	for _, asset := range preview.Assets {
		replacements[asset.Path] = "/api/v1/media/" + asset.SHA256[:32] + ".png"
	}
	if _, err := rewriteImages([]byte(preview.Markdown), replacements); err != nil {
		t.Fatal(err)
	}
}

func TestRewritePreservesGFMTablesAndCode(t *testing.T) {
	source := []byte("| 系统 | 路径 |\n| --- | --- |\n| Windows | `C:/path` |\n\n![图](assets/a.png)\n\n```md\n![example](assets/a.png)\n```\n")
	output, err := rewriteImages(source, map[string]string{"assets/a.png": "/api/v1/media/new.png"})
	if err != nil {
		t.Fatal(err)
	}
	var rendered bytes.Buffer
	if err = goldmark.New(goldmark.WithExtensions(extension.GFM)).Convert([]byte(output), &rendered); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rendered.String(), "<table>") || !strings.Contains(output, "![example](assets/a.png)") || !strings.Contains(output, "/api/v1/media/new.png") {
		t.Fatalf("table/image/code lost: %s", output)
	}
}
