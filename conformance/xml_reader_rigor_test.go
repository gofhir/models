package conformance

// Hand-written cases of the XML reader rigor (plan 002, contract 002-tests.md,
// sections 3 to 5). Every case runs for R4, R4B and R5. A negative case has a
// positive twin that differs only in what the rule looks at, so an error with
// another cause does not pass: the test also demands the mark of its rule in the
// message.
//
// The expected values come from the specification and from the input text, never
// from running the library:
//
//   - FHIR XML, R4 and R4B http://hl7.org/fhir/R4/xml.html (section 2.6.1 and
//     2.6.1.1), R5 http://hl7.org/fhir/R5/xml.html (2.1.6.3 and 2.1.6.3.4), read on
//     17-12-2026: elements in the FHIR namespace and XHTML only, no xsi, no DTD,
//     processing instructions not to be included, UTF-8, elements in the order of
//     the definition, unknown elements may be ignored.
//   - XML 1.0 (https://www.w3.org/TR/xml/), sections 2.1 (document), 2.2 (Char),
//     2.3 (S: space, TAB, CR, LF), 3.1.
//   - Namespaces in XML 1.0 (https://www.w3.org/TR/xml-names/), section 6.
//
// An offset is found by searching the tag in the input text (the byte after its
// '>'), a line and a column are derived from the offset (see orcLineCol, checked
// against the decoder in the oracle tests).

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

var rigorSub = strings.NewReplacer("{F}", fhirNS, "{X}", xhtmlNS, "{XSI}", xsiNS, "{XML}", xmlNS)

// wantIssue is an expected finding. The offset is the end of the Nth occurrence of
// Tag in the input (Nth defaults to 1). Line and Col, when not zero, are written by
// hand and checked against the derivation.
type wantIssue struct {
	Kind     string
	Location string
	Tag      string
	Nth      int
	Line     int
	Col      int
}

type rigorCase struct {
	name string
	doc  string // {F}, {X}, {XSI} and {XML} are replaced
	only string // restrict to one version ("r5")
	// err is the mark an error must carry (compared without case); empty means no error.
	err    string
	issues []wantIssue
	// json, when not empty, is the resource the document must read as. It is written
	// by hand.
	json string
}

func pat(inner string) string { return `<Patient xmlns="{F}">` + inner + `</Patient>` }

func negTwin(name, mark, neg, twin string) []rigorCase {
	return []rigorCase{
		{name: name + "/negative", doc: neg, err: mark},
		{name: name + "/twin", doc: twin},
	}
}

func concat(lists ...[]rigorCase) []rigorCase {
	var out []rigorCase
	for _, l := range lists {
		out = append(out, l...)
	}
	return out
}

func nthIndexEnd(doc, tag string, n int) int {
	if n == 0 {
		n = 1
	}
	from, end := 0, -1
	for i := 0; i < n; i++ {
		j := strings.Index(doc[from:], tag)
		if j < 0 {
			return -1
		}
		end = from + j + len(tag)
		from = end
	}
	return end
}

func expectedIssues(t *testing.T, doc string, want []wantIssue) []xmlIssue {
	t.Helper()
	var out []xmlIssue
	for _, w := range want {
		end := nthIndexEnd(doc, rigorSub.Replace(w.Tag), w.Nth)
		if end < 0 {
			t.Fatalf("test bug: tag %q (occurrence %d) not in the input", w.Tag, w.Nth)
		}
		line, col := orcLineCol([]byte(doc), int64(end))
		if (w.Line != 0 && w.Line != line) || (w.Col != 0 && w.Col != col) {
			t.Fatalf("test bug: %q is at %d:%d, the case says %d:%d", w.Tag, line, col, w.Line, w.Col)
		}
		out = append(out, xmlIssue{Kind: w.Kind, Location: rigorSub.Replace(w.Location), Offset: int64(end), Line: line, Column: col})
	}
	return out
}

func issuesString(list []xmlIssue) string {
	parts := make([]string, len(list))
	for i, x := range list {
		parts[i] = fmt.Sprintf("%s %s @%d(%d:%d)", x.Kind, x.Location, x.Offset, x.Line, x.Column)
	}
	return "[" + strings.Join(parts, "; ") + "]"
}

// runRigorCases runs every case for every version.
func runRigorCases(t *testing.T, cases []rigorCase) {
	t.Helper()
	for _, c := range rigorCodecs() {
		t.Run(c.name, func(t *testing.T) {
			for _, tc := range cases {
				if tc.only != "" && tc.only != c.name {
					continue
				}
				t.Run(tc.name, func(t *testing.T) { checkRigorCase(t, c, tc) })
			}
		})
	}
}

// markMatches reports whether the error carries one of the marks (alternatives are
// separated by '|'), compared without distinguishing case.
func markMatches(err error, marks string) bool {
	msg := strings.ToLower(err.Error())
	for _, m := range strings.Split(rigorSub.Replace(marks), "|") {
		if strings.Contains(msg, strings.ToLower(m)) {
			return true
		}
	}
	return false
}

func checkRigorCase(t *testing.T, c rigorCodec, tc rigorCase) {
	t.Helper()
	if tc.err == "" && len(tc.issues) > 0 && tc.json == "" {
		t.Fatalf("test bug: a case with findings must carry the resource it reads as (contract section 5)")
	}
	doc := rigorSub.Replace(tc.doc)
	data := []byte(doc)

	resR, issues, errR := c.unmarshalXMLReport(data)
	res, err := c.unmarshalXML(data)

	// The two functions give the same error (contract section 3).
	if (err == nil) != (errR == nil) || (err != nil && err.Error() != errR.Error()) {
		t.Fatalf("UnmarshalResourceXML and UnmarshalResourceXMLReport disagree:\n  plain:  %v\n  report: %v", err, errR)
	}

	if tc.err != "" {
		if err == nil {
			t.Fatalf("no error, want one with %q\n%s", tc.err, doc)
		}
		if !markMatches(err, tc.err) {
			t.Errorf("the error does not carry the mark %q: %v", tc.err, err)
		}
		if res != nil || resR != nil {
			t.Errorf("a resource came back with the error: %T %T", res, resR)
		}
		return
	}

	if err != nil {
		t.Fatalf("unexpected error: %v\n%s", err, doc)
	}
	want := expectedIssues(t, doc, tc.issues)
	if len(want) != len(issues) {
		t.Fatalf("findings:\n got  %s\n want %s", issuesString(issues), issuesString(want))
	}
	for i := range want {
		if issues[i] != want[i] {
			t.Errorf("finding %d:\n got  %s\n want %s", i, issuesString(issues[i:i+1]), issuesString(want[i:i+1]))
		}
	}
	if tc.json == "" {
		return
	}
	// "The result is the same as today" for a document that is not an error: both
	// functions give the resource written by hand.
	for name, r := range map[string]any{"UnmarshalResourceXML": res, "UnmarshalResourceXMLReport": resR} {
		got, err := c.marshalJSON(r)
		if err != nil {
			t.Fatalf("%s: marshal JSON: %v", name, err)
		}
		if d := jsonDiff([]byte(tc.json), got); d != "" {
			t.Errorf("%s: the resource is not the expected one: %s\n got %s", name, d, got)
		}
	}
}

// ---------------------------------------------------------------------------
// E1: every FHIR element is in the FHIR namespace (xml.html 2.6.1; R5 2.1.6.3)
// ---------------------------------------------------------------------------

