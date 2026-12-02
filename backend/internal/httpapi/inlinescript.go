package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
)

// inlineScriptHashes returns a CSP 'sha256-…' source for every inline
// <script> element (one without a src attribute) in doc, in document order,
// without duplicates. The hash covers the element's raw content exactly as
// served — between the start tag's '>' and the next "</script" — which is
// what browsers hash when checking script-src.
//
// It is a small purpose-built scanner, not an HTML parser (no new
// dependency): tag names are matched case-insensitively and attribute values
// may be quoted with ' or " and contain '>'. That is sufficient for the
// bundle's index.html and an operator's ANALYTICS_SCRIPT, both trusted input;
// a script it failed to find would simply be blocked by the browser (fail
// closed), never allowed by mistake.
func inlineScriptHashes(doc []byte) []string {
	var out []string
	seen := map[string]bool{}
	lower := asciiLower(doc)
	for i := 0; ; {
		start := bytes.Index(lower[i:], []byte("<script"))
		if start < 0 {
			return out
		}
		start += i
		attrStart := start + len("<script")
		if attrStart >= len(doc) || !isTagNameEnd(doc[attrStart]) {
			i = attrStart // e.g. "<scripts" or "<scripting": not a script tag
			continue
		}
		tagEnd, hasSrc, ok := scanStartTag(doc, lower, attrStart)
		if !ok {
			return out // unterminated start tag
		}
		closeIdx := bytes.Index(lower[tagEnd+1:], []byte("</script"))
		if closeIdx < 0 {
			return out // unterminated element
		}
		content := doc[tagEnd+1 : tagEnd+1+closeIdx]
		i = tagEnd + 1 + closeIdx + len("</script")
		if hasSrc {
			continue
		}
		sum := sha256.Sum256(content)
		src := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
		if !seen[src] {
			seen[src] = true
			out = append(out, src)
		}
	}
}

// asciiLower lower-cases ASCII letters only, so the result is byte-for-byte
// aligned with doc (bytes.ToLower may change the length of some non-ASCII
// runes, which would shift every index used to slice doc).
func asciiLower(doc []byte) []byte {
	out := make([]byte, len(doc))
	for i, c := range doc {
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		out[i] = c
	}
	return out
}

func isTagNameEnd(c byte) bool {
	return c == '>' || c == '/' || isHTMLSpace(c)
}

func isHTMLSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

// scanStartTag walks a start tag's attributes from i (just past the tag
// name) to its closing '>', reporting that '>' index and whether a src
// attribute is present. Quoted values may contain '>'.
func scanStartTag(doc, lower []byte, i int) (end int, hasSrc, ok bool) {
	for i < len(doc) {
		c := doc[i]
		switch {
		case c == '>':
			return i, hasSrc, true
		case isHTMLSpace(c) || c == '/':
			i++
		default:
			nameStart := i
			for i < len(doc) && doc[i] != '=' && doc[i] != '>' && doc[i] != '/' && !isHTMLSpace(doc[i]) {
				i++
			}
			if string(lower[nameStart:i]) == "src" {
				hasSrc = true
			}
			for i < len(doc) && isHTMLSpace(doc[i]) {
				i++
			}
			if i < len(doc) && doc[i] == '=' {
				i++
				for i < len(doc) && isHTMLSpace(doc[i]) {
					i++
				}
				if i < len(doc) && (doc[i] == '"' || doc[i] == '\'') {
					q := doc[i]
					j := bytes.IndexByte(doc[i+1:], q)
					if j < 0 {
						return 0, false, false
					}
					i += j + 2
				} else {
					for i < len(doc) && doc[i] != '>' && !isHTMLSpace(doc[i]) {
						i++
					}
				}
			}
		}
	}
	return 0, false, false
}
