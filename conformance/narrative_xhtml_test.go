package conformance

// Contract 001, sections A (XML to JSON) and B (JSON to XML): the XHTML div of a
// Narrative must cross between formats without losing prefixes, namespaces or the
// shape of the bytes, and must never produce malformed XML.
//
// The expected values come from docs/plans/001-tests.md and are not derived from
// running the library. In the tables, {X} is the XHTML namespace, {F} the FHIR one
// and {L} the xlink one.

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/gofhir/models/r4/v2"
	"github.com/gofhir/models/r4b/v2"
	"github.com/gofhir/models/r5/v2"
)

// ---------------------------------------------------------------------------
// Shared utilities
// ---------------------------------------------------------------------------

// wrapXML wraps the div in a Patient. rootAttrs carries a leading space.
func wrapXML(rootAttrs, div string) string {
	return nsSub.Replace(`<Patient xmlns="{F}"` + rootAttrs + `><text><status value="generated"/>` + div + `</text></Patient>`)
}

// wrapJSON wraps the div in a JSON Patient.
func wrapJSON(div string) []byte {
	b, err := json.Marshal(map[string]any{
		"resourceType": "Patient",
		"text":         map[string]any{"status": "generated", "div": div},
	})
	if err != nil {
		panic(err)
	}
	return b
}

// jsonDiv is a div string found in a JSON document, with its path.
type jsonDiv struct {
	path  string
	value string
}

// jsonDivs returns, in order of appearance, the text.div strings of the document.
func jsonDivs(data []byte) ([]jsonDiv, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	var out []jsonDiv
	if err := walkJSON(dec, "$", "", &out); err != nil {
		return nil, err
	}
	return out, nil
}

func walkJSON(dec *json.Decoder, path, key string, out *[]jsonDiv) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			for dec.More() {
				k, err := dec.Token()
				if err != nil {
					return err
				}
				name, _ := k.(string)
				if err := walkJSON(dec, path+"."+name, name, out); err != nil {
					return err
				}
			}
		case '[':
			for i := 0; dec.More(); i++ {
				if err := walkJSON(dec, fmt.Sprintf("%s[%d]", path, i), key, out); err != nil {
					return err
				}
			}
		}
		_, err := dec.Token() // close
		return err
	case string:
		if key == "div" && strings.HasSuffix(path, ".text.div") {
			*out = append(*out, jsonDiv{path, t})
		}
	}
	return nil
}

// xmlToDivs converts an XML document to JSON and returns all the divs.
func (c codec) xmlToDivs(doc string) ([]jsonDiv, error) {
	res, err := c.unmarshalXML([]byte(doc))
	if err != nil {
		return nil, fmt.Errorf("unmarshal xml: %w", err)
	}
	out, err := c.marshalJSON(res)
	if err != nil {
		return nil, fmt.Errorf("marshal json: %w", err)
	}
	return jsonDivs(out)
}

// xmlToDiv requires exactly one div.
func (c codec) xmlToDiv(doc string) (string, error) {
	divs, err := c.xmlToDivs(doc)
	if err != nil {
		return "", err
	}
	if len(divs) != 1 {
		return "", fmt.Errorf("got %d divs, want 1", len(divs))
	}
	return divs[0].value, nil
}

// jsonToXML converts a JSON document to XML (with or without indentation).
func (c codec) jsonToXML(data []byte, indent bool) ([]byte, error) {
	res, err := c.unmarshalJSON(data)
	if err != nil {
		return nil, fmt.Errorf("unmarshal json: %w", err)
	}
	if indent {
		return c.marshalXMLIndent(res)
	}
	return c.marshalXML(res)
}

// textDivOf extracts the div from a Patient XML produced by the library: what is
// inside <text> starting at "<div", without the outer whitespace.
func textDivOf(out []byte) (string, error) {
	s := string(out)
	i := strings.Index(s, "<text")
	if i < 0 {
		return "", fmt.Errorf("no <text> in %q", shorten(s))
	}
	gt := strings.Index(s[i:], ">")
	j := strings.LastIndex(s, "</text>")
	if gt < 0 || j < 0 || i+gt+1 > j {
		return "", fmt.Errorf("malformed <text> in %q", shorten(s))
	}
	seg := s[i+gt+1 : j]
	k := strings.Index(seg, "<div")
	if k < 0 {
		return "", fmt.Errorf("no <div> in %q", shorten(seg))
	}
	return strings.TrimSpace(seg[k:]), nil
}

// ---------------------------------------------------------------------------
// A. XML to JSON
// ---------------------------------------------------------------------------

type xmlCase struct {
	id        string
	rootAttrs string // extra attributes of the root Patient (with a leading space)
	in        string // the div
	want      string // the JSON div string; "=" means identical to in
	spec      string
}

func (tc xmlCase) expected() string {
	if tc.want == "=" {
		return nsSub.Replace(tc.in)
	}
	return nsSub.Replace(tc.want)
}