func e1Cases() []rigorCase {
	const bundleWith = `<Bundle xmlns="{F}"><type value="collection"/><entry><resource>%s</resource></entry></Bundle>`
	wrap := func(inner string) string { return fmt.Sprintf(bundleWith, inner) }
	return concat(
		negTwin("e1-child-without-namespace", "FHIR namespace",
			pat(`<active xmlns="" value="true"/>`), pat(`<active value="true"/>`)),
		negTwin("e1-child-in-another-namespace", "FHIR namespace",
			pat(`<active xmlns="urn:zz:other" value="true"/>`), pat(`<active value="true"/>`)),
		[]rigorCase{
			{name: "e1-unknown-in-another-namespace/negative", err: "FHIR namespace",
				doc: pat(`<zz xmlns="urn:zz:other"/>`)},
			{name: "e1-unknown-in-another-namespace/twin", doc: pat(`<zz/>`),
				issues: []wantIssue{{"UnknownElement", "/Patient/zz[0]", `<zz/>`, 0, 0, 0}},
				json:   `{"resourceType":"Patient"}`},
			{name: "e1-descendant-of-unknown-in-another-namespace/negative", err: "FHIR namespace",
				doc: pat(`<zz><yy xmlns="urn:zz:other"/></zz>`)},
			{name: "e1-descendant-of-unknown-in-another-namespace/twin", doc: pat(`<zz><yy/></zz>`),
				issues: []wantIssue{{"UnknownElement", "/Patient/zz[0]", `<zz>`, 0, 0, 0}},
				json:   `{"resourceType":"Patient"}`},
			{name: "e1-child-of-primitive-in-another-namespace/negative", err: "FHIR namespace",
				doc: pat(`<active value="true"><zz xmlns="urn:zz:other"/></active>`)},
			{name: "e1-child-of-primitive-in-another-namespace/twin",
				doc:    pat(`<active value="true"><zz/></active>`),
				issues: []wantIssue{{"UnknownElement", "/Patient/active[0]/zz[0]", `<zz/>`, 0, 0, 0}},
				json:   `{"resourceType":"Patient","active":true}`},
		},
		negTwin("e1-wrapped-resource-in-another-namespace", "FHIR namespace",
			wrap(`<Basic xmlns="urn:zz:other"/>`), wrap(`<Basic/>`)),
		negTwin("e1-contained-in-another-namespace", "FHIR namespace",
			pat(`<contained><Basic xmlns="urn:zz:other"/></contained>`), pat(`<contained><Basic/></contained>`)),
		negTwin("e1-undeclared-element-prefix", "FHIR namespace",
			pat(`<q:active value="true"/>`), pat(`<active value="true"/>`)),
		negTwin("e1-root-without-namespace", "FHIR namespace",
			`<Patient><active value="true"/></Patient>`, pat(`<active value="true"/>`)),
		negTwin("e1-root-in-another-namespace", "FHIR namespace",
			`<Patient xmlns="urn:zz:other"><active value="true"/></Patient>`, pat(`<active value="true"/>`)),
		negTwin("e1-prefix-declared-but-children-unprefixed", "FHIR namespace",
			`<f:Patient xmlns:f="{F}"><active value="true"/></f:Patient>`,
			`<f:Patient xmlns:f="{F}"><f:active value="true"/></f:Patient>`),
		[]rigorCase{
			// A prefix bound to the FHIR namespace is the same namespace (Namespaces in XML 6.1).
			{name: "e1-explicit-prefix-accepted", doc: `<f:Patient xmlns:f="{F}"><f:active value="true"/></f:Patient>`,
				json: `{"resourceType":"Patient","active":true}`},
			// The XHTML namespace is the only other one, and only inside Narrative.div.
			{name: "e1-div-in-xhtml-accepted",
				doc:  pat(`<text><status value="generated"/><div xmlns="{X}">hi <b>there</b></div></text>`),
				json: `{"resourceType":"Patient","text":{"status":"generated","div":"<div xmlns=\"http://www.w3.org/1999/xhtml\">hi <b>there</b></div>"}}`},
			// The narrative of 001 keeps its own rejection: a div in the FHIR namespace.
			{name: "e1-div-in-fhir-namespace-in-text/negative", err: `must be in the {X} namespace`,
				doc: pat(`<text><status value="generated"/><div>hi</div></text>`)},
			// An unknown resource keeps its content: only the namespace of the elements is checked.
			{name: "e1-unknown-resource-content-in-another-namespace/negative", err: "FHIR namespace",
				doc: `<Bundle xmlns="{F}"><type value="collection"/><entry><resource><Foo><a xmlns="urn:zz:other"/></Foo></resource></entry></Bundle>`},
			{name: "e1-unknown-resource-content-in-another-namespace/twin",
				doc: `<Bundle xmlns="{F}"><type value="collection"/><entry><resource><Foo><a/></Foo></resource></entry></Bundle>`},
			// A div in the XHTML namespace inside an unknown resource starts an XHTML subtree.
			{name: "e1-unknown-resource-xhtml-div",
				doc: `<Bundle xmlns="{F}"><type value="collection"/><entry><resource><Foo><div xmlns="{X}"><p>x</p></div></Foo></resource></entry></Bundle>`},
		},
	)
}

func TestXMLRuleE1Namespace(t *testing.T) { runRigorCases(t, e1Cases()) }

// ---------------------------------------------------------------------------
// E2: no XMLSchema-instance (xml.html 2.6.1.1)
// ---------------------------------------------------------------------------

func e2Cases() []rigorCase {
	const mark = "XMLSchema-instance"
	return concat(
		[]rigorCase{
			{name: "e2-declared-on-root/negative", err: mark,
				doc: `<Patient xmlns="{F}" xmlns:xsi="{XSI}"><active value="true"/></Patient>`},
			// Another prefix declared on the root is not xsi.
			{name: "e2-declared-on-root/twin",
				doc: `<Patient xmlns="{F}" xmlns:foo="urn:zz:foo"><active value="true"/></Patient>`},
			{name: "e2-declared-on-child/negative", err: mark,
				doc: pat(`<active xmlns:xsi="{XSI}" value="true"/>`)},
			{name: "e2-declared-on-child/twin",
				doc: pat(`<active xmlns:foo="urn:zz:foo" value="true"/>`)},
			{name: "e2-declared-on-unknown/negative", err: mark,
				doc: pat(`<zz xmlns:xsi="{XSI}"/>`)},
			{name: "e2-declared-on-unknown/twin", doc: pat(`<zz xmlns:foo="urn:zz:foo"/>`),
				issues: []wantIssue{{"UnknownElement", "/Patient/zz[0]", `<zz xmlns:foo="urn:zz:foo"/>`, 0, 0, 0}},
				json:   `{"resourceType":"Patient"}`},
			// An XSI declaration under any prefix is an error even if nothing uses it, also
			// in skipped subtrees and in the content of an unknown resource.
			{name: "e2-unused-prefix-on-root/negative", err: mark,
				doc: `<Patient xmlns="{F}" xmlns:q="{XSI}"><active value="true"/></Patient>`},
			{name: "e2-unused-prefix-on-root/twin",
				doc: `<Patient xmlns="{F}" xmlns:q="urn:zz:q"><active value="true"/></Patient>`},
			{name: "e2-unused-prefix-on-child/negative", err: mark, doc: pat(`<active xmlns:q="{XSI}" value="true"/>`)},
			{name: "e2-unused-prefix-on-child/twin", doc: pat(`<active xmlns:q="urn:zz:q" value="true"/>`)},
			{name: "e2-unused-prefix-in-a-skipped-descendant/negative", err: mark,
				doc: pat(`<zz><yy xmlns:q="{XSI}"/></zz>`)},
			{name: "e2-unused-prefix-in-a-skipped-descendant/twin", doc: pat(`<zz><yy xmlns:q="urn:zz:q"/></zz>`),
				issues: []wantIssue{{"UnknownElement", "/Patient/zz[0]", `<zz>`, 0, 0, 0}},
				json:   `{"resourceType":"Patient"}`},
			// The default namespace bound to XSI: the descendant is an element in XSI, which is
			// an E2 declaration and also an element outside the FHIR namespace.
			{name: "e2-default-namespace-xsi-on-a-skipped-descendant/negative", err: mark + "|FHIR namespace",
				doc: pat(`<zz><yy xmlns="{XSI}"/></zz>`)},
			{name: "e2-default-namespace-xsi-on-a-skipped-descendant/twin", doc: pat(`<zz><yy/></zz>`),
				issues: []wantIssue{{"UnknownElement", "/Patient/zz[0]", `<zz>`, 0, 0, 0}},
				json:   `{"resourceType":"Patient"}`},
			{name: "e2-xsi-attribute-in-a-skipped-descendant/negative", err: mark,
				doc: pat(`<zz><yy xmlns:q="{XSI}" q:type="t"/></zz>`)},
			{name: "e2-unused-prefix-in-an-unknown-resource/negative", err: mark,
				doc: `<Bundle xmlns="{F}"><type value="collection"/><entry><resource><Foo><a xmlns:q="{XSI}"/></Foo></resource></entry></Bundle>`},
			{name: "e2-unused-prefix-in-an-unknown-resource/twin",
				doc: `<Bundle xmlns="{F}"><type value="collection"/><entry><resource><Foo><a xmlns:q="urn:zz:q"/></Foo></resource></entry></Bundle>`},
			// xsi:type with the prefix bound to the XSI namespace (under any prefix).
			{name: "e2-attribute-in-the-namespace/negative", err: mark,
				doc: pat(`<active xmlns:x="{XSI}" x:type="boolean" value="true"/>`)},
			// The text xsi:type inside a value is not a namespace use.
			{name: "e2-text-xsi-type-in-a-value",
				doc:  pat(`<name><family value="xsi:type"/></name>`),
				json: `{"resourceType":"Patient","name":[{"family":"xsi:type"}]}`},
		},
	)
}

