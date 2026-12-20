package conformance

// Writer side of plan 002, section B (#100): a value MarshalResourceXML writes must
// be made of Char (XML 1.0 section 2.2), and the content of an UnknownResource that
// a caller built by hand is validated before it is written.
//
// Char ::= #x9 | #xA | #xD | [#x20-#xD7FF] | [#xE000-#xFFFD] | [#x10000-#x10FFFF]
// (https://www.w3.org/TR/xml/#charsets). TAB, LF and CR are Char and come back
// equal. The sentinel technique: the resource is read from JSON with a sentinel in
// the place under test, and the sentinel is replaced in the Go value, so the value
// is the one the test wants and not the one a JSON or XML reader would let through.

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

const writeSentinel = "SENTINEL"

type writePlace struct{ name, json string }

// The places of the plan: value of a simple primitive, an element of an array of
// primitives, id of a primitive, of a complex type and of a backbone, url of an
// Extension.
var writePlaces = []writePlace{
	{"value-of-a-simple-primitive", `{"resourceType":"Patient","name":[{"family":"SENTINEL"}]}`},
	{"value-in-an-array-of-primitives", `{"resourceType":"Patient","name":[{"given":["SENTINEL"]}]}`},
	{"id-of-a-primitive", `{"resourceType":"Patient","active":true,"_active":{"id":"SENTINEL"}}`},
	{"id-of-a-complex-type", `{"resourceType":"Patient","name":[{"id":"SENTINEL","family":"F"}]}`},
	{"id-of-a-backbone", `{"resourceType":"Patient","contact":[{"id":"SENTINEL","gender":"female"}]}`},
	{"url-of-an-extension", `{"resourceType":"Patient","extension":[{"url":"SENTINEL","valueString":"x"}]}`},
}

// replaceString replaces, in the Go value, every string equal to old with repl and
// returns how many it found.
func replaceString(v reflect.Value, old, repl string) int {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return 0
		}
		return replaceString(v.Elem(), old, repl)
	case reflect.Struct:
		n := 0
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				n += replaceString(v.Field(i), old, repl)
			}
		}
		return n
	case reflect.Slice, reflect.Array:
		n := 0
		for i := 0; i < v.Len(); i++ {
			n += replaceString(v.Index(i), old, repl)
		}
		return n
	case reflect.String:
		if v.CanSet() && v.String() == old {
			v.SetString(repl)
			return 1
		}
	}
	return 0
}

// resourceWith reads the place from JSON and puts value where the sentinel is.
func resourceWith(t *testing.T, c rigorCodec, place writePlace, value string) any {
	t.Helper()
	res, err := c.unmarshalJSON([]byte(place.json))
	if err != nil {
		t.Fatalf("%s: %v", place.name, err)
	}
	if n := replaceString(reflect.ValueOf(res), writeSentinel, value); n != 1 {
		t.Fatalf("%s: the sentinel was found %d times, want 1", place.name, n)
	}
	return res
}

// writers are the three ways to write a resource: both functions and encoding/xml
// straight into MarshalXML.
func writers(c rigorCodec) map[string]func(any) ([]byte, error) {
	return map[string]func(any) ([]byte, error){
		"MarshalResourceXML":       c.marshalXML,
		"MarshalResourceXMLIndent": c.marshalXMLIndent,
		"xml.Marshal":              c.xmlMarshalDirect,
	}
}

// invalidChars are one of each class outside Char: C0 controls other than TAB, LF
// and CR (the first and the last of each run: U+0001, U+0008, U+000B, U+000C,
// U+000E, U+001F), U+FFFE, U+FFFF, and bytes that are not UTF-8.
var invalidChars = map[string]string{
	"U+0001": "\x01", "U+0008": "\x08", "U+000B": "\x0b", "U+000C": "\x0c",
	"U+000E": "\x0e", "U+001F": "\x1f", "U+FFFE": "￾", "U+FFFF": "￿",
	"invalid-utf8-lone-byte": "\xff", "invalid-utf8-truncated": "\xc3(",
}

// validChars are Char and are written: the three whitespace controls, the
// characters next to the invalid ones, and the ends of the ranges.
var validChars = map[string]string{
	"TAB": "\t", "LF": "\n", "CR": "\r", "mixed-whitespace": "a\tb\nc\rd",
	"U+0020": " ", "U+007F": "\x7f", "U+0085": "\u0085", "U+D7FF": "퟿", "U+E000": "",
	"U+FFFD": "�", "U+10000": "\U00010000", "U+10FFFF": "\U0010ffff",
}

func TestXMLWriteRejectsCharactersOutsideChar(t *testing.T) {
	for _, c := range rigorCodecs() {
		t.Run(c.name, func(t *testing.T) {
			for _, place := range writePlaces {
				for cname, ch := range invalidChars {
					// Alone, and inside a longer value.
					for form, value := range map[string]string{"alone": ch, "inside": "a" + ch + "b"} {
						res := resourceWith(t, c, place, value)
						for wname, write := range writers(c) {
							out, err := write(res)
							if err == nil {
								t.Errorf("%s %s %s %s: no error, wrote %q", place.name, cname, form, wname, out)
								continue
							}
							if !strings.Contains(strings.ToLower(err.Error()), "not allowed in xml") {
								t.Errorf("%s %s %s %s: the error does not carry the mark: %v", place.name, cname, form, wname, err)
							}
						}
					}
				}
			}
		})
	}
}

