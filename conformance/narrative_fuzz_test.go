package conformance

// Contract 001, section E: fuzzing the div in both directions. The oracles are
// O1 and O2 (xmlcheck_test.go), independent of the library. R4 is used: the XHTML
// handling comes from a single template for all three versions, and equality
// across versions is covered by TestNarrativeMetamorphicSameAcrossVersions.

import (
	"encoding/xml"
	"math/rand/v2"
	"strings"
	"testing"
	"unicode/utf8"
)

// withDefaultXHTML adds xmlns="X" to the root if it does not declare a default
// namespace: it is the only thing JSON to XML can change in the div (case J2).
func withDefaultXHTML(div string) string {
	div = strings.TrimSpace(div)
	dec := xml.NewDecoder(strings.NewReader(div))
	for {
		tok, err := dec.RawToken()
		if err != nil {
			return div
		}
		if st, ok := tok.(xml.StartElement); ok {
			for _, a := range st.Attr {
				if a.Name.Space == "" && a.Name.Local == "xmlns" {
					return div
				}
			}
			if strings.HasPrefix(div, "<"+st.Name.Local) && st.Name.Space == "" {
				return div[:1+len(st.Name.Local)] + ` xmlns="` + xhtmlNS + `"` + div[1+len(st.Name.Local):]
			}
			return div
		}
	}
}

// checkJSONDirection exercises JSON to XML to JSON with a div. With mustSucceed
// the div is valid by construction and the library may not reject it.
func checkJSONDirection(t *testing.T, c codec, div string, mustSucceed bool) {
	t.Helper()
	// json.Marshal replaces non-UTF-8 bytes with U+FFFD, so the library would
	// receive a different div from the one compared below. A Go string with invalid
	// UTF-8 is not a possible input from JSON: it is discarded.
	if !utf8.ValidString(div) {
		return
	}
	out, err := c.jsonToXML(wrapJSON(div), false)
	if err != nil {
		if mustSucceed {
			t.Fatalf("%s: a valid div %q was rejected: %v", c.name, div, err)
		}
		return // rejecting is valid
	}
	if err := wellFormed(out); err != nil {
		t.Fatalf("%s: JSON to XML accepted %q and produced ill-formed XML: %v\n%s", c.name, div, err, out)
	}
	back, err := c.xmlToDiv(string(out))
	if err != nil {
		t.Fatalf("%s: XML produced from %q cannot be converted back: %v\n%s", c.name, div, err, out)
	}
	if err := wellFormed([]byte(back)); err != nil {
		t.Fatalf("%s: XML to JSON produced an ill-formed div %q: %v", c.name, back, err)
	}
	want, err := treeOf([]byte(withDefaultXHTML(div)), treeOpts{})
	if err != nil {
		t.Fatalf("%s: accepted %q, but it does not parse: %v", c.name, div, err)
	}
	got, err := treeOf([]byte(back), treeOpts{})
	if err != nil {
		t.Fatalf("%s: output %q does not parse: %v", c.name, back, err)
	}
	if d := treeDiff(want, got); d != "" {
		t.Fatalf("%s: the tree changed for %q -> %q: %s", c.name, div, back, d)
	}
}

// checkXMLDirection exercises XML to JSON with a div inside a Patient.
func checkXMLDirection(t *testing.T, c codec, div string, mustSucceed bool) {
	t.Helper()
	doc := wrapXML(` xmlns:z="urn:Z"`, div)
	src, err := analyzeDivs([]byte(doc), false)
	if err != nil || len(src) != 1 {
		if mustSucceed {
			t.Fatalf("generator produced an invalid div %q: %v", div, err)
		}
		return // not a well-formed XHTML div: nothing to compare
	}
	back, err := c.xmlToDiv(doc)
	if err != nil {
		if mustSucceed {
			t.Fatalf("%s: a valid div %q was rejected: %v", c.name, div, err)
		}
		return // rejecting is valid
	}
	if err := wellFormed([]byte(back)); err != nil {
		t.Fatalf("%s: XML to JSON produced an ill-formed div %q from %q: %v", c.name, back, div, err)
	}
	// What XML to JSON accepts, JSON to XML has to accept: a div that goes in one
	// way and cannot come back out is an asymmetry in the validation.
	if _, err := c.jsonToXML(wrapJSON(back), false); err != nil {
		t.Fatalf("%s: XML to JSON accepted %q and produced %q, which JSON to XML rejects: %v", c.name, div, back, err)
	}
	got, err := analyzeDivs([]byte(back), true)
	if err != nil || len(got) != 1 {
		t.Fatalf("%s: output %q does not parse as one div: %v", c.name, back, err)
	}
	if d := treeDiff(src[0].tree, got[0].tree); d != "" {
		t.Fatalf("%s: the tree changed for %q -> %q: %s", c.name, div, back, d)
	}
}