func TestXMLRuleE2XSI(t *testing.T) { runRigorCases(t, e2Cases()) }

// ---------------------------------------------------------------------------
// E3: no DTD (xml.html 2.6.1: "There SHALL be no DTD references")
// ---------------------------------------------------------------------------

func e3Cases() []rigorCase {
	const mark = "directive"
	foo := func(inner string) string {
		return `<Bundle xmlns="{F}"><type value="collection"/><entry><resource><Foo>` + inner + `</Foo></resource></entry></Bundle>`
	}
	return concat(
		negTwin("e3-doctype-before-the-root", mark,
			`<!DOCTYPE Patient>`+pat(`<active value="true"/>`),
			`<!-- DOCTYPE Patient -->`+pat(`<active value="true"/>`)),
		[]rigorCase{
			{name: "e3-doctype-in-an-unknown-element/negative", err: mark, doc: pat(`<zz><!DOCTYPE x></zz>`)},
			{name: "e3-doctype-in-an-unknown-element/twin", doc: pat(`<zz><!-- x --></zz>`),
				issues: []wantIssue{{"UnknownElement", "/Patient/zz[0]", `<zz>`, 0, 0, 0}},
				json:   `{"resourceType":"Patient"}`},
			{name: "e3-doctype-in-an-unknown-resource/negative", err: mark, doc: foo(`<!DOCTYPE x>`)},
			{name: "e3-doctype-in-an-unknown-resource/twin", doc: foo(`<!-- x -->`)},
			{name: "e3-doctype-in-a-known-element/negative", err: mark, doc: pat(`<name><!DOCTYPE x></name>`)},
			{name: "e3-doctype-in-a-known-element/twin", doc: pat(`<name><!-- x --></name>`)},
		},
	)
}

func TestXMLRuleE3Directive(t *testing.T) { runRigorCases(t, e3Cases()) }

// ---------------------------------------------------------------------------
// E4: outside the root (XML 1.0 2.1: Misc is a comment, a PI or space)
// ---------------------------------------------------------------------------

func e4Cases() []rigorCase {
	const mark = "outside the root element"
	p := pat(`<active value="true"/>`)
	return concat(
		negTwin("e4-text-before-the-root", mark, "zz"+p, "<!-- zz -->"+p),
		negTwin("e4-cdata-before-the-root", mark, "<![CDATA[zz]]>"+p, "<!-- zz -->"+p),
		negTwin("e4-text-after-the-root", mark, p+"zz", p+"<!-- zz -->"),
		negTwin("e4-cdata-after-the-root", mark, p+"<![CDATA[zz]]>", p+"<!-- zz -->"),
		// Empty and whitespace-only CDATA outside the root are a known loss: see knownLossCases.
		// U+00A0 is not S (XML 1.0 2.3), so a no-break space outside the root is text.
		negTwin("e4-no-break-space-before-the-root", mark, "\u00a0"+p, " "+p),
		negTwin("e4-no-break-space-after-the-root", mark, p+"\u00a0", p+" "),
		negTwin("e4-second-root-after", mark, p+p, p+"<!-- -->"),
		negTwin("e4-second-root-before", mark, p+p, "<!-- -->"+p),
		[]rigorCase{
			// Comments, PIs and space around the root are allowed; the PIs are informed in "/"
			// and the declaration never is.
			{name: "e4-misc-around-the-root",
				doc: `<?xml version="1.0" encoding="UTF-8"?>` + "\r\n" + `<!-- c --><?zz a?>` + " \t\n" + p + "\n" + `<!-- d --><?zz2 b?>` + "\n",
				issues: []wantIssue{
					{"ProcessingInstruction", "/", `<?zz a?>`, 0, 0, 0},
					{"ProcessingInstruction", "/", `<?zz2 b?>`, 0, 0, 0},
				},
				json: `{"resourceType":"Patient","active":true}`},
			// A PI inside the root is informed in the element that contains it.
			{name: "e4-pi-inside",
				doc: pat(`<?zz a?><name><?zz b?><family value="F"/></name>`),
				issues: []wantIssue{
					{"ProcessingInstruction", "/Patient", `<?zz a?>`, 0, 0, 0},
					{"ProcessingInstruction", "/Patient/name[0]", `<?zz b?>`, 0, 0, 0},
				},
				json: `{"resourceType":"Patient","name":[{"family":"F"}]}`},
			{name: "e4-pi-in-a-primitive",
				doc:    pat(`<active value="true"><?zz a?></active>`),
				issues: []wantIssue{{"ProcessingInstruction", "/Patient/active[0]", `<?zz a?>`, 0, 0, 0}},
				json:   `{"resourceType":"Patient","active":true}`},
			// The PIs of an unknown element are informed with the path of the element; the
			// content of an unknown resource is not informed at all.
			{name: "e4-pi-in-an-unknown-element",
				doc: pat(`<zz><?zz a?></zz>`),
				issues: []wantIssue{
					{"UnknownElement", "/Patient/zz[0]", `<zz>`, 0, 0, 0},
					{"ProcessingInstruction", "/Patient/zz[0]", `<?zz a?>`, 0, 0, 0},
				},
				json: `{"resourceType":"Patient"}`},
			{name: "e4-pi-in-an-unknown-resource-is-not-informed",
				doc: `<Bundle xmlns="{F}"><type value="collection"/><entry><resource><Foo><?zz a?></Foo></resource></entry></Bundle>`},
		},
	)
}

func TestXMLRuleE4OutsideTheRoot(t *testing.T) { runRigorCases(t, e4Cases()) }

// ---------------------------------------------------------------------------
// E5: text is not allowed (xml.html 2.6.1; XML 1.0 2.3: S is space, TAB, CR, LF)
// ---------------------------------------------------------------------------

func e5Cases() []rigorCase {
	const mark = "unexpected text"
	ws := " \t\r\n"
	return concat(
		negTwin("e5-text-in-a-resource", mark,
			pat(`zz<active value="true"/>`), pat(ws+`<active value="true"/>`+ws)),
		negTwin("e5-text-in-a-complex-type", mark,
			pat(`<name>zz<family value="F"/></name>`), pat(`<name>`+ws+`<family value="F"/></name>`)),
		negTwin("e5-text-in-a-backbone", mark,
			pat(`<contact>zz<gender value="female"/></contact>`), pat(`<contact>`+ws+`<gender value="female"/></contact>`)),
		negTwin("e5-text-in-a-primitive", mark,
			pat(`<active value="true">zz</active>`), pat(`<active value="true">`+ws+`</active>`)),
		// U+00A0 is not S, so a no-break space alone is text.
		negTwin("e5-no-break-space-alone", mark,
			pat("<active value=\"true\">\u00a0</active>"), pat(`<active value="true"> </active>`)),
		negTwin("e5-cdata-in-a-primitive", mark,
			pat(`<active value="true"><![CDATA[zz]]></active>`), pat(`<active value="true"> </active>`)),
		[]rigorCase{
			{name: "e5-text-in-an-unknown-element/negative", err: mark, doc: pat(`<zz>text</zz>`)},
			{name: "e5-text-in-an-unknown-element/twin", doc: pat(`<zz> </zz>`),
				issues: []wantIssue{{"UnknownElement", "/Patient/zz[0]", `<zz>`, 0, 0, 0}},
				json:   `{"resourceType":"Patient"}`},
			{name: "e5-text-in-an-unknown-resource/negative", err: mark,
				doc: `<Bundle xmlns="{F}"><type value="collection"/><entry><resource><Foo>zz<a/></Foo></resource></entry></Bundle>`},
			{name: "e5-text-in-an-unknown-resource/twin",
				doc: `<Bundle xmlns="{F}"><type value="collection"/><entry><resource><Foo> <a/> </Foo></resource></entry></Bundle>`},
		},
	)
}