func TestXMLWriteAcceptsCharAndReadsItBack(t *testing.T) {
	for _, c := range rigorCodecs() {
		t.Run(c.name, func(t *testing.T) {
			for _, place := range writePlaces {
				for cname, ch := range validChars {
					res := resourceWith(t, c, place, ch)
					want, err := c.marshalJSON(res)
					if err != nil {
						t.Fatal(err)
					}
					for wname, write := range writers(c) {
						out, err := write(res)
						if err != nil {
							t.Errorf("%s %s %s: %v", place.name, cname, wname, err)
							continue
						}
						// It comes back equal.
						back, err := c.unmarshalXML(out)
						if err != nil {
							t.Errorf("%s %s %s: reading back: %v\n%s", place.name, cname, wname, err, out)
							continue
						}
						got, _ := c.marshalJSON(back)
						if d := jsonDiff(want, got); d != "" {
							t.Errorf("%s %s %s: the value did not come back equal: %s", place.name, cname, wname, d)
						}
					}
				}
			}
		})
	}
}

// ---------------------------------------------------------------------------
// UnknownResource.RawXML
// ---------------------------------------------------------------------------

type unknownWrite struct {
	name string
	typ  string
	raw  string
	// err is the mark the writing must fail with; empty means it is written.
	err string
}

func unknownWriteCases() []unknownWrite {
	const foo = `<Foo xmlns="{F}"><a value="x"><b/></a></Foo>`
	return []unknownWrite{
		{name: "plain", typ: "Foo", raw: foo},
		{name: "space-and-comments-around", typ: "Foo", raw: " \n<!-- c -->" + foo + "<!-- d -->\n "},
		// Two roots, or text or CDATA before or after the root, were lost without a word.
		{name: "two-roots", typ: "Foo", raw: foo + foo, err: "outside the root element"},
		{name: "text-before", typ: "Foo", raw: "zz" + foo, err: "outside the root element"},
		{name: "cdata-before", typ: "Foo", raw: "<![CDATA[zz]]>" + foo, err: "outside the root element"},
		// Known loss: encoding/xml cannot tell this CDATA from whitespace (golang/go#68293).
		{name: "empty-cdata-before", typ: "Foo", raw: "<![CDATA[]]>" + foo},
		// Known loss: encoding/xml cannot tell this CDATA from whitespace (golang/go#68293).
		{name: "space-cdata-before", typ: "Foo", raw: "<![CDATA[ ]]>" + foo},
		// Known loss: encoding/xml cannot tell this CDATA from whitespace (golang/go#68293).
		{name: "empty-cdata-after", typ: "Foo", raw: foo + "<![CDATA[]]>"},
		// Known loss: encoding/xml cannot tell this CDATA from whitespace (golang/go#68293).
		{name: "space-cdata-after", typ: "Foo", raw: foo + "<![CDATA[ ]]>"},
		{name: "no-break-space-before", typ: "Foo", raw: "\u00a0" + foo, err: "outside the root element"},
		{name: "no-break-space-after", typ: "Foo", raw: foo + "\u00a0", err: "outside the root element"},
		{name: "text-after", typ: "Foo", raw: foo + "zz", err: "outside the root element"},
		// An XSI declaration under any prefix, used or not, also inside the content.
		{name: "unused-xsi-prefix-on-the-root", typ: "Foo", raw: `<Foo xmlns="{F}" xmlns:q="{XSI}"/>`, err: "XMLSchema-instance"},
		{name: "unused-xsi-prefix-in-the-content", typ: "Foo", raw: `<Foo xmlns="{F}"><a><b xmlns:q="{XSI}"/></a></Foo>`, err: "XMLSchema-instance"},
		{name: "other-prefix-in-the-content", typ: "Foo", raw: `<Foo xmlns="{F}"><a><b xmlns:q="urn:zz:q"/></a></Foo>`},
		{name: "cdata-after", typ: "Foo", raw: foo + "<![CDATA[zz]]>", err: "outside the root element"},
		// A root with a prefix is written in the FHIR namespace by default: <Foo xmlns="...">.
		{name: "prefixed-root", typ: "Foo", raw: `<f:Foo xmlns:f="{F}"><f:a value="x"/></f:Foo>`},
		// Type must be the name of the root, and a valid XML name.
		{name: "type-differs-from-the-root", typ: "Bar", raw: foo, err: "does not match"},
		{name: "type-with-a-space", typ: "Fo o", raw: foo, err: "invalid"},
		{name: "type-starting-with-a-digit", typ: "1Foo", raw: foo, err: "invalid"},
		{name: "type-with-a-bracket", typ: "a<b", raw: foo, err: "invalid"},
		// E1 to E5 on the content.
		{name: "root-in-another-namespace", typ: "Foo", raw: `<Foo xmlns="urn:zz:other"/>`, err: "FHIR namespace"},
		{name: "child-in-another-namespace", typ: "Foo", raw: `<Foo xmlns="{F}"><a xmlns="urn:zz:other"/></Foo>`, err: "FHIR namespace"},
		{name: "xsi-declaration", typ: "Foo", raw: `<Foo xmlns="{F}" xmlns:xsi="{XSI}"/>`, err: "XMLSchema-instance"},
		{name: "doctype", typ: "Foo", raw: `<Foo xmlns="{F}"><!DOCTYPE x></Foo>`, err: "directive"},
		// XML 1.0 §2.8 and xml.html §2.6.1: there SHALL be no DTD references, also
		// before or after the root of the captured document.
		{name: "doctype-before-the-root", typ: "Foo", raw: `<!DOCTYPE x><Foo xmlns="{F}"><a/></Foo>`, err: "directive"},
		{name: "doctype-after-the-root", typ: "Foo", raw: `<Foo xmlns="{F}"><a/></Foo><!DOCTYPE x>`, err: "directive"},
		{name: "text-in-the-content", typ: "Foo", raw: `<Foo xmlns="{F}">zz<a/></Foo>`, err: "unexpected text"},
		{name: "xhtml-div-in-the-content", typ: "Foo", raw: `<Foo xmlns="{F}"><div xmlns="{X}"><p>text</p></div></Foo>`},
	}
}