// xmlCases are cases X1 to X16 of the contract.
var xmlCases = []xmlCase{
	// X1 — #94; Namespaces in XML 1.0 §3
	{"X1", "", `<div xmlns="{X}" xml:lang="es"><p>hola</p></div>`, "=", "#94"},
	// X2 — #94; rule 5 (the prefix declared by the author is kept)
	{"X2", "", `<div xmlns="{X}" xmlns:xl="{L}"><a xl:href="#x">a</a></div>`, "=", "#94"},
	// X3 — R1-2; rule 5 (the resource's z prefix is not in the div: ns1 is generated)
	{"X3", ` xmlns:z="{L}"`, `<div xmlns="{X}"><a z:href="#x">a</a></div>`,
		`<div xmlns="{X}"><a xmlns:ns1="{L}" ns1:href="#x">a</a></div>`, "R1-2"},
	// X4 — #96; rules 1 and 6
	{"X4", "", `<h:div xmlns:h="{X}"><h:p>x</h:p></h:div>`,
		`<div xmlns="{X}" xmlns:h="{X}"><p>x</p></div>`, "#96"},
	// X5 — #102; rule 8 (literal LF; empty elements keep their shape)
	{"X5", "", "<div xmlns=\"{X}\"><p>a<br/>b 'q' \"d\"\nl</p><a href=\"q\"></a></div>", "=", "#102"},
	// X6 — XML 1.0 §2.11, §3.3.3 (character references are kept)
	{"X6", "", `<div xmlns="{X}"><p title="a&#xA;b&#x9;c&#xD;d">e&#xD;f &amp; &lt; &gt;</p></div>`, "=", "XML 1.0 §2.11, §3.3.3"},
	// X7 — known loss, golang/go#20614 (the correct result would be title="a b")
	{"X7", "", "<div xmlns=\"{X}\"><p title=\"a\nb\">x</p></div>",
		`<div xmlns="{X}"><p title="a&#xA;b">x</p></div>`, "golang/go#20614"},
	// X8 — rule 8 (CDATA is written as escaped text)
	{"X8", "", `<div xmlns="{X}"><p><![CDATA[<a href="q"></a> & x]]></p></div>`,
		`<div xmlns="{X}"><p>&lt;a href="q"&gt;&lt;/a&gt; &amp; x</p></div>`, "regla 8"},
	// X9 — rule 8; xml.html §2.6.1 (PIs are allowed)
	{"X9", "", `<div xmlns="{X}"><!-- c --><?pi data?><p>x</p></div>`, "=", "regla 8"},
	// X10 — rules 3 and 5
	{"X10", "", `<div xmlns="{X}"><svg xmlns="urn:s"><g/></svg><p/></div>`,
		`<div xmlns="{X}"><ns1:svg xmlns:ns1="urn:s"><ns1:g/></ns1:svg><p/></div>`, "reglas 3 y 5"},
	// X11 — rule 2; Namespaces in XML 1.0 §6.2
	{"X11", "", `<div xmlns="{X}"><p xmlns=""><b/></p><i/></div>`, "=", "Namespaces §6.2"},
	// X12 — rule 4 (an attribute in X always carries a prefix)
	{"X12", "", `<h:div xmlns:h="{X}"><h:p h:class="c"/></h:div>`,
		`<div xmlns="{X}" xmlns:h="{X}"><p h:class="c"/></div>`, "regla 4"},
	// X13 — rule 6; Namespaces in XML 1.0 §3 (xmlns:xml is omitted)
	{"X13", "", `<div xmlns="{X}" xmlns:xml="http://www.w3.org/XML/1998/namespace" xml:lang="es">x</div>`,
		`<div xmlns="{X}" xml:lang="es">x</div>`, "regla 6"},
	// X14 — R2-4; rule 5 (a descendant shadows the ns1 prefix)
	{"X14", ` xmlns:z="urn:A"`, `<div xmlns="{X}"><p z:t="1"><q xmlns:ns1="urn:B" z:t="2"/></p></div>`,
		`<div xmlns="{X}"><p xmlns:ns1="urn:A" ns1:t="1"><q xmlns:ns1="urn:B" xmlns:ns2="urn:A" ns2:t="2"/></p></div>`, "R2-4"},
	// X15 — R1-3; rules 1, 3 and 6
	{"X15", "", `<h:div xmlns:h="{X}" xmlns="urn:o"><h:p/><q/></h:div>`,
		`<div xmlns="{X}" xmlns:h="{X}"><p/><ns1:q xmlns:ns1="urn:o"/></div>`, "R1-3"},
	// X16 — rule 5: the generated-prefix counter never goes down, so c gets ns2
	{"X16", "", `<div xmlns="{X}"><p><a xmlns="urn:A"><b xmlns="urn:B"/></a></p><c xmlns="urn:C"/></div>`,
		`<div xmlns="{X}"><p><ns1:a xmlns:ns1="urn:A"><ns2:b xmlns:ns2="urn:B"/></ns1:a></p><ns2:c xmlns:ns2="urn:C"/></div>`, "rule 5"},
}

func TestNarrativeXMLToJSON(t *testing.T) {
	for _, c := range codecs() {
		for _, tc := range xmlCases {
			t.Run(c.name+"/"+tc.id, func(t *testing.T) {
				doc := wrapXML(tc.rootAttrs, tc.in)
				got, err := c.xmlToDiv(doc)
				if err != nil {
					t.Fatalf("%s: %v", tc.spec, err)
				}
				if want := tc.expected(); got != want {
					t.Errorf("%s:\n got  %q\n want %q", tc.spec, got, want)
				}
			})
		}
	}
}