func FuzzNarrativeDivJSON(f *testing.F) {
	for _, tc := range xmlCases {
		f.Add(nsSub.Replace(tc.in))
	}
	for _, tc := range jsonCases {
		f.Add(nsSub.Replace(tc.div))
	}
	f.Fuzz(func(t *testing.T, div string) {
		for _, c := range codecs() {
			checkJSONDirection(t, c, div, false)
		}
	})
}

func FuzzNarrativeDivXML(f *testing.F) {
	for _, tc := range xmlCases {
		f.Add(nsSub.Replace(tc.in))
	}
	f.Fuzz(func(t *testing.T, div string) {
		for _, c := range codecs() {
			checkXMLDirection(t, c, div, false)
		}
	})
}

// chooser turns bytes into deterministic generator decisions.
type chooser struct {
	data []byte
	i    int
}

func (c *chooser) next(n int) int {
	if len(c.data) == 0 {
		return 0
	}
	v := int(c.data[c.i%len(c.data)])
	c.i++
	return v % n
}

// genDiv builds an XHTML div that is well-formed by construction, with a small
// grammar: p/b/br/a elements, attributes, text with & < > ' " and LF, and an
// optional xml:lang. Attribute entities are escaped; LF only in text.
func genDiv(data []byte) string {
	c := &chooser{data: data}
	budget := 24
	var b strings.Builder
	b.WriteString(`<div xmlns="` + xhtmlNS + `"`)
	if c.next(2) == 1 {
		b.WriteString(` xml:lang="es"`)
	}
	b.WriteString(">")
	var content func(depth int)
	content = func(depth int) {
		for n := c.next(4); n > 0 && budget > 0; n-- {
			budget--
			switch c.next(5) {
			case 0, 1:
				b.WriteString(genText(c))
			case 2:
				if c.next(2) == 0 {
					b.WriteString("<br/>")
				} else {
					b.WriteString("<br></br>")
				}
			default:
				name := []string{"p", "b", "a"}[c.next(3)]
				b.WriteString("<" + name)
				if c.next(2) == 1 {
					b.WriteString(` title="` + genAttr(c) + `"`)
				}
				if name == "a" && c.next(2) == 1 {
					b.WriteString(` href="` + genAttr(c) + `"`)
				}
				if c.next(4) == 0 {
					b.WriteString("/>")
					continue
				}
				b.WriteString(">")
				if depth < 3 {
					content(depth + 1)
				}
				b.WriteString("</" + name + ">")
			}
		}
	}
	content(0)
	b.WriteString("</div>")
	return b.String()
}

func genText(c *chooser) string {
	pieces := []string{"a", "b c", "&amp;", "&lt;", "&gt;", "'", `"`, "\n", " ", "x y"}
	var b strings.Builder
	for n := 1 + c.next(3); n > 0; n-- {
		b.WriteString(pieces[c.next(len(pieces))])
	}
	return b.String()
}

func genAttr(c *chooser) string {
	pieces := []string{"a", "b c", "&amp;", "&lt;", "&quot;", "'", ">", "/"}
	var b strings.Builder
	for n := 1 + c.next(3); n > 0; n-- {
		b.WriteString(pieces[c.next(len(pieces))])
	}
	return b.String()
}

// FuzzNarrativeDivGenerated starts from random bytes but always delivers a valid
// div: the conversion must work in both directions and keep the O1 tree. That way
// the fuzzers are not vacuous.
func FuzzNarrativeDivGenerated(f *testing.F) {
	for i := 0; i < 8; i++ {
		f.Add([]byte{byte(i), byte(i * 7), byte(i * 13), byte(i * 29), byte(i * 31), byte(i * 3)})
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		div := genDiv(data)
		for _, c := range codecs() {
			checkJSONDirection(t, c, div, true)
			checkXMLDirection(t, c, div, true)
		}
	})
}

// TestNarrativeGeneratedDivs runs the generator with fixed seeds on every normal
// run, without needing -fuzz.
func TestNarrativeGeneratedDivs(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for i := 0; i < 150; i++ {
		data := make([]byte, 8+rng.IntN(40))
		for j := range data {
			data[j] = byte(rng.IntN(256))
		}
		div := genDiv(data)
		for _, c := range codecs() {
			checkJSONDirection(t, c, div, true)
			checkXMLDirection(t, c, div, true)
		}
	}
}
