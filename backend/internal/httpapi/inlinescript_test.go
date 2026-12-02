package httpapi

import (
	"crypto/sha256"
	"encoding/base64"
	"os"
	"reflect"
	"strings"
	"testing"
)

func cspHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}

func TestInlineScriptHashesRealIndexHTML(t *testing.T) {
	doc, err := os.ReadFile("../../../frontend/index.html")
	if err != nil {
		t.Skipf("frontend/index.html not available: %v", err)
	}
	s := string(doc)
	open := strings.Index(s, "<script>")
	if open < 0 {
		t.Fatal("expected the pre-paint theme <script> in frontend/index.html")
	}
	content := s[open+len("<script>"):]
	content = content[:strings.Index(content, "</script>")]

	got := inlineScriptHashes(doc)
	// The module entry <script type="module" src=...> is external: not hashed.
	if want := []string{cspHash(content)}; !reflect.DeepEqual(got, want) {
		t.Fatalf("hashes = %v, want %v", got, want)
	}
}

func TestInlineScriptHashes(t *testing.T) {
	cases := []struct {
		name string
		doc  string
		want []string
	}{
		{name: "no scripts", doc: "<html><head></head></html>", want: nil},
		{
			name: "analytics inline plus external",
			doc:  `<head><script async src="https://a.example/x.js"></script><script>window.dl=[];</script></head>`,
			want: []string{cspHash("window.dl=[];")},
		},
		{
			name: "uppercase tags and attributes",
			doc:  `<SCRIPT TYPE="text/javascript">a()</SCRIPT><Script Src="/x.js"></Script>`,
			want: []string{cspHash("a()")},
		},
		{
			name: "quoted attribute containing >",
			doc:  `<script data-x="a>b">b()</script>`,
			want: []string{cspHash("b()")},
		},
		{
			name: "single-quoted src with >",
			doc:  `<script src='/y.js?a>b'></script><script>c()</script>`,
			want: []string{cspHash("c()")},
		},
		{
			name: "multiple and duplicates, order kept",
			doc:  "<script>\n  one()\n</script><script>two()</script><script>\n  one()\n</script>",
			want: []string{cspHash("\n  one()\n"), cspHash("two()")},
		},
		{
			name: "srcset-like attribute is not src",
			doc:  `<script data-src="x">d()</script>`,
			want: []string{cspHash("d()")},
		},
		{
			name: "non-script tag with script prefix",
			doc:  `<scripted>no</scripted><script>e()</script>`,
			want: []string{cspHash("e()")},
		},
		{
			name: "non-ASCII content keeps alignment",
			doc:  "<p>İİİ</p><script>f('İ')</script>",
			want: []string{cspHash("f('İ')")},
		},
		{name: "unterminated element", doc: "<script>g()", want: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := inlineScriptHashes([]byte(tc.doc)); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("hashes = %v, want %v", got, tc.want)
			}
		})
	}
}