// XE1 to XE3: inputs that must produce an error.
func TestNarrativeXMLToJSONErrors(t *testing.T) {
	cases := []struct{ id, in, spec string }{
		// XE1 — R2-2; json.html §2.6.2.4 (without xmlns the div stays in the FHIR
		// namespace)
		{"XE1", `<div><p>x</p></div>`, "R2-2"},
		// XE2 — R2-2
		{"XE2", `<div xmlns="urn:o">x</div>`, "R2-2"},
		// XE3 — R2-3; XML 1.0 §2.6 (the XML declaration is not a valid PI in content)
		{"XE3a", `<div xmlns="{X}"><?xml version="1.0"?>x</div>`, "R2-3"},
		{"XE3b", `<div xmlns="{X}"><?XmL a?>x</div>`, "R2-3"},
		// XE4 — Namespaces §6.3 (two prefixes for the same URI: repeated attribute)
		// XE5 to XE7 — XML 1.0 §2.2 (Char in comments and PIs, which encoding/xml
		// does not check) and a prefix bound to the URI "xmlns" (Name.Space
		// becomes ambiguous)
		{"XE5", "<div xmlns=\"{X}\"><!-- \x01 --></div>", "XML 1.0 §2.2"},
		{"XE6", "<div xmlns=\"{X}\"><?pi \x01?></div>", "XML 1.0 §2.2"},
		{"XE7", `<div xmlns="{X}" xmlns:a="xmlns"><p a:t="1">x</p></div>`, "Namespaces §3"},
		// XE8 — Namespaces §3 (NCName: a local name cannot start with a digit; found by fuzzing)
		{"XE8", `<h:div xmlns:h="{X}"><h:0/></h:div>`, "Namespaces §3"},
		// XE9 — Namespaces §3 (a declared prefix is an NCName); the XML to JSON result has to be
		// something JSON to XML accepts
		{"XE9a", `<div xmlns="{X}" xmlns:0x="urn:a"><p/></div>`, "Namespaces §3"},
		{"XE9b", `<div xmlns="{X}" xmlns:-x="urn:a"><p/></div>`, "Namespaces §3"},
		{"XE4", `<div xmlns="{X}" xmlns:a="urn:A" xmlns:b="urn:A"><p a:t="1" b:t="2"/></div>`, "Namespaces §6.3"},
	}
	for _, c := range codecs() {
		for _, tc := range cases {
			t.Run(c.name+"/"+tc.id, func(t *testing.T) {
				got, err := c.xmlToDivs(wrapXML("", tc.in))
				if err == nil {
					t.Errorf("%s: no error, got divs %v", tc.spec, got)
				}
			})
		}
	}
}

// Nesting: the X1 and X4 div inside contained and Bundle.entry.resource
// produces the same string.
func TestNarrativeXMLToJSONNested(t *testing.T) {
	inner := func(div string) string {
		return `<Patient><text><status value="generated"/>` + div + `</text></Patient>`
	}
	for _, c := range codecs() {
		for _, tc := range xmlCases {
			if tc.id != "X1" && tc.id != "X4" {
				continue
			}
			contained := nsSub.Replace(`<Patient xmlns="{F}"><contained>` + inner(tc.in) + `</contained></Patient>`)
			bundle := nsSub.Replace(`<Bundle xmlns="{F}"><type value="collection"/><entry><resource>` + inner(tc.in) + `</resource></entry></Bundle>`)
			for name, doc := range map[string]string{"contained": contained, "bundle": bundle} {
				t.Run(c.name+"/"+tc.id+"/"+name, func(t *testing.T) {
					divs, err := c.xmlToDivs(doc)
					if err != nil {
						t.Fatal(err)
					}
					if len(divs) != 1 {
						t.Fatalf("got %d divs, want 1", len(divs))
					}
					if want := tc.expected(); divs[0].value != want {
						t.Errorf("at %s:\n got  %q\n want %q", divs[0].path, divs[0].value, want)
					}
				})
			}
		}
	}
}