func TestXMLRuleE5Text(t *testing.T) { runRigorCases(t, e5Cases()) }

// ---------------------------------------------------------------------------
// E6: a wrapper holds exactly one resource (xml.html 2.6.1, cardinality 1..1)
// ---------------------------------------------------------------------------

type wrapperKind struct {
	name string
	// wrap embeds the content of the wrapper element, and wrapElem is the wrapper
	// with that content.
	wrap     func(inner string) string
	unwrap   func(inner string) string // the content of the parent when the resource is not wrapped
	both     func(unwrapped, wrapped string) string
	bothRev  func(unwrapped, wrapped string) string
	unwLoc   string // location of the resource written without the wrapper
	unwJSON  string
	only     string
	resource string // the resource used inside
}

func wrapperKinds() []wrapperKind {
	basic := `<Basic><id value="b1"/></Basic>`
	outcome := `<OperationOutcome><id value="o1"/></OperationOutcome>`
	return []wrapperKind{
		{
			name: "contained", resource: basic,
			wrap: func(in string) string { return pat(`<contained>` + in + `</contained>`) },
		},
		{
			name: "entry-resource", resource: basic,
			wrap: func(in string) string {
				return `<Bundle xmlns="{F}"><type value="collection"/><entry><resource>` + in + `</resource></entry></Bundle>`
			},
			unwrap: func(in string) string {
				return `<Bundle xmlns="{F}"><type value="collection"/><entry>` + in + `</entry></Bundle>`
			},
			both: func(u, w string) string {
				return `<Bundle xmlns="{F}"><type value="collection"/><entry>` + u + `<resource>` + w + `</resource></entry></Bundle>`
			},
			bothRev: func(u, w string) string {
				return `<Bundle xmlns="{F}"><type value="collection"/><entry><resource>` + w + `</resource>` + u + `</entry></Bundle>`
			},
			unwLoc:  "/Bundle/entry[0]/Basic[0]",
			unwJSON: `{"resourceType":"Bundle","type":"collection","entry":[{"resource":{"resourceType":"Basic","id":"b1"}}]}`,
		},
		{
			name: "entry-response-outcome", resource: outcome,
			wrap: func(in string) string {
				return `<Bundle xmlns="{F}"><type value="batch-response"/><entry><response><status value="200"/><outcome>` + in + `</outcome></response></entry></Bundle>`
			},
			unwrap: func(in string) string {
				return `<Bundle xmlns="{F}"><type value="batch-response"/><entry><response><status value="200"/>` + in + `</response></entry></Bundle>`
			},
			both: func(u, w string) string {
				return `<Bundle xmlns="{F}"><type value="batch-response"/><entry><response><status value="200"/>` + u + `<outcome>` + w + `</outcome></response></entry></Bundle>`
			},
			bothRev: func(u, w string) string {
				return `<Bundle xmlns="{F}"><type value="batch-response"/><entry><response><status value="200"/><outcome>` + w + `</outcome>` + u + `</response></entry></Bundle>`
			},
			unwLoc:  "/Bundle/entry[0]/response[0]/OperationOutcome[0]",
			unwJSON: `{"resourceType":"Bundle","type":"batch-response","entry":[{"response":{"status":"200","outcome":{"resourceType":"OperationOutcome","id":"o1"}}}]}`,
		},
		{
			name: "parameter-resource", resource: basic,
			wrap: func(in string) string {
				return `<Parameters xmlns="{F}"><parameter><name value="n"/><resource>` + in + `</resource></parameter></Parameters>`
			},
			unwrap: func(in string) string {
				return `<Parameters xmlns="{F}"><parameter><name value="n"/>` + in + `</parameter></Parameters>`
			},
			both: func(u, w string) string {
				return `<Parameters xmlns="{F}"><parameter><name value="n"/>` + u + `<resource>` + w + `</resource></parameter></Parameters>`
			},
			bothRev: func(u, w string) string {
				return `<Parameters xmlns="{F}"><parameter><name value="n"/><resource>` + w + `</resource>` + u + `</parameter></Parameters>`
			},
			unwLoc:  "/Parameters/parameter[0]/Basic[0]",
			unwJSON: `{"resourceType":"Parameters","parameter":[{"name":"n","resource":{"resourceType":"Basic","id":"b1"}}]}`,
		},
		{
			// Bundle.issues exists in R5 only, and the resource does not read the unwrapped form there.
			name: "bundle-issues", resource: outcome, only: "r5",
			wrap: func(in string) string {
				return `<Bundle xmlns="{F}"><type value="collection"/><issues>` + in + `</issues></Bundle>`
			},
		},
	}
}

func e6Cases() []rigorCase {
	const mark = "exactly one resource"
	var out []rigorCase
	for _, k := range wrapperKinds() {
		twin := k.wrap(k.resource)
		out = append(out,
			rigorCase{name: "e6-" + k.name + "-empty/negative", only: k.only, err: mark, doc: k.wrap("")},
			rigorCase{name: "e6-" + k.name + "-empty/twin", only: k.only, doc: twin},
			rigorCase{name: "e6-" + k.name + "-two-resources/negative", only: k.only, err: mark,
				doc: k.wrap(k.resource + `<Basic><id value="b2"/></Basic>`)},
			rigorCase{name: "e6-" + k.name + "-two-resources/twin", only: k.only, doc: twin},
		)
		if k.unwrap == nil {
			continue
		}
		extra := `<Basic><id value="b2"/></Basic>`
		out = append(out,
			rigorCase{name: "e6-" + k.name + "-unwrapped-then-wrapped/negative", err: mark, doc: k.both(extra, k.resource)},
			rigorCase{name: "e6-" + k.name + "-wrapped-then-unwrapped/negative", err: mark, doc: k.bothRev(extra, k.resource)},
			rigorCase{name: "e6-" + k.name + "-wrapped-alone/twin", doc: twin},
			// The unwrapped form alone is read, with a finding.
			rigorCase{name: "e6-" + k.name + "-unwrapped-alone", doc: k.unwrap(k.resource), json: k.unwJSON,
				issues: []wantIssue{{"UnwrappedResource", k.unwLoc, `<` + strings.TrimPrefix(strings.SplitN(k.resource, ">", 2)[0], "<") + `>`, 0, 0, 0}}},
		)
	}
	// Where the unwrapped form is not read (contained and R5 Bundle.issues, the resource
	// itself and not a backbone), a resource written without the wrapper is an unknown
	// element: a finding, alone or beside a wrapped one, and never a resource.
	const b1 = `<Basic><id value="b1"/></Basic>`
	const b2 = `<Basic><id value="b2"/></Basic>`
	out = append(out,
		rigorCase{name: "e6-contained-unwrapped-alone", doc: pat(b1),
			issues: []wantIssue{{"UnknownElement", "/Patient/Basic[0]", `<Basic>`, 0, 0, 0}},
			json:   `{"resourceType":"Patient"}`},
		rigorCase{name: "e6-contained-wrapped-then-unwrapped", doc: pat(`<contained>` + b1 + `</contained>` + b2),
			issues: []wantIssue{{"UnknownElement", "/Patient/Basic[0]", `<Basic>`, 2, 0, 0}},
			json:   `{"resourceType":"Patient","contained":[{"resourceType":"Basic","id":"b1"}]}`},
		rigorCase{name: "e6-contained-unwrapped-then-wrapped", doc: pat(b2 + `<contained>` + b1 + `</contained>`),
			issues: []wantIssue{{"UnknownElement", "/Patient/Basic[0]", `<Basic>`, 1, 0, 0}},
			json:   `{"resourceType":"Patient","contained":[{"resourceType":"Basic","id":"b1"}]}`},
	)
	const o1 = `<OperationOutcome><id value="o1"/></OperationOutcome>`
	const o2 = `<OperationOutcome><id value="o2"/></OperationOutcome>`
	bundle := func(in string) string { return `<Bundle xmlns="{F}"><type value="collection"/>` + in + `</Bundle>` }
	out = append(out,
		rigorCase{name: "e6-bundle-issues-unwrapped-alone", only: "r5", doc: bundle(o1),
			issues: []wantIssue{{"UnknownElement", "/Bundle/OperationOutcome[0]", `<OperationOutcome>`, 0, 0, 0}},
			json:   `{"resourceType":"Bundle","type":"collection"}`},
		rigorCase{name: "e6-bundle-issues-wrapped-then-unwrapped", only: "r5", doc: bundle(`<issues>` + o1 + `</issues>` + o2),
			issues: []wantIssue{{"UnknownElement", "/Bundle/OperationOutcome[0]", `<OperationOutcome>`, 2, 0, 0}},
			json:   `{"resourceType":"Bundle","type":"collection","issues":{"resourceType":"OperationOutcome","id":"o1"}}`},
		rigorCase{name: "e6-bundle-issues-unwrapped-then-wrapped", only: "r5", doc: bundle(o2 + `<issues>` + o1 + `</issues>`),
			issues: []wantIssue{{"UnknownElement", "/Bundle/OperationOutcome[0]", `<OperationOutcome>`, 1, 0, 0}},
			json:   `{"resourceType":"Bundle","type":"collection","issues":{"resourceType":"OperationOutcome","id":"o1"}}`},
	)
	return out
}