func TestXMLWriteUnknownResourceRawXML(t *testing.T) {
	for _, c := range rigorCodecs() {
		t.Run(c.name, func(t *testing.T) {
			for _, tc := range unknownWriteCases() {
				raw := rigorSub.Replace(tc.raw)
				for wname, write := range writers(c) {
					t.Run(tc.name+"/"+wname, func(t *testing.T) {
						out, err := write(c.newUnknown(tc.typ, raw))
						if tc.err != "" {
							if err == nil {
								t.Fatalf("no error, wrote %s", out)
							}
							if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.err)) {
								t.Errorf("the error does not carry %q: %v", tc.err, err)
							}
							return
						}
						if err != nil {
							t.Fatal(err)
						}
						written, err := orcParse(out)
						if err != nil {
							t.Fatalf("the output is not XML: %v\n%s", err, out)
						}
						root := written.root()
						// The root is in the FHIR namespace, with no prefix.
						if root == nil || root.Name != orcName(fhirNS, tc.typ) {
							t.Fatalf("root %v in %s", root, out)
						}
						if bytes.Contains(out, []byte("f:Foo")) || bytes.Contains(out, []byte("<f:")) {
							t.Errorf("the prefix of the source was kept: %s", out)
						}
						// The tree is the one that was captured.
						source, err := orcParse([]byte(raw))
						if err != nil {
							t.Fatal(err)
						}
						if d := orcDiffNode("", source.root(), root); d != "" {
							t.Errorf("the content changed: %s\n%s", d, out)
						}
					})
				}
			}
		})
	}
}

// TestXMLWriteUnknownResourceCharacters puts a character outside Char, or malformed
// UTF-8, in the raw text (a comment, which is where text may be) and in the raw
// attribute values of an UnknownResource, and expects the writing to refuse it with
// the mark of the writer (contract section 3). The valid ones are the twins.
func TestXMLWriteUnknownResourceCharacters(t *testing.T) {
	forms := map[string]func(ch string) string{
		"attribute-of-the-root":    func(ch string) string { return `<Foo xmlns="{F}" a="x` + ch + `y"/>` },
		"attribute-of-a-child":     func(ch string) string { return `<Foo xmlns="{F}"><a value="x` + ch + `y"/></Foo>` },
		"text-in-a-comment":        func(ch string) string { return `<Foo xmlns="{F}"><!-- x` + ch + `y --><a/></Foo>` },
		"text-in-a-comment-before": func(ch string) string { return `<!-- x` + ch + `y -->` + `<Foo xmlns="{F}"/>` },
	}
	for _, c := range rigorCodecs() {
		t.Run(c.name, func(t *testing.T) {
			for fname, form := range forms {
				for cname, ch := range invalidChars {
					raw := rigorSub.Replace(form(ch))
					for wname, write := range writers(c) {
						out, err := write(c.newUnknown("Foo", raw))
						if err == nil {
							t.Errorf("%s %s %s: no error, wrote %q", fname, cname, wname, out)
						} else if !strings.Contains(strings.ToLower(err.Error()), "not allowed in xml") {
							t.Errorf("%s %s %s: the error does not carry the mark: %v", fname, cname, wname, err)
						}
					}
				}
				for cname, ch := range validChars {
					// A literal CR or LF in an attribute is read as a space; the text is
					// compared only for the characters that survive, so only the write is checked.
					raw := rigorSub.Replace(form(ch))
					for wname, write := range writers(c) {
						if _, err := write(c.newUnknown("Foo", raw)); err != nil {
							t.Errorf("%s %s %s: a valid character was refused: %v", fname, cname, wname, err)
						}
					}
				}
			}
		})
	}
}
