package r4b

// Differential tests for the hand-written lexer behind collapseEmptyElements. The
// reference below is the finder it replaced: it reads the document with
// encoding/xml (Token and Skip), which is slow but obviously right, and the
// lexer has to return the same spans and the same collapse on everything that
// the decoder accepts.

import (
	"bytes"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// referenceNarrativeSpans is the decoder-based finder.
func referenceNarrativeSpans(b []byte) (spans [][2]int, complete bool) {
	d := xml.NewDecoder(bytes.NewReader(b))
	var underText []bool
	for {
		before := int(d.InputOffset())
		tok, err := d.Token()
		if err != nil {
			return spans, err == io.EOF
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Space == xhtmlNamespace && t.Name.Local == "div" &&
				len(underText) > 0 && underText[len(underText)-1] {
				if err := d.Skip(); err != nil {
					return spans, false
				}
				spans = append(spans, [2]int{before, int(d.InputOffset())})
				continue
			}
			underText = append(underText, t.Name.Space == fhirNamespace && t.Name.Local == "text")
		case xml.EndElement:
			underText = underText[:len(underText)-1]
		}
	}
}

var referenceEmptyElementRe = regexp.MustCompile(`<([a-zA-Z][a-zA-Z0-9]*)(\s[^>]*)></[a-zA-Z][a-zA-Z0-9]*>`)

// referenceCollapseEmptyRe is the regular expression the scanner replaced.
func referenceCollapseEmptyRe(b []byte) []byte {
	return referenceEmptyElementRe.ReplaceAllFunc(b, func(match []byte) []byte {
		sub := referenceEmptyElementRe.FindSubmatch(match)
		closeIdx := bytes.LastIndex(match, []byte("</"))
		if !bytes.Equal(sub[1], match[closeIdx+2:len(match)-1]) {
			return match
		}
		return append(append(append([]byte("<"), sub[1]...), sub[2]...), "/>"...)
	})
}

func checkSpans(t *testing.T, label string, doc []byte) {
	t.Helper()
	if hasDirective(doc) {
		// A <!...> that is not a comment or CDATA section is a directive, which no
		// document written here has, and the decoder's reading of a malformed one
		// (<!> swallows what follows it) is not something to copy.
		return
	}
	want, ok := referenceNarrativeSpans(doc)
	if !ok {
		return // the decoder rejects it: only well-formed documents are compared
	}
	got, complete := xmlNarrativeSpans(doc)
	if !complete || len(got) != len(want) {
		t.Fatalf("%s: spans %v (complete %v), want %v\n%s", label, got, complete, want, doc)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("%s: spans %v, want %v\n%s", label, got, want, doc)
		}
	}
}

func hasDirective(doc []byte) bool {
	for i := 0; ; {
		k := bytes.Index(doc[i:], []byte("<!"))
		if k < 0 {
			return false
		}
		i += k
		if !bytes.HasPrefix(doc[i:], []byte("<!--")) && !bytes.HasPrefix(doc[i:], []byte("<![CDATA[")) {
			return true
		}
		i += 2
	}
}

func checkRe(t *testing.T, label string, b []byte) {
	t.Helper()
	if got, want := collapseEmptyRe(b), referenceCollapseEmptyRe(b); !bytes.Equal(got, want) {
		t.Fatalf("%s: collapse %q, want %q", label, got, want)
	}
}

const (
	fhirNS  = `xmlns="http://hl7.org/fhir"`
	xhtmlNS = `xmlns="http://www.w3.org/1999/xhtml"`
)

var spanSeeds = []string{
	`<Patient ` + fhirNS + `><text><status value="generated"/><div ` + xhtmlNS + `>x</div></text></Patient>`,
	`<Patient ` + fhirNS + `><text><div ` + xhtmlNS + `><!-- </div> --><a href="q"></a></div></text></Patient>`,
	`<Patient ` + fhirNS + `><text><div title=">" ` + xhtmlNS + `><a href='q>"'></a></div></text></Patient>`,
	`<Patient ` + fhirNS + `><text><div ` + xhtmlNS + `><![CDATA[<div></div>]]></div></text></Patient>`,
	`<Patient ` + fhirNS + `><text><div ` + xhtmlNS + `><div><div/></div><?pi </div>?></div></text></Patient>`,
	`<Patient ` + fhirNS + `><text><div` + "\n" + xhtmlNS + `/></text></Patient>`,
	`<Patient ` + fhirNS + `><text><h:div xmlns:h="http://www.w3.org/1999/xhtml"><h:p/></h:div></text></Patient>`,
	`<Patient ` + fhirNS + `><text><h:div xmlns:h="http://www.w3.org/1999/xhtml"><a xmlns="" href="x"></a></h:div></text></Patient>`,
	`<Bundle ` + fhirNS + `><entry><resource><Foo><text><ns1:div xmlns:ns1="http://www.w3.org/1999/xhtml"><a></a></ns1:div></text></Foo></resource></entry></Bundle>`,
	`<Patient ` + fhirNS + `><div ` + xhtmlNS + `>not under text</div></Patient>`,
	`<Patient ` + fhirNS + `><text><div xmlns="urn:other">wrong namespace</div></text></Patient>`,
	`<Patient ` + fhirNS + `><text><div xmlns="&#104;ttp://www.w3.org/1999/xhtml">escaped</div></text></Patient>`,
	`<p:Patient xmlns:p="http://hl7.org/fhir"><p:text><div ` + xhtmlNS + `/></p:text></p:Patient>`,
	`<a><text><div ` + xhtmlNS + `/></text></a>`,
	`<Patient ` + fhirNS + `><text><div ` + xhtmlNS + `>x</div></text><text><div ` + xhtmlNS + `>y</div></text></Patient>`,
}

func TestNarrativeSpansMatchTheDecoder(t *testing.T) {
	for i, doc := range spanSeeds {
		checkSpans(t, "seed "+string(rune('A'+i)), []byte(doc))
	}
}

// Every XML example of the corpus, as it is and after a round trip through the
// model and MarshalResourceXML. Skipped when the corpus is not there.
func TestNarrativeSpansMatchTheDecoderOnTheCorpus(t *testing.T) {
	files, err := filepath.Glob("../conformance/testdata/examples/r4b/xml/*.xml")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Skip("corpus not fetched")
	}
	for _, f := range files {
		doc, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		checkSpans(t, f, doc)
		res, err := UnmarshalResourceXML(doc)
		if err != nil {
			continue
		}
		out, err := MarshalResourceXML(res)
		if err != nil {
			continue
		}
		checkSpans(t, f+" (marshaled)", out)
		checkRe(t, f+" (marshaled)", out)
	}
}

func TestCollapseScannerMatchesTheRegexp(t *testing.T) {
	for _, s := range []string{
		`<a b="1"></a>`, `<a></a>`, `<a b="1"></c>`, `<a b="1"/></a>`, `<a b=">"></a>`,
		"<a\tb=\"1\"></a><b c='2'></b>", `<a1 b="1"></a1>`, `<a b="1"></a`, `x<a b="1"></a>y<a b></a>`,
		`<a b="<c d=''></c>"></a>`, "<a\fb></a>", `<<a b></a>`,
	} {
		checkRe(t, s, []byte(s))
	}
}

func FuzzNarrativeSpans(f *testing.F) {
	for _, s := range spanSeeds {
		f.Add([]byte(s))
	}
	f.Add([]byte(`<a b="1"></a>`))
	f.Fuzz(func(t *testing.T, doc []byte) {
		checkSpans(t, "fuzz", doc)
		checkRe(t, "fuzz", doc)
	})
}