func TestXMLRuleE6OneResourcePerWrapper(t *testing.T) { runRigorCases(t, e6Cases()) }

// ---------------------------------------------------------------------------
// E7: UTF-8 (xml.html 2.6.1: "XML resources SHALL be exchanged using UTF-8")
// ---------------------------------------------------------------------------

func e7Cases() []rigorCase {
	decl := func(enc string) string {
		return `<?xml version="1.0" encoding="` + enc + `"?>` + pat(`<active value="true"/>`)
	}
	return concat(
		negTwin("e7-iso-8859-1", "UTF-8", decl("ISO-8859-1"), decl("UTF-8")),
		negTwin("e7-utf-16", "UTF-8", decl("UTF-16"), decl("UTF-8")),
		[]rigorCase{
			// The name of an encoding is case-insensitive (XML 1.0 4.3.3).
			{name: "e7-lowercase-utf-8", doc: decl("utf-8"), json: `{"resourceType":"Patient","active":true}`},
			{name: "e7-no-declaration", doc: pat(`<active value="true"/>`)},
		},
	)
}

func TestXMLRuleE7Encoding(t *testing.T) { runRigorCases(t, e7Cases()) }

// ---------------------------------------------------------------------------
// E8: nesting (plan 002: ErrXMLTooNested, no longer ErrJSONTooNested)
// ---------------------------------------------------------------------------

