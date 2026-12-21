package markdownmedia

import "testing"

func TestEditorEscapedDriveURL(t *testing.T) {
	const src = `![1.00](https://drive.google.com/thumbnail?id=abcdefghijk\&sz=w1600\&resourcekey=a%2Bb)`
	const want = "https://drive.google.com/thumbnail?id=abcdefghijk&sz=w1600&resourcekey=a%2Bb"
	got := URLs([]byte(src + "\n\n`" + src + "`"))
	if len(got) != 1 || got[0] != want {
		t.Fatalf("expected only the rendered URL, got %q", got)
	}
}