// Unknown resource: XML to model to XML stays well-formed (O2) and the document
// tree is the input one (O1).
func TestNarrativeUnknownResourceXML(t *testing.T) {
	doc := nsSub.Replace(`<Bundle xmlns="{F}"><type value="collection"/><entry><resource>` +
		`<NotARealResource><text><status value="generated"/>` +
		`<div xmlns="{X}" xml:lang="es" xmlns:xl="{L}"><a xl:href="#">a</a></div>` +
		`</text></NotARealResource></resource></entry></Bundle>`)
	want, err := treeOf([]byte(doc), treeOpts{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range codecs() {
		t.Run(c.name, func(t *testing.T) {
			res, err := c.unmarshalXML([]byte(doc))
			if err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			out, err := c.marshalXML(res)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if err := wellFormed(out); err != nil {
				t.Errorf("O2: %v\n%s", err, out)
			}
			got, err := treeOf(out, treeOpts{})
			if err != nil {
				t.Fatalf("output does not parse: %v\n%s", err, out)
			}
			if d := treeDiff(want, got); d != "" {
				t.Errorf("O1: %s\n%s", d, out)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Decoder contract (concrete types, without going through UnmarshalResourceXML)
// ---------------------------------------------------------------------------

// patientDivDecoders decodes a Patient with the given decoder and returns its div.
var patientDivDecoders = map[string]func(*xml.Decoder) (string, error){
	"r4": func(d *xml.Decoder) (string, error) {
		var p r4.Patient
		if err := d.Decode(&p); err != nil {
			return "", err
		}
		return divOrErr(p.Text != nil && p.Text.Div != nil, func() string { return *p.Text.Div })
	},
	"r4b": func(d *xml.Decoder) (string, error) {
		var p r4b.Patient
		if err := d.Decode(&p); err != nil {
			return "", err
		}
		return divOrErr(p.Text != nil && p.Text.Div != nil, func() string { return *p.Text.Div })
	},
	"r5": func(d *xml.Decoder) (string, error) {
		var p r5.Patient
		if err := d.Decode(&p); err != nil {
			return "", err
		}
		return divOrErr(p.Text != nil && p.Text.Div != nil, func() string { return *p.Text.Div })
	},
}

func divOrErr(ok bool, get func() string) (string, error) {
	if !ok {
		return "", fmt.Errorf("decoded Patient has no text.div")
	}
	return get(), nil
}

// replayTokens replays already-read tokens without going through bytes: a custom
// TokenReader does not give reliable offsets.
type replayTokens struct {
	toks []xml.Token
	i    int
}

func (r *replayTokens) Token() (xml.Token, error) {
	if r.i >= len(r.toks) {
		return nil, io.EOF
	}
	t := r.toks[r.i]
	r.i++
	return t, nil
}

func collectTokens(t *testing.T, doc string) *replayTokens {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(doc))
	var toks []xml.Token
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return &replayTokens{toks: toks}
		}
		if err != nil {
			t.Fatalf("tokenizing: %v", err)
		}
		toks = append(toks, xml.CopyToken(tok))
	}
}

func TestNarrativeDecoderContract(t *testing.T) {
	byID := map[string]xmlCase{}
	for _, tc := range xmlCases {
		byID[tc.id] = tc
	}
	x5 := byID["X5"]

	for _, c := range codecs() {
		decode := patientDivDecoders[c.name]

		// A reader that is not an io.ByteReader: X5 gives the same result.
		t.Run(c.name+"/not-a-bytereader", func(t *testing.T) {
			doc := wrapXML(x5.rootAttrs, x5.in)
			dec := xml.NewDecoder(iotest.OneByteReader(strings.NewReader(doc)))
			got, err := decode(dec)
			if err != nil {
				t.Fatal(err)
			}
			if want := x5.expected(); got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})

		// A TokenReader that does not read bytes: empty elements come out as <x></x>.
		t.Run(c.name+"/token-reader", func(t *testing.T) {
			doc := wrapXML(x5.rootAttrs, x5.in)
			dec := xml.NewTokenDecoder(collectTokens(t, doc))
			got, err := decode(dec)
			if err != nil {
				t.Fatal(err)
			}
			want := strings.Replace(x5.expected(), "<br/>", "<br></br>", 1)
			if got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})

		// Strict=false: X1, X4 and X12 give the table's namespaces; empty ones
		// come out as <x></x>.
		for _, id := range []string{"X1", "X4", "X12"} {
			tc := byID[id]
			t.Run(c.name+"/non-strict/"+id, func(t *testing.T) {
				doc := wrapXML(tc.rootAttrs, tc.in)
				dec := xml.NewDecoder(strings.NewReader(doc))
				dec.Strict = false
				got, err := decode(dec)
				if err != nil {
					t.Fatal(err)
				}
				want := strings.NewReplacer("<p/>", "<p></p>", `<p h:class="c"/>`, `<p h:class="c"></p>`).Replace(tc.expected())
				if got != want {
					t.Errorf("got %q, want %q", got, want)
				}
			})
		}
	}
}

// ---------------------------------------------------------------------------
// B. JSON to XML
// ---------------------------------------------------------------------------

type jsonCase struct {
	id   string
	div  string
	want string // the expected div in the output XML
	spec string
}

// jsonCases are J1 to J8 (the J3 cases carry their variant on the root).
var jsonCases = []jsonCase{
	// J1 — #95
	{"J1", `<div xmlns="{X}" xml:lang="es" lang="es">hola</div>`, "=", "#95"},
	// J2 — R2-2 (compatibility: without xmlns the XHTML one is added)
	{"J2", `<div>x</div>`, `<div xmlns="{X}">x</div>`, "R2-2"},
	// J3 — R2-1 (literal LF and TAB inside the attribute, as is)
	{"J3-child", "<div xmlns=\"{X}\"><p title=\"a\nb\tc\">x</p></div>", "=", "R2-1"},
	{"J3-root", "<div xmlns=\"{X}\" title=\"a\nb\tc\">x</div>", "=", "R2-1"},
	// J4 — R3-3 (the outer whitespace is dropped)
	{"J4", "<div xmlns=\"{X}\">x</div>\n  ", `<div xmlns="{X}">x</div>`, "R3-3"},
	// J5 — R1-6 (<a></a> is not self-closed)
	{"J5", `<div xmlns="{X}"><!-- </div> --><a href="q"></a></div>`, "=", "R1-6"},
	// J6 — R3-2
	{"J6", `<div title=">" xmlns="{X}"><a href="q"></a></div>`, "=", "R3-2"},
	// J7 — R3-2
	{"J7", `<div xmlns="{X}"><![CDATA[<a href="q"></a>]]></div>`, "=", "R3-2"},
	// J8 — R3-2 (LF and CR inside the opening tag)
	{"J8-lf", "<div\nxmlns=\"{X}\"><a href=\"q\"></a></div>", "=", "R3-2"},
	{"J8-cr", "<div\rxmlns=\"{X}\"><a href=\"q\"></a></div>", "=", "R3-2"},
}

func (tc jsonCase) expected() string {
	if tc.want == "=" {
		return nsSub.Replace(tc.div)
	}
	return nsSub.Replace(tc.want)
}

func TestNarrativeJSONToXML(t *testing.T) {
	for _, c := range codecs() {
		for _, tc := range jsonCases {
			for _, indent := range []bool{false, true} {
				mode := "compact"
				if indent {
					mode = "indent"
				}
				t.Run(c.name+"/"+tc.id+"/"+mode, func(t *testing.T) {
					out, err := c.jsonToXML(wrapJSON(nsSub.Replace(tc.div)), indent)
					if err != nil {
						t.Fatalf("%s: %v", tc.spec, err)
					}
					if err := wellFormed(out); err != nil {
						t.Errorf("O2: %v\n%s", err, out)
					}
					got, err := textDivOf(out)
					if err != nil {
						t.Fatal(err)
					}
					if want := tc.expected(); got != want {
						t.Errorf("%s:\n got  %q\n want %q", tc.spec, got, want)
					}
				})
			}
		}
	}
}

// JE1 to JE15: the JSON is rejected before producing XML.
func TestNarrativeJSONToXMLErrors(t *testing.T) {
	cases := []struct{ id, div, spec string }{
		{"JE1", `<div xmlns="{X}">x</div><evil/>`, "#97"},
		{"JE2", `<div xmlns="{X}">x</div>texto`, "#97"},
		{"JE3", `<h:div xmlns:h="{X}">x</h:div>`, "R3-1"},
		{"JE4", `<div xmlns="">x</div>`, "R3-1"},
		{"JE5", `<div xmlns="urn:o">x</div>`, "R2-2"},
		{"JE6", `<?xml version="1.0"?><div xmlns="{X}">x</div>`, "R3-3"},
		{"JE7", `<!DOCTYPE div><div xmlns="{X}">x</div>`, "R3-3"},
		{"JE8", "\uFEFF<div xmlns=\"{X}\">x</div>", "R3-3"},
		{"JE9", `<div xmlns="{X}">&nbsp;</div>`, "R3-3; narrative.html"},
		{"JE10", `<div xmlns="{X}"><?xml version="1.0"?></div>`, "R2-3"},
		{"JE11", `<div xmlns="{X}" xmlns:p="">x</div>`, "Namespaces 1.0 §3"},
		{"JE12", `<div xmlns="{X}" xmlns:a="urn:A" xmlns:b="urn:A"><p a:t="1" b:t="2"/></div>`, "Namespaces §6.3"},
		{"JE13", `<div xmlns="{X}"><p q:t="1"/></div>`, "Namespaces §3"},
		{"JE14", `<div xmlns="{X}" lang="a" lang="b">x</div>`, "XML 1.0 §3.1"},
		{"JE15", `<p xmlns="{X}">x</p>`, "json.html §2.6.2.4"},
		{"JE16", `<div xmlns="{X}">a]]>b</div>`, "XML 1.0 §2.4 (]]> literal en el texto)"},
		{"JE17", ``, "json.html §2.6.2; narrative.html (string vacío)"},
		{"JE19", "<div xmlns=\"{X}\"><!-- a\x01 --></div>", "XML 1.0 §2.2 (comentario)"},
		{"JE20", "<div xmlns=\"{X}\"><?pi a\x01?></div>", "XML 1.0 §2.2 (PI)"},
		{"JE21", `<div xmlns="{X}"><p>&#xD800;</p></div>`, "XML 1.0 §4.1 (referencia a un sustituto, golang/go#69503)"},
		{"JE22", `<div xmlns="{X}"><p title="&#57343;">x</p></div>`, "XML 1.0 §4.1 (referencia decimal a un sustituto)"},
		{"JE23", `<div xmlns="{X}" xmlns:a="xmlns"><p a:t="1"/></div>`, "Namespaces §3 (prefijo ligado a la URI xmlns)"},
		{"JE24", `<div xmlns="{X}"><h:0 xmlns:h="urn:h"/></div>`, "Namespaces §3 (NCName)"},
		{"JE18", `<div xmlns="{X}">x</div><div xmlns="{X}">y</div>`, "json.html §2.6.2.4 (una sola raíz)"},
	}
	for _, c := range codecs() {
		for _, tc := range cases {
			t.Run(c.name+"/"+tc.id, func(t *testing.T) {
				out, err := c.jsonToXML(wrapJSON(nsSub.Replace(tc.div)), false)
				if err == nil {
					t.Errorf("%s: no error, produced %s", tc.spec, shorten(string(out)))
				}
			})
		}
	}
}

// JE9 (positive): character references and the five XML entities are
// accepted.
func TestNarrativeJSONToXMLAcceptsXMLEntities(t *testing.T) {
	for _, c := range codecs() {
		for _, ent := range []string{"&#160;", "&amp;", "&lt;", "&gt;", "&quot;", "&apos;"} {
			t.Run(c.name+"/"+strings.Trim(ent, "&;"), func(t *testing.T) {
				div := `<div xmlns="` + xhtmlNS + `">` + ent + `</div>`
				out, err := c.jsonToXML(wrapJSON(div), false)
				if err != nil {
					t.Fatalf("JE9 (accepted entity): %v", err)
				}
				if err := wellFormed(out); err != nil {
					t.Errorf("O2: %v", err)
				}
				got, err := textDivOf(out)
				if err != nil {
					t.Fatal(err)
				}
				if got != div {
					t.Errorf("got %q, want %q", got, div)
				}
			})
		}
	}
}

// ---------------------------------------------------------------------------
// E. Metamorphic
// ---------------------------------------------------------------------------

// X4 with a prefix and its prefix-less pair give the same JSON. The pair declares
// xmlns:h like X4, because rule 6 keeps the author's declarations.
func TestNarrativeMetamorphicPrefixedEqualsUnprefixed(t *testing.T) {
	prefixed := `<h:div xmlns:h="{X}"><h:p>x</h:p></h:div>`
	plain := `<div xmlns="{X}" xmlns:h="{X}"><p>x</p></div>`
	for _, c := range codecs() {
		t.Run(c.name, func(t *testing.T) {
			a, err := c.xmlToDiv(wrapXML("", prefixed))
			if err != nil {
				t.Fatal(err)
			}
			b, err := c.xmlToDiv(wrapXML("", plain))
			if err != nil {
				t.Fatal(err)
			}
			if a != b {
				t.Errorf("prefixed %q != unprefixed %q", a, b)
			}
		})
	}
}

// Reordering the input attributes does not change the O1 tree of the output.
func TestNarrativeMetamorphicAttributeOrder(t *testing.T) {
	attrs := []string{`a="1"`, `xml:lang="es"`, `z:t="3"`, `title="x y"`}
	var perms [][]string
	var permute func(prefix, rest []string)
	permute = func(prefix, rest []string) {
		if len(rest) == 0 {
			perms = append(perms, append([]string(nil), prefix...))
			return
		}
		for i := range rest {
			next := append(append([]string(nil), rest[:i]...), rest[i+1:]...)
			permute(append(prefix, rest[i]), next)
		}
	}
	permute(nil, attrs)

	for _, c := range codecs() {
		t.Run(c.name, func(t *testing.T) {
			var ref []string
			for _, p := range perms {
				div := `<div xmlns="{X}"><p ` + strings.Join(p, " ") + `>x</p></div>`
				got, err := c.xmlToDiv(wrapXML(` xmlns:z="urn:Z"`, div))
				if err != nil {
					t.Fatalf("%v: %v", p, err)
				}
				tree, err := treeOf([]byte(got), treeOpts{})
				if err != nil {
					t.Fatalf("output %q does not parse: %v", got, err)
				}
				if ref == nil {
					ref = tree
					continue
				}
				if d := treeDiff(ref, tree); d != "" {
					t.Errorf("order %v changed the tree: %s", p, d)
				}
			}
		})
	}
}

// The same div in R4, R4B and R5 gives the same string.
func TestNarrativeMetamorphicSameAcrossVersions(t *testing.T) {
	cs := codecs()
	for _, tc := range xmlCases {
		t.Run(tc.id, func(t *testing.T) {
			doc := wrapXML(tc.rootAttrs, tc.in)
			ref, err := cs[0].xmlToDiv(doc)
			if err != nil {
				t.Fatalf("%s: %v", cs[0].name, err)
			}
			for _, c := range cs[1:] {
				got, err := c.xmlToDiv(doc)
				if err != nil {
					t.Fatalf("%s: %v", c.name, err)
				}
				if got != ref {
					t.Errorf("%s gives %q, %s gives %q", c.name, got, cs[0].name, ref)
				}
			}
		})
	}
}

// JE16 (positive): ]]&gt; and a CDATA with ]] are accepted; they are not a literal ]]>.
func TestNarrativeJSONToXMLAcceptsCDataLookalikes(t *testing.T) {
	for _, c := range codecs() {
		for _, body := range []string{"a ]]&gt; b", "<![CDATA[a ]] b]]>", "<![CDATA[a]]]]><![CDATA[>b]]>"} {
			t.Run(c.name+"/"+body, func(t *testing.T) {
				div := `<div xmlns="` + xhtmlNS + `">` + body + `</div>`
				out, err := c.jsonToXML(wrapJSON(div), false)
				if err != nil {
					t.Fatalf("JE16 (accepted): %v", err)
				}
				if err := wellFormed(out); err != nil {
					t.Errorf("O2: %v\n%s", err, out)
				}
				if got, err := textDivOf(out); err != nil || got != div {
					t.Errorf("JE16: div changed: %q (%v)", got, err)
				}
			})
		}
	}
}

// Any encoder: the div comes out as is with xml.Marshal and with a custom
// xml.Encoder (compact or indented), not only with MarshalResourceXML. The parent's
// content is not indented, but the div and its surroundings arrive intact.
func TestNarrativeAnyEncoder(t *testing.T) {
	encoders := map[string]func(v any) ([]byte, error){
		"xml.Marshal": func(v any) ([]byte, error) { return xml.Marshal(v) },
		"encoder": func(v any) ([]byte, error) {
			var buf bytes.Buffer
			enc := xml.NewEncoder(&buf)
			if err := enc.Encode(v); err != nil {
				return nil, err
			}
			return buf.Bytes(), enc.Flush()
		},
		"encoder-indent": func(v any) ([]byte, error) {
			var buf bytes.Buffer
			enc := xml.NewEncoder(&buf)
			enc.Indent("", "  ")
			if err := enc.Encode(v); err != nil {
				return nil, err
			}
			return buf.Bytes(), enc.Flush()
		},
	}
	for _, c := range codecs() {
		for _, tc := range jsonCases {
			for name, enc := range encoders {
				t.Run(c.name+"/"+tc.id+"/"+name, func(t *testing.T) {
					res, err := c.unmarshalJSON(wrapJSON(nsSub.Replace(tc.div)))
					if err != nil {
						t.Fatal(err)
					}
					out, err := enc(res)
					if err != nil {
						t.Fatalf("%s: %v", tc.spec, err)
					}
					if err := wellFormed(out); err != nil {
						t.Errorf("O2: %v\n%s", err, out)
					}
					got, err := textDivOf(out)
					if err != nil {
						t.Fatal(err)
					}
					if want := tc.expected(); got != want {
						t.Errorf("%s:\n got  %q\n want %q", tc.spec, got, want)
					}
				})
			}
		}
	}
}

// Known loss, golang/go#69503: encoding/xml replaces a reference to a surrogate
// with U+FFFD without error, so XML to JSON can no longer reject it.
// The test pins the behavior: if the library fixes it, the ADR must be revisited.
func TestNarrativeXMLSurrogateReferenceIsAKnownLoss(t *testing.T) {
	for _, c := range codecs() {
		t.Run(c.name, func(t *testing.T) {
			divs, err := c.xmlToDivs(wrapXML("", `<div xmlns="`+xhtmlNS+`"><p>&#xD800;</p></div>`))
			if err != nil || len(divs) != 1 || !strings.Contains(divs[0].value, "\uFFFD") {
				t.Errorf("expected the surrogate to come out as U+FFFD (golang/go#69503), got %q, %v", divs, err)
			}
		})
	}
}

// An unknown resource with a prefixed attribute on the root is written and read
// back without accumulating declarations: the output is stable from the first
// pass and well-formed on each one.
func TestNarrativeUnknownResourceRootAttributesRoundTrip(t *testing.T) {
	doc := nsSub.Replace(`<Bundle xmlns="{F}" xmlns:z="urn:z"><type value="collection"/><entry><resource>` +
		`<FooBar z:a="1" xml:lang="es"><x z:b="2"/></FooBar></resource></entry></Bundle>`)
	for _, c := range codecs() {
		t.Run(c.name, func(t *testing.T) {
			in := []byte(doc)
			var outs []string
			for pass := 1; pass <= 3; pass++ {
				res, err := c.unmarshalXML(in)
				if err != nil {
					t.Fatalf("pass %d: unmarshal: %v\n%s", pass, err, in)
				}
				out, err := c.marshalXML(res)
				if err != nil {
					t.Fatalf("pass %d: marshal: %v", pass, err)
				}
				if err := wellFormed(out); err != nil {
					t.Fatalf("pass %d: O2: %v\n%s", pass, err, out)
				}
				outs = append(outs, string(out))
				in = out
			}
			if outs[1] != outs[0] || outs[2] != outs[1] {
				t.Errorf("not byte-stable after the first pass:\n1: %s\n2: %s\n3: %s", outs[0], outs[1], outs[2])
			}
		})
	}
}

// The text of a comment outside the narrative is not markup: it is not rewritten.
func TestNarrativeCommentOutsideNarrativeIsNotRewritten(t *testing.T) {
	const comment = `<!-- <a b="c"></a> -->`
	doc := nsSub.Replace(`<Bundle xmlns="{F}"><type value="collection"/><entry><resource>` +
		`<FooBar>` + comment + `<?pi <a b="c"></a>?><x a="1"></x></FooBar></resource></entry></Bundle>`)
	for _, c := range codecs() {
		t.Run(c.name, func(t *testing.T) {
			res, err := c.unmarshalXML([]byte(doc))
			if err != nil {
				t.Fatal(err)
			}
			out, err := c.marshalXML(res)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(out), comment+`<?pi <a b="c"></a>?>`) {
				t.Errorf("comment or PI rewritten:\n%s", out)
			}
			if !strings.Contains(string(out), `<x a="1"/>`) {
				t.Errorf("markup outside comments should still collapse:\n%s", out)
			}
		})
	}
}

// Scale: the work is linear (or nearly) in the number of prefixes and attributes.
// With linear lookups per prefix and pairwise attribute comparison, 4000
// prefixes declared outside the div and used inside took 17 s, and 80000
// attributes 12 s. The bound is deliberately loose: the linear path takes tens
// of milliseconds, and the 1 s bound leaves more than ten times of margin on a
// slow machine without letting a quadratic regression through.
func TestNarrativeScaling(t *testing.T) {
	const prefixes, attrs = 4000, 80000
	var decl, use, plain strings.Builder
	for i := 0; i < prefixes; i++ {
		fmt.Fprintf(&decl, ` xmlns:p%d="urn:u%d"`, i, i)
		fmt.Fprintf(&use, ` p%d:a="1"`, i)
	}
	for i := 0; i < attrs; i++ {
		fmt.Fprintf(&plain, ` a%d="1"`, i)
	}
	prefixed := wrapXML(decl.String(), `<div xmlns="{X}"><p`+use.String()+`/></div>`)
	plainDoc := wrapXML("", `<div xmlns="{X}"><p`+plain.String()+`/></div>`)
	plainDiv := `<div xmlns="` + xhtmlNS + `"><p` + plain.String() + `/></div>`

	within := func(name string, f func() error) {
		t.Helper()
		start := time.Now()
		if err := f(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if d := time.Since(start); d > time.Second {
			t.Errorf("%s took %v, want under 1s", name, d)
		}
	}
	// F1: ns2…nsN are the author's, and each sibling declares its own ns1. Lowering
	// the generated-prefix counter when ns1 went out of scope made every sibling
	// rescan ns1…nsN.
	var f1 strings.Builder
	f1.WriteString(`<div xmlns="{X}"`)
	for i := 2; i <= 6000; i++ {
		fmt.Fprintf(&f1, ` xmlns:ns%d="urn:n%d"`, i, i)
	}
	f1.WriteString(`>`)
	for i := 0; i < 6000; i++ {
		f1.WriteString(`<b xmlns:ns1="urn:z"><c xmlns="urn:f"/></b>`)
	}
	f1.WriteString(`</div>`)
	shape1 := wrapXML("", f1.String())

	// F2: every prefix is declared for urn:U, then rebound to urn:V in a child; the
	// lookup for urn:U used to walk all the hidden bindings for each of the elements.
	var f2 strings.Builder
	f2.WriteString(`<div xmlns="{X}"`)
	for i := 0; i < 5000; i++ {
		fmt.Fprintf(&f2, ` xmlns:p%d="urn:U"`, i)
	}
	f2.WriteString(`><c`)
	for i := 0; i < 5000; i++ {
		fmt.Fprintf(&f2, ` xmlns:p%d="urn:V"`, i)
	}
	f2.WriteString(`>`)
	for i := 0; i < 5000; i++ {
		f2.WriteString(`<e xmlns="urn:U"/>`)
	}
	f2.WriteString(`</c></div>`)
	shape2 := wrapXML("", f2.String())

	for _, c := range codecs() {
		within(c.name+" author-declared ns2..nsN with sibling ns1, XML to JSON", func() error {
			_, err := c.xmlToDivs(shape1)
			return err
		})
		within(c.name+" shadowed prefixes, XML to JSON", func() error {
			_, err := c.xmlToDivs(shape2)
			return err
		})
		within(c.name+" declared prefixes, XML to JSON", func() error {
			_, err := c.xmlToDivs(prefixed)
			return err
		})
		within(c.name+" plain attributes, XML to JSON", func() error {
			_, err := c.xmlToDivs(plainDoc)
			return err
		})
		within(c.name+" plain attributes, JSON to XML", func() error {
			_, err := c.jsonToXML(wrapJSON(plainDiv), false)
			return err
		})
	}
}

// A div with a prefix inside an unknown resource is still a narrative: an empty
// element in it is not collapsed.
func TestNarrativePrefixedDivInUnknownResourceIsProtected(t *testing.T) {
	doc := nsSub.Replace(`<Bundle xmlns="{F}"><type value="collection"/><entry><resource>` +
		`<FooBar><text><h:div xmlns:h="{X}"><a xmlns="" href="x"></a></h:div></text></FooBar>` +
		`</resource></entry></Bundle>`)
	for _, c := range codecs() {
		t.Run(c.name, func(t *testing.T) {
			res, err := c.unmarshalXML([]byte(doc))
			if err != nil {
				t.Fatal(err)
			}
			out, err := c.marshalXML(res)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(out), `<a xmlns="" href="x"></a>`) {
				t.Errorf("the empty element in the narrative was collapsed:\n%s", out)
			}
		})
	}
}

// XML 1.0 §2.3: names follow the NameStartChar and NameChar productions exactly.
// Valid ones are accepted as elements and as attributes in both directions; invalid
// ones are rejected in both.
func TestNarrativeNameProductions(t *testing.T) {
	// U+203F is a NameChar too, but encoding/xml's own tables reject it, so it is
	// left out: the decoder fails before this code sees it.
	valid := []string{"é", "\u3007", "\u2180", "a\u00b7b", "a.b", "_x", "a-1", "a\u0301"}
	invalid := []string{"0x", "-x", ".x", "\u0301a", "\u00b7a"}
	forms := func(name string) []string {
		return []string{
			`<div xmlns="` + xhtmlNS + `"><` + name + `/></div>`,
			`<div xmlns="` + xhtmlNS + `"><p ` + name + `="1"/></div>`,
		}
	}
	for _, c := range codecs() {
		for _, name := range valid {
			for _, div := range forms(name) {
				t.Run(c.name+"/valid/"+name, func(t *testing.T) {
					if _, err := c.xmlToDivs(wrapXML("", div)); err != nil {
						t.Errorf("XML to JSON rejected %q: %v", div, err)
					}
					if _, err := c.jsonToXML(wrapJSON(div), false); err != nil {
						t.Errorf("JSON to XML rejected %q: %v", div, err)
					}
				})
			}
		}
		for _, name := range invalid {
			for _, div := range forms(name) {
				t.Run(c.name+"/invalid/"+name, func(t *testing.T) {
					if divs, err := c.xmlToDivs(wrapXML("", div)); err == nil {
						t.Errorf("XML to JSON accepted %q: %v", div, divs)
					}
					if _, err := c.jsonToXML(wrapJSON(div), false); err == nil {
						t.Errorf("JSON to XML accepted %q", div)
					}
				})
			}
		}
	}
}