func TestXMLRuleE8Nesting(t *testing.T) {
	// 10 001 levels: one more than the 10 000 the scanner tracks (registry.go).
	deep := `<Patient xmlns="` + fhirNS + `">` + strings.Repeat("<a>", 10001) + strings.Repeat("</a>", 10001) + `</Patient>`
	shallow := `<Patient xmlns="` + fhirNS + `">` + strings.Repeat("<a>", 50) + strings.Repeat("</a>", 50) + `</Patient>`
	for _, c := range rigorCodecs() {
		t.Run(c.name, func(t *testing.T) {
			_, plainErr := c.unmarshalXML([]byte(deep))
			resR, _, reportErr := c.unmarshalXMLReport([]byte(deep))
			for name, err := range map[string]error{"UnmarshalResourceXML": plainErr, "UnmarshalResourceXMLReport": reportErr} {
				if err == nil {
					t.Fatalf("%s: no error for 10 001 levels", name)
				}
				if !errors.Is(err, c.errXMLTooNested) {
					t.Errorf("%s: errors.Is(err, ErrXMLTooNested) is false: %v", name, err)
				}
				if errors.Is(err, c.errJSONTooNested) {
					t.Errorf("%s: an XML read must no longer be ErrJSONTooNested: %v", name, err)
				}
				if !strings.Contains(err.Error(), "XML") {
					t.Errorf("%s: the message does not name XML: %v", name, err)
				}
			}
			if plainErr != nil && reportErr != nil && plainErr.Error() != reportErr.Error() {
				t.Errorf("the two functions disagree: %v / %v", plainErr, reportErr)
			}
			if resR != nil {
				t.Error("a resource came back with the error")
			}
			// Twin: 50 levels are read (the unknown element is informed).
			if _, _, err := c.unmarshalXMLReport([]byte(shallow)); err != nil {
				t.Errorf("50 levels: %v", err)
			}
			// The JSON identity is kept for JSON: 10 001 levels of objects. Arrays are
			// not used: the JSON scan does not count them (front D, outside 002).
			jsonDeep := `{"resourceType":"Patient","x":` + strings.Repeat(`{"a":`, 10001) + `1` + strings.Repeat("}", 10001) + `}`
			if _, err := c.unmarshalJSON([]byte(jsonDeep)); !errors.Is(err, c.errJSONTooNested) || errors.Is(err, c.errXMLTooNested) {
				t.Errorf("JSON nesting keeps ErrJSONTooNested and is not ErrXMLTooNested: %v", err)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// C: findings (plan 002, section C; contract section 4)
// ---------------------------------------------------------------------------

// The FHIR order of the elements of Patient is that of its snapshot: id, meta,
// implicitRules, language, text, contained, extension, modifierExtension,
// identifier, active, name, telecom, gender, birthDate, deceased[x], address,
// maritalStatus, ... contact (specs/<v>/profiles-resources.json, Patient).

func findingCases() []rigorCase {
	bundleEntry := func(inner string) string {
		return `<Bundle xmlns="{F}"><type value="collection"/><entry>` + inner + `</entry></Bundle>`
	}
	return []rigorCase{
		// --- unknown elements: in a resource, a datatype, a backbone, a primitive, contained and Bundle.entry
		{name: "unknown-element-in-a-resource", doc: pat(`<active value="true"/><zz/><gender value="male"/>`),
			issues: []wantIssue{{"UnknownElement", "/Patient/zz[0]", `<zz/>`, 0, 0, 0}},
			json:   `{"resourceType":"Patient","active":true,"gender":"male"}`},
		{name: "unknown-element-in-a-datatype", doc: pat(`<name><family value="F"/><zz/></name>`),
			issues: []wantIssue{{"UnknownElement", "/Patient/name[0]/zz[0]", `<zz/>`, 0, 0, 0}},
			json:   `{"resourceType":"Patient","name":[{"family":"F"}]}`},
		{name: "unknown-element-in-a-backbone", doc: pat(`<contact><zz/><gender value="female"/></contact>`),
			issues: []wantIssue{{"UnknownElement", "/Patient/contact[0]/zz[0]", `<zz/>`, 0, 0, 0}},
			json:   `{"resourceType":"Patient","contact":[{"gender":"female"}]}`},
		{name: "unknown-element-in-a-primitive", doc: pat(`<active value="true"><zz/></active>`),
			issues: []wantIssue{{"UnknownElement", "/Patient/active[0]/zz[0]", `<zz/>`, 0, 0, 0}},
			json:   `{"resourceType":"Patient","active":true}`},
		// extension is the only known child of a primitive: it is not a finding.
		{name: "known-child-of-a-primitive-and-an-unknown",
			doc:    pat(`<active value="true"><extension url="u"><valueString value="a"/></extension><zz/></active>`),
			issues: []wantIssue{{"UnknownElement", "/Patient/active[0]/zz[0]", `<zz/>`, 0, 0, 0}},
			json:   `{"resourceType":"Patient","active":true,"_active":{"extension":[{"url":"u","valueString":"a"}]}}`},
		{name: "unknown-element-in-contained", doc: pat(`<contained><Basic><zz/></Basic></contained>`),
			issues: []wantIssue{{"UnknownElement", "/Patient/contained[0]/Basic[0]/zz[0]", `<zz/>`, 0, 0, 0}},
			json:   `{"resourceType":"Patient","contained":[{"resourceType":"Basic"}]}`},
		{name: "unknown-element-in-bundle-entry", doc: bundleEntry(`<zz/><resource><Basic/></resource>`),
			issues: []wantIssue{{"UnknownElement", "/Bundle/entry[0]/zz[0]", `<zz/>`, 0, 0, 0}},
			json:   `{"resourceType":"Bundle","type":"collection","entry":[{"resource":{"resourceType":"Basic"}}]}`},
		// Two unknown elements with the same name are zz[0] and zz[1]; the index counts the
		// unknown ones, and an unknown element does not move the order mark.
		{name: "unknown-elements-share-an-index-and-do-not-move-the-order",
			doc: pat(`<zz/><active value="true"/><zz/><gender value="male"/><yy/><birthDate value="2000"/>`),
			issues: []wantIssue{
				{"UnknownElement", "/Patient/zz[0]", `<zz/>`, 1, 0, 0},
				{"UnknownElement", "/Patient/zz[1]", `<zz/>`, 2, 0, 0},
				{"UnknownElement", "/Patient/yy[0]", `<yy/>`, 0, 0, 0},
			},
			json: `{"resourceType":"Patient","active":true,"gender":"male","birthDate":"2000"}`},
		// The descendants of an unknown element are not findings.
		{name: "descendants-of-an-unknown-element-are-not-findings",
			doc:    pat(`<zz a="1"><yy><xx b="2"/></yy></zz>`),
			issues: []wantIssue{{"UnknownElement", "/Patient/zz[0]", `<zz a="1">`, 0, 0, 0}},
			json:   `{"resourceType":"Patient"}`},

		// --- unknown attributes
		{name: "unknown-attribute-on-a-resource", doc: `<Patient xmlns="{F}" zz="1"><active value="true"/></Patient>`,
			issues: []wantIssue{{"UnknownAttribute", "/Patient/@zz", `<Patient xmlns="{F}" zz="1">`, 0, 0, 0}},
			json:   `{"resourceType":"Patient","active":true}`},
		{name: "unknown-attribute-on-a-datatype", doc: pat(`<name zz="1"><family value="F"/></name>`),
			issues: []wantIssue{{"UnknownAttribute", "/Patient/name[0]/@zz", `<name zz="1">`, 0, 0, 0}},
			json:   `{"resourceType":"Patient","name":[{"family":"F"}]}`},
		{name: "unknown-attribute-on-a-backbone", doc: pat(`<contact zz="1"><gender value="female"/></contact>`),
			issues: []wantIssue{{"UnknownAttribute", "/Patient/contact[0]/@zz", `<contact zz="1">`, 0, 0, 0}},
			json:   `{"resourceType":"Patient","contact":[{"gender":"female"}]}`},
		{name: "unknown-attribute-on-a-primitive", doc: pat(`<active value="true" zz="1"/>`),
			issues: []wantIssue{{"UnknownAttribute", "/Patient/active[0]/@zz", `<active value="true" zz="1"/>`, 0, 0, 0}},
			json:   `{"resourceType":"Patient","active":true}`},
		{name: "unknown-attribute-on-an-extension", doc: pat(`<extension url="u" zz="1"><valueString value="a"/></extension>`),
			issues: []wantIssue{{"UnknownAttribute", "/Patient/extension[0]/@zz", `<extension url="u" zz="1">`, 0, 0, 0}},
			json:   `{"resourceType":"Patient","extension":[{"url":"u","valueString":"a"}]}`},
		// xmlns declarations are not attributes.
		{name: "namespace-declarations-are-not-attributes",
			doc: pat(`<gender xmlns:p="urn:zz:p" value="male"/>`), json: `{"resourceType":"Patient","gender":"male"}`},
		// An attribute is known by its expanded name without namespace: xml:id, xml:lang and
		// p:value are findings and fill nothing.
		{name: "xml-id-is-not-id", doc: pat(`<name xml:id="x"><family value="F"/></name>`),
			issues: []wantIssue{{"UnknownAttribute", "/Patient/name[0]/@{{XML}}id", `<name xml:id="x">`, 0, 0, 0}},
			json:   `{"resourceType":"Patient","name":[{"family":"F"}]}`},
		{name: "xml-lang-is-a-finding", doc: pat(`<name><family xml:lang="es" value="F"/></name>`),
			issues: []wantIssue{{"UnknownAttribute", "/Patient/name[0]/family[0]/@{{XML}}lang", `<family xml:lang="es" value="F"/>`, 0, 0, 0}},
			json:   `{"resourceType":"Patient","name":[{"family":"F"}]}`},
		{name: "bound-prefix-value-is-not-value", doc: pat(`<active xmlns:p="urn:zz:p" p:value="true"/>`),
			issues: []wantIssue{{"UnknownAttribute", "/Patient/active[0]/@{urn:zz:p}value", `<active xmlns:p="urn:zz:p" p:value="true"/>`, 0, 0, 0}},
			json:   `{"resourceType":"Patient"}`},
		{name: "unbound-prefix-value-is-not-value", doc: pat(`<active q:value="true"/>`),
			issues: []wantIssue{{"UnknownAttribute", "/Patient/active[0]/@{q}value", `<active q:value="true"/>`, 0, 0, 0}},
			json:   `{"resourceType":"Patient"}`},
		// value and p:value on one element: the one without namespace is read and the other is a finding.
		{name: "value-and-prefixed-value-together",
			doc:    pat(`<gender xmlns:p="urn:zz:p" p:value="female" value="male"/>`),
			issues: []wantIssue{{"UnknownAttribute", "/Patient/gender[0]/@{urn:zz:p}value", `<gender xmlns:p="urn:zz:p" p:value="female" value="male"/>`, 0, 0, 0}},
			json:   `{"resourceType":"Patient","gender":"male"}`},
		// The same offset: findings sort by class, then by source order.
		{name: "same-offset-same-class-in-source-order", doc: pat(`<active value="true" b="2" a="1"/>`),
			issues: []wantIssue{
				{"UnknownAttribute", "/Patient/active[0]/@b", `<active value="true" b="2" a="1"/>`, 0, 0, 0},
				{"UnknownAttribute", "/Patient/active[0]/@a", `<active value="true" b="2" a="1"/>`, 0, 0, 0},
			},
			json: `{"resourceType":"Patient","active":true}`},
		{name: "same-offset-attribute-before-duplicate",
			doc: pat(`<gender value="male"/><gender value="female" zz="1"/>`),
			issues: []wantIssue{
				{"UnknownAttribute", "/Patient/gender[1]/@zz", `<gender value="female" zz="1"/>`, 0, 0, 0},
				{"DuplicateElement", "/Patient/gender[1]", `<gender value="female" zz="1"/>`, 0, 0, 0},
			},
			json: `{"resourceType":"Patient","gender":"female"}`},

		// --- duplicates and order
		{name: "duplicate-singleton-last-wins", doc: pat(`<gender value="male"/><gender value="female"/>`),
			issues: []wantIssue{{"DuplicateElement", "/Patient/gender[1]", `<gender value="female"/>`, 0, 0, 0}},
			json:   `{"resourceType":"Patient","gender":"female"}`},
		// a,b,a: the second a is a duplicate and out of order, in the order of the enumeration.
		{name: "a-b-a-is-duplicate-and-out-of-order",
			doc: pat(`<active value="true"/><gender value="male"/><active value="false"/>`),
			issues: []wantIssue{
				{"DuplicateElement", "/Patient/active[1]", `<active value="false"/>`, 0, 0, 0},
				{"OutOfOrderElement", "/Patient/active[1]", `<active value="false"/>`, 0, 0, 0},
			},
			json: `{"resourceType":"Patient","active":false,"gender":"male"}`},
		// 3,1,2: with the high-water mark, both the 1 and the 2 are out of order.
		// Ranks in Patient: active < name < birthDate.
		{name: "ranks-3-1-2",
			doc: pat(`<birthDate value="2000"/><active value="true"/><name><family value="F"/></name>`),
			issues: []wantIssue{
				{"OutOfOrderElement", "/Patient/active[0]", `<active value="true"/>`, 0, 0, 0},
				{"OutOfOrderElement", "/Patient/name[0]", `<name>`, 0, 0, 0},
			},
			json: `{"resourceType":"Patient","active":true,"name":[{"family":"F"}],"birthDate":"2000"}`},
		{name: "repeated-array-element-in-order-is-not-a-finding",
			doc:  pat(`<name><family value="F"/></name><name><family value="G"/></name><gender value="male"/>`),
			json: `{"resourceType":"Patient","name":[{"family":"F"},{"family":"G"}],"gender":"male"}`},
		// Two variants of a choice: both stay in the resource, with their metadata.
		{name: "two-variants-of-a-choice",
			doc: pat(`<deceasedBoolean value="false"><extension url="u"><valueString value="a"/></extension></deceasedBoolean>` +
				`<deceasedDateTime value="2020"><extension url="v"><valueString value="b"/></extension></deceasedDateTime>`),
			issues: []wantIssue{{"DuplicateElement", "/Patient/deceasedDateTime[0]", `<deceasedDateTime value="2020">`, 0, 0, 0}},
			json: `{"resourceType":"Patient","deceasedBoolean":false,"deceasedDateTime":"2020",` +
				`"_deceasedBoolean":{"extension":[{"url":"u","valueString":"a"}]},` +
				`"_deceasedDateTime":{"extension":[{"url":"v","valueString":"b"}]}}`},
		// extension is inherited from Element: its rank is before the elements of Patient.
		{name: "extension-after-the-own-elements-is-out-of-order",
			doc:    pat(`<active value="true"/><extension url="u"><valueString value="a"/></extension>`),
			issues: []wantIssue{{"OutOfOrderElement", "/Patient/extension[0]", `<extension url="u">`, 0, 0, 0}},
			json:   `{"resourceType":"Patient","active":true,"extension":[{"url":"u","valueString":"a"}]}`},
		// In a datatype (HumanName: family before given), a backbone (Patient.contact: name before gender).
		{name: "out-of-order-in-a-datatype", doc: pat(`<name><given value="a"/><family value="F"/></name>`),
			issues: []wantIssue{{"OutOfOrderElement", "/Patient/name[0]/family[0]", `<family value="F"/>`, 0, 0, 0}},
			json:   `{"resourceType":"Patient","name":[{"family":"F","given":["a"]}]}`},
		{name: "out-of-order-in-a-backbone",
			doc:    pat(`<contact><gender value="female"/><name><family value="F"/></name></contact>`),
			issues: []wantIssue{{"OutOfOrderElement", "/Patient/contact[0]/name[0]", `<name>`, 0, 0, 0}},
			json:   `{"resourceType":"Patient","contact":[{"name":{"family":"F"},"gender":"female"}]}`},
		{name: "duplicate-in-contained", doc: pat(`<contained><Basic><id value="a"/><id value="b"/></Basic></contained>`),
			issues: []wantIssue{{"DuplicateElement", "/Patient/contained[0]/Basic[0]/id[1]", `<id value="b"/>`, 0, 0, 0}},
			json:   `{"resourceType":"Patient","contained":[{"resourceType":"Basic","id":"b"}]}`},
		{name: "duplicate-wrapper-in-bundle-entry",
			doc:    bundleEntry(`<resource><Basic><id value="a"/></Basic></resource><resource><Basic><id value="b"/></Basic></resource>`),
			issues: []wantIssue{{"DuplicateElement", "/Bundle/entry[0]/resource[1]", `<resource>`, 2, 0, 0}},
			json:   `{"resourceType":"Bundle","type":"collection","entry":[{"resource":{"resourceType":"Basic","id":"b"}}]}`},
		{name: "out-of-order-in-bundle-entry",
			doc:    bundleEntry(`<resource><Basic/></resource><fullUrl value="urn:a"/>`),
			issues: []wantIssue{{"OutOfOrderElement", "/Bundle/entry[0]/fullUrl[0]", `<fullUrl value="urn:a"/>`, 0, 0, 0}},
			json:   `{"resourceType":"Bundle","type":"collection","entry":[{"fullUrl":"urn:a","resource":{"resourceType":"Basic"}}]}`},

		// --- lines and columns: several lines, CRLF and multi-byte characters (the bytes of
		// the line before the end of the tag: 2 spaces, <name>, <family value=", the 7 bytes
		// of "Ñandú", "/>, <zz/> = 38, so the column is 39).
		{name: "line-and-column-with-crlf-and-multibyte",
			doc:    "<Patient xmlns=\"{F}\">\r\n  <name><family value=\"Ñandú\"/><zz/></name>\r\n</Patient>",
			issues: []wantIssue{{"UnknownElement", "/Patient/name[0]/zz[0]", `<zz/>`, 0, 2, 39}},
			json:   `{"resourceType":"Patient","name":[{"family":"Ñandú"}]}`},
		{name: "line-and-column-after-blank-lines",
			doc:    "<Patient xmlns=\"{F}\">\n\n\n<zz\n/></Patient>",
			issues: []wantIssue{{"UnknownElement", "/Patient/zz[0]", "<zz\n/>", 0, 5, 3}},
			json:   `{"resourceType":"Patient"}`},
	}
}

func TestXMLFindings(t *testing.T) { runRigorCases(t, findingCases()) }

// A document without findings keeps the reading of UnmarshalResourceXML: the corpus
// test and the metamorphic test cover that. These are the findings of the
// "Result" rule for the cases that are findings: both functions read the same
// resource, checked above through json in each case.

// ---------------------------------------------------------------------------
// Known losses of encoding/xml (plan 002, principle 10): models neither checks nor
// works around them. Each test pins today's behaviour so a fix in Go is noticed.
// ---------------------------------------------------------------------------

func knownLossCases() []rigorCase {
	return []rigorCase{
		// Duplicate attributes are accepted by the decoder and the last value is read.
		// https://github.com/golang/go/issues/68295
		{name: "loss-duplicate-attributes", doc: pat(`<gender value="male" value="female"/>`),
			json: `{"resourceType":"Patient","gender":"female"}`},
		// A declaration that is not at the start (leading space, a comment before it).
		// https://github.com/golang/go/issues/65691
		{name: "loss-late-declaration-after-space", doc: "  " + `<?xml version="1.0" encoding="UTF-8"?>` + pat(`<active value="true"/>`),
			json: `{"resourceType":"Patient","active":true}`},
		{name: "loss-late-declaration-after-comment", doc: `<!-- c -->` + `<?xml version="1.0"?>` + pat(`<active value="true"/>`),
			json: `{"resourceType":"Patient","active":true}`},
		// A malformed declaration. https://github.com/golang/go/issues/68460
		{name: "loss-malformed-declaration-empty", doc: `<?xml?>` + pat(`<active value="true"/>`),
			json: `{"resourceType":"Patient","active":true}`},
		{name: "loss-malformed-declaration-junk", doc: `<?xml version="1.0" junk?>` + pat(`<active value="true"/>`),
			json: `{"resourceType":"Patient","active":true}`},
		// A reserved PI target: <?xml?> inside an element is accepted by the decoder and,
		// being a declaration, it is not informed as a PI. https://github.com/golang/go/issues/68499
		{name: "loss-xml-pi-inside-an-element", doc: pat(`<?xml version="1.0"?><active value="true"/>`),
			json: `{"resourceType":"Patient","active":true}`},
		// Empty and whitespace-only CDATA: encoding/xml returns <![CDATA[ ]]> as the CharData
		// " ", identical to plain whitespace, and <![CDATA[]]> as empty CharData, so neither
		// can be told apart from allowed content: outside the root (E4) and inside a primitive
		// or a complex type (E5) they are accepted with no finding. A CDATA with text in it
		// stays an error (E4, E5). https://github.com/golang/go/issues/68293
		{name: "loss-empty-cdata-before-the-root", doc: "<![CDATA[]]>" + pat(`<active value="true"/>`),
			json: `{"resourceType":"Patient","active":true}`},
		{name: "loss-space-cdata-before-the-root", doc: "<![CDATA[ ]]>" + pat(`<active value="true"/>`),
			json: `{"resourceType":"Patient","active":true}`},
		{name: "loss-empty-cdata-after-the-root", doc: pat(`<active value="true"/>`) + "<![CDATA[]]>",
			json: `{"resourceType":"Patient","active":true}`},
		{name: "loss-space-cdata-after-the-root", doc: pat(`<active value="true"/>`) + "<![CDATA[ ]]>",
			json: `{"resourceType":"Patient","active":true}`},
		{name: "loss-space-cdata-in-a-primitive", doc: pat(`<active value="true"><![CDATA[ ]]></active>`),
			json: `{"resourceType":"Patient","active":true}`},
		{name: "loss-space-cdata-in-a-complex-type", doc: pat(`<name><![CDATA[ ]]><family value="F"/></name>`),
			json: `{"resourceType":"Patient","name":[{"family":"F"}]}`},
		// xmlns:xml bound to another URI, a reserved binding the decoder does not refuse.
		// https://github.com/golang/go/issues/68296
		{name: "loss-xmlns-xml-to-another-uri",
			doc:  `<Patient xmlns="{F}" xmlns:xml="urn:zz:other"><active value="true"/></Patient>`,
			json: `{"resourceType":"Patient","active":true}`},
	}
}

func TestXMLKnownLoss(t *testing.T) { runRigorCases(t, knownLossCases()) }

// ---------------------------------------------------------------------------
// xml.Unmarshal straight into a type: the element-level guarantee (E1) holds on
// every read path. Plan 002, Compatibility.
// ---------------------------------------------------------------------------

func TestXMLUnmarshalDirectIntoAType(t *testing.T) {
	for _, c := range rigorCodecs() {
		t.Run(c.name, func(t *testing.T) {
			// With the namespace it is read.
			got, err := c.xmlUnmarshalPatient([]byte(rigorSub.Replace(pat(`<active value="true"/>`))))
			if err != nil {
				t.Fatalf("a fragment in the FHIR namespace: %v", err)
			}
			if d := jsonDiff([]byte(`{"resourceType":"Patient","active":true}`), got); d != "" {
				t.Errorf("%s: %s", got, d)
			}
			// A child without namespace is error E1, with its mark.
			for name, doc := range map[string]string{
				"xmlns-empty-on-the-child": `<Patient xmlns="{F}"><active xmlns="" value="true"/></Patient>`,
				"no-namespace-at-all":      `<Patient><active value="true"/></Patient>`,
			} {
				_, err := c.xmlUnmarshalPatient([]byte(rigorSub.Replace(doc)))
				if err == nil || !strings.Contains(strings.ToLower(err.Error()), "fhir namespace") {
					t.Errorf("%s: want an error with the mark \"FHIR namespace\", got %v", name, err)
				}
			}
		})
	}
}

// directCase is a document read straight into a generated type, as a negative or as
// its positive twin.
type directCase struct {
	name, kind, mark, doc string
}

func directCases() []directCase {
	const (
		patNeg = `<Patient xmlns="{F}">%s</Patient>`
	)
	pa := func(in string) string { return fmt.Sprintf(patNeg, in) }
	hn := func(in string) string { return `<name xmlns="{F}">` + in + `</name>` }
	ct := func(in string) string { return `<contact xmlns="{F}">` + in + `</contact>` }
	bu := func(in string) string {
		return `<Bundle xmlns="{F}"><type value="collection"/><entry><resource>` + in + `</resource></entry></Bundle>`
	}
	const xsi = "XMLSchema-instance"
	return []directCase{
		// E1 in a datatype and in a backbone.
		{"e1-datatype/negative", "humanname", "FHIR namespace", hn(`<family xmlns="" value="F"/>`)},
		{"e1-datatype/twin", "humanname", "", hn(`<family value="F"/>`)},
		{"e1-backbone/negative", "contact", "FHIR namespace", ct(`<gender xmlns="urn:zz:other" value="female"/>`)},
		{"e1-backbone/twin", "contact", "", ct(`<gender value="female"/>`)},
		// E2.
		{"e2-resource/negative", "patient", xsi, `<Patient xmlns="{F}" xmlns:xsi="{XSI}"><active value="true"/></Patient>`},
		{"e2-resource/twin", "patient", "", `<Patient xmlns="{F}" xmlns:foo="urn:zz:foo"><active value="true"/></Patient>`},
		{"e2-datatype/negative", "humanname", xsi, hn(`<family xmlns:q="{XSI}" value="F"/>`)},
		{"e2-datatype/twin", "humanname", "", hn(`<family xmlns:q="urn:zz:q" value="F"/>`)},
		{"e2-backbone/negative", "contact", xsi, ct(`<gender xmlns:q="{XSI}" value="female"/>`)},
		{"e2-backbone/twin", "contact", "", ct(`<gender xmlns:q="urn:zz:q" value="female"/>`)},
		// E3 inside an element (the document-level DOCTYPE is not seen by xml.Unmarshal).
		{"e3-resource/negative", "patient", "directive", pa(`<active value="true"/><!DOCTYPE x>`)},
		{"e3-resource/twin", "patient", "", pa(`<active value="true"/><!-- x -->`)},
		{"e3-datatype/negative", "humanname", "directive", hn(`<!DOCTYPE x><family value="F"/>`)},
		{"e3-datatype/twin", "humanname", "", hn(`<!-- x --><family value="F"/>`)},
		{"e3-in-a-skipped-element/negative", "patient", "directive", pa(`<zz><!DOCTYPE x></zz>`)},
		{"e3-in-a-skipped-element/twin", "patient", "", pa(`<zz><!-- x --></zz>`)},
		// E5.
		{"e5-resource/negative", "patient", "unexpected text", pa(`zz<active value="true"/>`)},
		{"e5-resource/twin", "patient", "", pa(" \t\r\n" + `<active value="true"/>`)},
		{"e5-datatype/negative", "humanname", "unexpected text", hn(`zz<family value="F"/>`)},
		{"e5-datatype/twin", "humanname", "", hn(" \t\r\n" + `<family value="F"/>`)},
		{"e5-backbone/negative", "contact", "unexpected text", ct(`zz<gender value="female"/>`)},
		{"e5-backbone/twin", "contact", "", ct(" \t\r\n" + `<gender value="female"/>`)},
		{"e5-primitive/negative", "humanname", "unexpected text", hn("<family value=\"F\">\u00a0</family>")},
		{"e5-primitive/twin", "humanname", "", hn(`<family value="F"> </family>`)},
		// E6.
		{"e6-contained/negative", "patient", "exactly one resource", pa(`<contained><Basic/><Basic/></contained>`)},
		{"e6-contained/twin", "patient", "", pa(`<contained><Basic/></contained>`)},
		{"e6-contained-empty/negative", "patient", "exactly one resource", pa(`<contained/>`)},
		{"e6-entry-resource/negative", "bundle", "exactly one resource", bu(`<Basic/><Basic/>`)},
		{"e6-entry-resource/twin", "bundle", "", bu(`<Basic/>`)},
		{"e6-unwrapped-with-wrapped/negative", "bundle", "exactly one resource",
			`<Bundle xmlns="{F}"><type value="collection"/><entry><Basic/><resource><Basic/></resource></entry></Bundle>`},
	}
}

// TestXMLUnmarshalDirectRules holds the element-level rules E1, E2, E3 (inside an
// element), E5 and E6 on a direct xml.Unmarshal into a resource, a datatype and a
// backbone: the guarantee does not depend on the document functions.
func TestXMLUnmarshalDirectRules(t *testing.T) {
	for _, c := range rigorCodecs() {
		t.Run(c.name, func(t *testing.T) {
			for _, tc := range directCases() {
				t.Run(tc.name, func(t *testing.T) {
					err := c.xmlUnmarshalInto[tc.kind]([]byte(rigorSub.Replace(tc.doc)))
					if tc.mark == "" {
						if err != nil {
							t.Fatalf("the twin must be read: %v", err)
						}
						return
					}
					if err == nil || !markMatches(err, tc.mark) {
						t.Fatalf("want an error with %q, got %v", tc.mark, err)
					}
				})
			}
		})
	}
}

// ---------------------------------------------------------------------------
// The two functions and the corpus-independent invariants
// ---------------------------------------------------------------------------

func TestXMLReportReturnsNilResourceAndFindingsBeforeTheError(t *testing.T) {
	// "With an error the report returns the nil resource, the findings found before
	// the error and the error": the unknown element comes before the text.
	doc := rigorSub.Replace(pat(`<zz/><name>text<family value="F"/></name>`))
	for _, c := range rigorCodecs() {
		t.Run(c.name, func(t *testing.T) {
			res, issues, err := c.unmarshalXMLReport([]byte(doc))
			if err == nil || !strings.Contains(err.Error(), "unexpected text") {
				t.Fatalf("want the E5 error, got %v", err)
			}
			if res != nil {
				t.Error("the resource must be nil")
			}
			want := expectedIssues(t, doc, []wantIssue{{"UnknownElement", "/Patient/zz[0]", `<zz/>`, 0, 0, 0}})
			if len(issues) != 1 || issues[0] != want[0] {
				t.Errorf("findings before the error: got %s, want %s", issuesString(issues), issuesString(want))
			}
		})
	}
}

func rigorSeedDocs() []string {
	var docs []string
	for _, cases := range [][]rigorCase{e1Cases(), e2Cases(), e3Cases(), e4Cases(), e5Cases(), e6Cases(), e7Cases(), findingCases(), knownLossCases()} {
		for _, tc := range cases {
			docs = append(docs, rigorSub.Replace(tc.doc))
		}
	}
	for _, name := range orcFixtureNames() {
		docs = append(docs, orcFixtures[name])
	}
	return docs
}

func jsonOf(c rigorCodec, res any) ([]byte, bool) {
	if res == nil {
		return nil, true
	}
	b, err := c.marshalJSON(res)
	return b, err == nil
}
