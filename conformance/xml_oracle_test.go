package conformance

// Tests of the independent oracle itself (contract 002-tests.md, section 6,
// "Tests propios del oraculo"). They do not touch the generated packages and do not
// need the planned API, so they run today. The expected values are read in the
// specification (specs/ StructureDefinitions, checked by hand) or in the XML text.

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

var orcVersions = []string{"r4", "r4b", "r5"}

func orcSpecFor(t *testing.T, version string) *orcSpec {
	t.Helper()
	s, err := orcLoadSpec(version)
	if err != nil {
		t.Fatalf("loading the %s specification: %v", version, err)
	}
	return s
}

func orcFind(children []orcChild, name string) (orcChild, bool) {
	for _, c := range children {
		if c.Name == name {
			return c, true
		}
	}
	return orcChild{}, false
}

func orcNames(children []orcChild) []string {
	out := make([]string, len(children))
	for i, c := range children {
		out[i] = c.Name
	}
	return out
}

func orcKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ---------------------------------------------------------------------------
// The resolver, against what the StructureDefinitions say
// ---------------------------------------------------------------------------

func TestOracleSpecResourceCounts(t *testing.T) {
	// Counted in specs/<v>/profiles-resources.json: the StructureDefinitions of kind
	// resource, derivation specialization, abstract false (R4 146, R4B 141, R5 158).
	want := map[string]int{"r4": 146, "r4b": 141, "r5": 158}
	for _, v := range orcVersions {
		s := orcSpecFor(t, v)
		if got := len(s.resources); got != want[v] {
			t.Errorf("%s: %d concrete resource types, want %d", v, got, want[v])
		}
		for _, abstract := range []string{"Resource", "DomainResource"} {
			if s.resources[abstract] {
				t.Errorf("%s: %s is abstract and cannot be a document root", v, abstract)
			}
		}
		if !s.resources["Patient"] || !s.resources["Bundle"] {
			t.Errorf("%s: Patient or Bundle is missing", v)
		}
	}
}

func TestOracleResolverPatient(t *testing.T) {
	for _, v := range orcVersions {
		t.Run(v, func(t *testing.T) {
			s := orcSpecFor(t, v)
			pt, _ := s.rootType("Patient")
			kids := s.children(pt)

			// Patient.deceased[x] is one element with two types, boolean and dateTime
			// (Patient.json of the version): the variants share one rank and one cardinality.
			b, okB := orcFind(kids, "deceasedBoolean")
			d, okD := orcFind(kids, "deceasedDateTime")
			if !okB || !okD {
				t.Fatalf("deceased[x] variants missing: %v", orcNames(kids))
			}
			if b.Rank != d.Rank || b.Group != d.Group || !b.Max1 || !d.Max1 || !b.Choice {
				t.Errorf("deceased[x] variants must share rank and group and be 0..1: %+v %+v", b, d)
			}
			if b.Type.Cat != orcPrimitive || d.Type.Cat != orcPrimitive {
				t.Errorf("deceased[x] variants are primitives: %v %v", b.Type, d.Type)
			}
			if _, ok := orcFind(kids, "deceased[x]"); ok {
				t.Error("the [x] name is not an element name")
			}
			if _, ok := orcFind(kids, "deceased"); ok {
				t.Error("a choice has no element named without the type")
			}

			// The inherited elements come first, in the order of Resource and
			// DomainResource: id, meta, implicitRules, language, text, contained,
			// extension, modifierExtension, then the elements of Patient.
			wantOrder := []string{"id", "meta", "implicitRules", "language", "text", "contained",
				"extension", "modifierExtension", "identifier", "active", "name"}
			got := orcNames(kids)
			for i, name := range wantOrder {
				if got[i] != name {
					t.Fatalf("child %d is %q, want %q (children %v)", i, got[i], name, got)
				}
			}
			ext, _ := orcFind(kids, "extension")
			text, _ := orcFind(kids, "text")
			ident, _ := orcFind(kids, "identifier")
			if !(text.Rank < ext.Rank && ext.Rank < ident.Rank) {
				t.Errorf("extension (%d) goes after text (%d) and before identifier (%d)", ext.Rank, text.Rank, ident.Rank)
			}
			if id, _ := orcFind(kids, "id"); id.Rank != 0 || !id.Max1 {
				t.Errorf("Patient.id is the first element, 0..1: %+v", id)
			}
			if name, _ := orcFind(kids, "name"); name.Max1 || name.Type.Cat != orcComplex || name.Type.SD != "HumanName" {
				t.Errorf("Patient.name is 0..* HumanName: %+v", name)
			}

			// Patient.contained is of type Resource: a wrapper, 0..*.
			if c, _ := orcFind(kids, "contained"); c.Type.Cat != orcWrapper || c.Max1 {
				t.Errorf("Patient.contained is a 0..* wrapper: %+v", c)
			}
			// Patient.contact is a backbone element: its children come from its own path.
			contact, _ := orcFind(kids, "contact")
			if contact.Type.Cat != orcComplex || contact.Type.Path != "Patient.contact" {
				t.Fatalf("Patient.contact: %+v", contact)
			}
			if got := orcKeys(s.attrs(contact.Type)); strings.Join(got, ",") != "id" {
				t.Errorf("a backbone element has the attribute id only, got %v", got)
			}
			if got := orcKeys(s.attrs(pt)); len(got) != 0 {
				t.Errorf("a resource has no attributes (Resource.id is an element), got %v", got)
			}
			// A primitive: extension is its only element and id, value its attributes.
			gender, _ := orcFind(kids, "gender")
			if gender.Type.Cat != orcPrimitive {
				t.Fatalf("Patient.gender is a primitive: %+v", gender)
			}
			if got := orcNames(s.children(gender.Type)); strings.Join(got, ",") != "extension" {
				t.Errorf("a primitive has only extension, got %v", got)
			}
			if got := orcKeys(s.attrs(gender.Type)); strings.Join(got, ",") != "id,value" {
				t.Errorf("a primitive has the attributes id and value, got %v", got)
			}
			// Patient.id is typed with a FHIRPath system type in the snapshot; the fhir-type
			// extension says it is a primitive.
			if id, _ := orcFind(kids, "id"); id.Type.Cat != orcPrimitive {
				t.Errorf("Patient.id is a primitive: %+v", id)
			}
		})
	}
}

func TestOracleResolverWrappers(t *testing.T) {
	// Elements of type Resource, read in the snapshots: Patient.contained (DomainResource),
	// Bundle.entry.resource, Bundle.entry.response.outcome, Parameters.parameter.resource
	// and, in R5 only, Bundle.issues.
	for _, v := range orcVersions {
		t.Run(v, func(t *testing.T) {
			s := orcSpecFor(t, v)
			wrapper := func(sd, path, name string) {
				t.Helper()
				c, ok := orcFind(s.children(orcType{Cat: orcComplex, SD: sd, Path: path}), name)
				if !ok {
					t.Errorf("%s.%s is missing", path, name)
				} else if c.Type.Cat != orcWrapper {
					t.Errorf("%s.%s should be a wrapper: %+v", path, name, c.Type)
				}
			}
			wrapper("Bundle", "Bundle.entry", "resource")
			wrapper("Bundle", "Bundle.entry.response", "outcome")
			wrapper("Parameters", "Parameters.parameter", "resource")
			wrapper("Patient", "Patient", "contained")
			bundle, _ := s.rootType("Bundle")
			_, hasIssues := orcFind(s.children(bundle), "issues")
			if hasIssues != (v == "r5") {
				t.Errorf("Bundle.issues exists only in R5, got %v in %s", hasIssues, v)
			}
			if hasIssues {
				wrapper("Bundle", "Bundle", "issues")
			}
			// Bundle.entry itself is a backbone, not a wrapper.
			entry, _ := orcFind(s.children(bundle), "entry")
			if entry.Type.Cat != orcComplex || entry.Max1 {
				t.Errorf("Bundle.entry is a 0..* backbone: %+v", entry)
			}
			// The unwrapped form is read inside a backbone, not in the resource itself.
			if !orcUnwrappable(entry.Type) {
				t.Error("Bundle.entry holds a resource field: the unwrapped form is read there")
			}
			if orcUnwrappable(bundle) {
				t.Error("the resource itself does not read the unwrapped form")
			}
		})
	}
}

func TestOracleResolverExtensionAndChoices(t *testing.T) {
	for _, v := range orcVersions {
		t.Run(v, func(t *testing.T) {
			s := orcSpecFor(t, v)
			ext := orcType{Cat: orcComplex, SD: "Extension", Path: "Extension"}
			// Extension.url is an attribute, as are Extension.id and nothing else.
			if got := orcKeys(s.attrs(ext)); strings.Join(got, ",") != "id,url" {
				t.Errorf("Extension attributes: %v", got)
			}
			kids := s.children(ext)
			if kids[0].Name != "extension" || kids[0].Max1 {
				t.Errorf("the first element of Extension is extension 0..*: %+v", kids[0])
			}
			str, _ := orcFind(kids, "valueString")
			q, _ := orcFind(kids, "valueQuantity")
			cc, _ := orcFind(kids, "valueCodeableConcept")
			dt, _ := orcFind(kids, "valueDateTime")
			if str.Type.Cat != orcPrimitive || q.Type.Cat != orcComplex || cc.Type.SD != "CodeableConcept" || dt.Type.Cat != orcPrimitive {
				t.Errorf("value[x] variants: %+v %+v %+v %+v", str, q, cc, dt)
			}
			if str.Rank != q.Rank || str.Rank != cc.Rank || str.Rank != dt.Rank {
				t.Errorf("all the variants of value[x] share one rank")
			}
			if str.Rank <= kids[0].Rank {
				t.Errorf("value[x] goes after extension")
			}
			// HumanName.family is 0..1 and HumanName.given is 0..*.
			hn := orcType{Cat: orcComplex, SD: "HumanName", Path: "HumanName"}
			fam, _ := orcFind(s.children(hn), "family")
			giv, _ := orcFind(s.children(hn), "given")
			if !fam.Max1 || giv.Max1 {
				t.Errorf("HumanName.family 0..1, given 0..*: %+v %+v", fam, giv)
			}
		})
	}
}

func TestOracleResolverNarrative(t *testing.T) {
	for _, v := range orcVersions {
		t.Run(v, func(t *testing.T) {
			s := orcSpecFor(t, v)
			nar := orcType{Cat: orcComplex, SD: "Narrative", Path: "Narrative"}
			kids := s.children(nar)
			// Narrative.div has type xhtml, which is a primitive-type in the
			// StructureDefinitions: the xhtml rule goes before the primitive rule.
			div, ok := orcFind(kids, "div")
			if !ok || div.Type.Cat != orcXHTML {
				t.Fatalf("Narrative.div is an xhtml subtree: %+v", div)
			}
			if sd := s.SDs["xhtml"]; sd == nil || sd.Kind != "primitive-type" {
				t.Fatalf("the premise of the test: xhtml is a primitive-type, got %+v", sd)
			}
			status, _ := orcFind(kids, "status")
			if status.Type.Cat != orcPrimitive {
				t.Errorf("Narrative.status is a primitive: %+v", status)
			}
			if got := strings.Join(orcNames(kids), ","); got != "extension,status,div" {
				t.Errorf("Narrative children: %s", got)
			}
			if got := orcKeys(s.attrs(nar)); strings.Join(got, ",") != "id" {
				t.Errorf("Narrative attributes: %v", got)
			}
			if got := s.children(orcType{Cat: orcXHTML}); len(got) != 0 {
				t.Errorf("an xhtml subtree has no FHIR children: %v", got)
			}
		})
	}
}

func TestOracleResolverContentReference(t *testing.T) {
	// Questionnaire.item.item has no type: it is a contentReference to
	// #Questionnaire.item, so its children are those of Questionnaire.item.
	for _, v := range orcVersions {
		t.Run(v, func(t *testing.T) {
			s := orcSpecFor(t, v)
			q, _ := s.rootType("Questionnaire")
			item, ok := orcFind(s.children(q), "item")
			if !ok || item.Type.Path != "Questionnaire.item" {
				t.Fatalf("Questionnaire.item: %+v", item)
			}
			top := s.children(item.Type)
			inner, ok := orcFind(top, "item")
			if !ok {
				t.Fatal("Questionnaire.item.item is missing")
			}
			if inner.Type.Cat != orcComplex || inner.Type.Path != "Questionnaire.item" || inner.Type.SD != "Questionnaire" {
				t.Fatalf("Questionnaire.item.item must resolve to Questionnaire.item: %+v", inner.Type)
			}
			again := s.children(inner.Type)
			if strings.Join(orcNames(top), ",") != strings.Join(orcNames(again), ",") || len(top) < 10 {
				t.Errorf("the nested item has the children of item:\n%v\n%v", orcNames(top), orcNames(again))
			}
			if linkId, _ := orcFind(top, "linkId"); !linkId.Max1 || linkId.Type.Cat != orcPrimitive {
				t.Errorf("Questionnaire.item.linkId: %+v", linkId)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Tree, serializer, locations
// ---------------------------------------------------------------------------

func TestOracleParseSkipsNamespaceDeclarations(t *testing.T) {
	// Declarations are not attributes (Namespaces in XML section 3); xml:lang is an
	// attribute in the XML namespace; q:value with q unbound keeps the prefix as its
	// space, which is how encoding/xml reports it.
	const doc = `<a xmlns="urn:a" xmlns:p="urn:p" p:x="1" xml:lang="en" q:v="2" y="3"/>`
	tr, err := orcParse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	r := tr.root()
	want := []xml.Attr{
		orcAttr("urn:p", "x", "1"), orcAttr(xmlNS, "lang", "en"), orcAttr("q", "v", "2"), orcAttr("", "y", "3"),
	}
	if len(r.Attrs) != len(want) {
		t.Fatalf("attributes %v, want %v", r.Attrs, want)
	}
	for i := range want {
		if r.Attrs[i] != want[i] {
			t.Errorf("attribute %d: %v, want %v", i, r.Attrs[i], want[i])
		}
	}
	if r.Name != orcName("urn:a", "a") {
		t.Errorf("name %v", r.Name)
	}
}

func TestOracleSerializerOffsets(t *testing.T) {
	// A hand-built tree and its text, written out by hand. The offsets are those of
	// contract section 4: after the '>' of the start tag, after "/>" for an empty
	// element, after "?>" for a PI.
	idElem := &orcNode{Kind: orcElement, Name: orcName(fhirNS, "id"), Attrs: []xml.Attr{orcAttr("", "value", "p")}}
	fam := &orcNode{Kind: orcElement, Name: orcName(fhirNS, "family"), Attrs: []xml.Attr{orcAttr("", "value", "f&<")}}
	name := &orcNode{Kind: orcElement, Name: orcName(fhirNS, "name"), Kids: []*orcNode{fam}}
	pi := &orcNode{Kind: orcPI, Name: orcName("", "zz"), Text: "d"}
	other := &orcNode{Kind: orcElement, Name: orcName("urn:o", "x"), Attrs: []xml.Attr{orcAttr("urn:q", "k", "v")}}
	root := &orcNode{Kind: orcElement, Name: orcName(fhirNS, "Patient"),
		Kids: []*orcNode{idElem, {Kind: orcText, Text: "\n"}, name, pi, other}}
	tr := &orcTree{Top: &orcNode{Kind: orcDoc, Kids: []*orcNode{
		{Kind: orcDecl, Text: `version="1.0" encoding="UTF-8"`}, {Kind: orcComment, Text: " c "}, root}}}

	data, offs := orcSerialize(tr)
	const want = `<?xml version="1.0" encoding="UTF-8"?><!-- c --><Patient xmlns="http://hl7.org/fhir">` +
		`<id value="p"/>` + "\n" + `<name><family value="f&amp;&lt;"/></name><?zz d?>` +
		`<x xmlns="urn:o" k:=""/></Patient>`
	// The attribute with a namespace is written with a generated prefix, declared on its element.
	const wantOther = `<x xmlns="urn:o" p0:k="v" xmlns:p0="urn:q"/>`
	text := strings.Replace(want, `<x xmlns="urn:o" k:=""/>`, wantOther, 1)
	if string(data) != text {
		t.Fatalf("serialization:\n got %s\nwant %s", data, text)
	}
	end := func(tag string) int64 { return int64(strings.Index(text, tag) + len(tag)) }
	checks := []struct {
		n    *orcNode
		want int64
	}{
		{root, end(`<Patient xmlns="http://hl7.org/fhir">`)},
		{idElem, end(`<id value="p"/>`)},
		{name, end(`<name>`)},
		{fam, end(`<family value="f&amp;&lt;"/>`)},
		{pi, end(`<?zz d?>`)},
		{other, end(wantOther)},
	}
	for _, c := range checks {
		if offs[c.n] != c.want {
			t.Errorf("offset of %v: %d, want %d", c.n.Name, offs[c.n], c.want)
		}
	}
	// And the tree reads back as the same tree.
	back, err := orcParse(data)
	if err != nil {
		t.Fatal(err)
	}
	if d := orcTreeEqual(tr.Top, back.Top); d != "" {
		t.Errorf("round trip: %s", d)
	}
}

func TestOracleLocations(t *testing.T) {
	// Grammar v1: the root has no index; every other segment has the index among the
	// siblings with the same expanded name, from 0, unknown elements included; an
	// element outside the FHIR namespace is {uri}local.
	const doc = `<Bundle xmlns="http://hl7.org/fhir"><entry><resource><Patient><name/><name><family/></name></Patient></resource></entry>` +
		`<foo/><entry/><foo/><foo xmlns="urn:o"/><foo xmlns="urn:o"/></Bundle>`
	tr, err := orcParse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	locs := orcLocations(tr)
	var got []string
	var collect func(n *orcNode)
	collect = func(n *orcNode) {
		for _, k := range n.Kids {
			if k.Kind == orcElement {
				got = append(got, locs[k])
				collect(k)
			}
		}
	}
	collect(tr.Top)
	want := []string{
		"/Bundle",
		"/Bundle/entry[0]",
		"/Bundle/entry[0]/resource[0]",
		"/Bundle/entry[0]/resource[0]/Patient[0]",
		"/Bundle/entry[0]/resource[0]/Patient[0]/name[0]",
		"/Bundle/entry[0]/resource[0]/Patient[0]/name[1]",
		"/Bundle/entry[0]/resource[0]/Patient[0]/name[1]/family[0]",
		"/Bundle/foo[0]",
		"/Bundle/entry[1]",
		"/Bundle/foo[1]",
		"/Bundle/{urn:o}foo[0]",
		"/Bundle/{urn:o}foo[1]",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("locations:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if s := orcAttrSegment(orcName("", "value")); s != "@value" {
		t.Errorf("attribute segment %q", s)
	}
	if s := orcAttrSegment(orcName(xmlNS, "lang")); s != "@{http://www.w3.org/XML/1998/namespace}lang" {
		t.Errorf("attribute segment %q", s)
	}
	if s := orcAttrSegment(orcName("q", "value")); s != "@{q}value" {
		t.Errorf("an undeclared prefix stays as written: %q", s)
	}
}

func TestOracleLineCol(t *testing.T) {
	// Offsets in bytes, line = 1 + the '\n' before, column = bytes since the last '\n' + 1.
	// "é" is two bytes and "€" three; CRLF counts one '\n'.
	data := []byte("ab\r\ncé€d\n\nx")
	cases := []struct {
		off       int64
		line, col int
	}{
		{0, 1, 1}, {2, 1, 3}, {4, 2, 1}, {5, 2, 2}, {7, 2, 4}, {10, 2, 7}, {11, 2, 8}, {12, 3, 1}, {13, 4, 1}, {14, 4, 2},
	}
	for _, c := range cases {
		line, col := orcLineCol(data, c.off)
		if line != c.line || col != c.col {
			t.Errorf("offset %d: %d:%d, want %d:%d", c.off, line, col, c.line, c.col)
		}
	}
}

// orcDecoderView is what encoding/xml itself says about a document: the offset and
// the position at the end of each start tag and PI, keyed by location. It is the
// check of the oracle against the decoder the reader is built on.
type orcDecoderView struct {
	elems map[string]orcIssue
	pis   []orcIssue // Location is the container's
}

func orcDecoderOf(data []byte) (*orcDecoderView, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	v := &orcDecoderView{elems: map[string]orcIssue{}}
	type frame struct {
		loc  string
		seen map[xml.Name]int
	}
	stack := []*frame{{loc: "", seen: map[xml.Name]int{}}}
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return v, nil
		}
		if err != nil {
			return nil, err
		}
		line, col := d.InputPos()
		off := d.InputOffset()
		switch t := tok.(type) {
		case xml.StartElement:
			top := stack[len(stack)-1]
			var loc string
			if len(stack) == 1 {
				loc = "/" + orcSegment(t.Name)
			} else {
				loc = fmt.Sprintf("%s/%s[%d]", top.loc, orcSegment(t.Name), top.seen[t.Name])
			}
			top.seen[t.Name]++
			v.elems[loc] = orcIssue{Location: loc, Offset: off, Line: line, Column: col}
			stack = append(stack, &frame{loc: loc, seen: map[xml.Name]int{}})
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.ProcInst:
			if t.Target == "xml" {
				continue
			}
			loc := stack[len(stack)-1].loc
			if loc == "" {
				loc = "/"
			}
			v.pis = append(v.pis, orcIssue{Location: loc, Offset: off, Line: line, Column: col})
		}
	}
}

func TestOracleLineColMatchesInputPos(t *testing.T) {
	// The line and column derived from the offset are what Decoder.InputPos reports
	// at the end of each start tag, on documents with several lines, CRLF and
	// multi-byte characters.
	docs := []string{
		"<a>\n  <b x=\"é€\"/>\r\n  <c>\n\n</c><d\n/></a>",
		"<?xml version=\"1.0\"?>\n<!-- é -->\n<a><b/>\r\n<?pi é?><c/></a>",
	}
	for _, doc := range docs {
		view, err := orcDecoderOf([]byte(doc))
		if err != nil {
			t.Fatal(err)
		}
		for loc, x := range view.elems {
			line, col := orcLineCol([]byte(doc), x.Offset)
			if line != x.Line || col != x.Column {
				t.Errorf("%s: oracle %d:%d, decoder %d:%d", loc, line, col, x.Line, x.Column)
			}
		}
		for _, x := range view.pis {
			line, col := orcLineCol([]byte(doc), x.Offset)
			if line != x.Line || col != x.Column {
				t.Errorf("PI in %s: oracle %d:%d, decoder %d:%d", x.Location, line, col, x.Line, x.Column)
			}
		}
	}
}

// ---------------------------------------------------------------------------
// The mutator
// ---------------------------------------------------------------------------

func TestOracleMutatorHandCase(t *testing.T) {
	// An unknown element inserted after <family/> in the second name of a Patient. The
	// text is written out by hand, so the expected location and offset are found in
	// it, not in the code under test.
	const doc = "<Patient xmlns=\"http://hl7.org/fhir\">\n  <name><family value=\"a\"/></name>\n  <name><family value=\"b\"/></name>\n</Patient>"
	tr, err := orcParse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	root := tr.root()
	var second *orcNode
	for _, k := range root.Kids {
		if k.Kind == orcElement {
			second = k
		}
	}
	u := orcFHIRElem("zz")
	second.Kids = append(second.Kids, u)
	data, offs := orcSerialize(tr)
	const out = "<Patient xmlns=\"http://hl7.org/fhir\">\n  <name><family value=\"a\"/></name>\n  <name><family value=\"b\"/><zz/></name>\n</Patient>"
	if string(data) != out {
		t.Fatalf("serialization:\n%s\nwant\n%s", data, out)
	}
	got := orcResolve(tr, data, offs, []orcIssueSpec{{Kind: "UnknownElement", Node: u}})
	tag := "<zz/>"
	wantOff := int64(strings.Index(out, tag) + len(tag))
	// The text up to and including <zz/> has two newlines before it: line 3. The
	// last '\n' is the one after the first name; "  <name><family value=\"b\"/><zz/>" is 33 bytes.
	want := []orcIssue{{Kind: "UnknownElement", Location: "/Patient/name[1]/zz[0]", Offset: wantOff, Line: 3, Column: 33}}
	if len(got) != 1 || got[0] != want[0] {
		t.Errorf("got %v, want %v", orcIssuesString(got), orcIssuesString(want))
	}
}

// orcFixtures are small documents valid in the three versions, used to run every
// mutation class without the corpus.
var orcFixtures = map[string]string{
	"patient": `<?xml version="1.0" encoding="UTF-8"?>
<Patient xmlns="http://hl7.org/fhir">
  <id value="p1"/>
  <text><status value="generated"/><div xmlns="http://www.w3.org/1999/xhtml">hello <b>w</b></div></text>
  <contained><Basic><id value="b1"/></Basic></contained>
  <extension url="http://example.org/x"><valueString value="s"/></extension>
  <active value="true"/>
  <name><family value="F"/><given value="a"/><given value="b"/></name>
  <gender value="male"/>
  <deceasedBoolean value="false"/>
  <contact><gender value="female"/></contact>
</Patient>`,
	"bundle": `<Bundle xmlns="http://hl7.org/fhir">
  <type value="transaction-response"/>
  <entry>
    <resource><Patient><id value="p"/></Patient></resource>
    <response><status value="200"/><outcome><OperationOutcome><id value="o"/></OperationOutcome></outcome></response>
  </entry>
</Bundle>`,
}

func orcFixtureNames() []string {
	out := make([]string, 0, len(orcFixtures))
	for k := range orcFixtures {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// orcCheckApplied checks a mutated document against the decoder: it must read, and
// each expected finding must sit at the offset, line and column the decoder reports
// for the same location.
func orcCheckApplied(t *testing.T, a orcApplied) {
	t.Helper()
	view, err := orcDecoderOf(a.Data)
	if err != nil {
		// A document that is not well-formed at the XML level cannot carry an
		// expectation of the reader; the mutations only make FHIR-level errors.
		t.Fatalf("%s: the mutated document is not well-formed XML: %v\n%s", a.Class, err, a.Data)
	}
	for _, x := range a.Issues {
		switch x.Kind {
		case "ProcessingInstruction":
			found := false
			for _, p := range view.pis {
				if p.Location == x.Location && p.Offset == x.Offset && p.Line == x.Line && p.Column == x.Column {
					found = true
				}
			}
			if !found {
				t.Errorf("%s: no PI in %s at %d (%d:%d) according to the decoder: %v", a.Class, x.Location, x.Offset, x.Line, x.Column, view.pis)
			}
		default:
			loc := x.Location
			if i := strings.LastIndex(loc, "/@"); i >= 0 {
				loc = loc[:i]
			}
			d, ok := view.elems[loc]
			if !ok {
				t.Errorf("%s: the decoder has no element at %s\n%s", a.Class, loc, a.Data)
				continue
			}
			if d.Offset != x.Offset || d.Line != x.Line || d.Column != x.Column {
				t.Errorf("%s: %s oracle %d (%d:%d), decoder %d (%d:%d)", a.Class, loc, x.Offset, x.Line, x.Column, d.Offset, d.Line, d.Column)
			}
		}
	}
}

func TestOracleMutationClassesOnFixtures(t *testing.T) {
	for _, v := range orcVersions {
		spec := orcSpecFor(t, v)
		applied := map[string]int{}
		for _, name := range orcFixtureNames() {
			orig, err := orcParse([]byte(orcFixtures[name]))
			if err != nil {
				t.Fatal(err)
			}
			// The fixture must be clean for the oracle: every element is defined.
			if _, unknown := spec.walk(orig); len(unknown) != 0 {
				t.Fatalf("%s/%s: elements the specification does not define: %d", v, name, len(unknown))
			}
			for _, mu := range orcMutations() {
				for seed := uint64(1); seed <= 8; seed++ {
					a, ok := orcMutate(spec, orig, mu, seed)
					if !ok {
						continue
					}
					applied[mu.Class]++
					if (a.Want.ErrMark != "") == (len(a.Issues) > 0) && a.Want.ErrMark != "" {
						t.Errorf("%s: a mutation expects an error or findings, not both", mu.Class)
					}
					orcCheckApplied(t, a)
				}
			}
		}
		for _, mu := range orcMutations() {
			if applied[mu.Class] == 0 {
				t.Errorf("%s: the mutation class %s never applied to a fixture", v, mu.Class)
			}
		}
	}
}

func TestOracleMutatorExpectsWhatTheClassSays(t *testing.T) {
	// One fixed result per class on the patient fixture, with the structure of the
	// expectation checked by hand: the kind or the mark, and the node it points at.
	spec := orcSpecFor(t, "r4")
	orig, _ := orcParse([]byte(orcFixtures["patient"]))
	for _, mu := range orcMutations() {
		a, ok := orcMutate(spec, orig, mu, 7)
		if !ok {
			continue
		}
		switch mu.Class {
		case "unknown-element":
			if len(a.Issues) != 1 || a.Issues[0].Kind != "UnknownElement" || !strings.HasSuffix(a.Issues[0].Location, "/zzUnknown[0]") {
				t.Errorf("%s: %v", mu.Class, orcIssuesString(a.Issues))
			}
		case "unknown-attribute":
			if len(a.Issues) != 1 || a.Issues[0].Kind != "UnknownAttribute" || !strings.HasSuffix(a.Issues[0].Location, "/@zzAttr") {
				t.Errorf("%s: %v", mu.Class, orcIssuesString(a.Issues))
			}
		case "namespace-on-known-attribute":
			if len(a.Issues) != 1 || !strings.HasSuffix(a.Issues[0].Location, "/@{urn:zz:a}value") && !strings.HasSuffix(a.Issues[0].Location, "/@{urn:zz:a}id") && !strings.HasSuffix(a.Issues[0].Location, "/@{urn:zz:a}url") {
				t.Errorf("%s: %v", mu.Class, orcIssuesString(a.Issues))
			}
		case "repeat-singleton", "second-choice-variant":
			if len(a.Issues) != 1 || a.Issues[0].Kind != "DuplicateElement" {
				t.Errorf("%s: %v", mu.Class, orcIssuesString(a.Issues))
			}
		case "swap-adjacent":
			if len(a.Issues) != 1 || a.Issues[0].Kind != "OutOfOrderElement" {
				t.Errorf("%s: %v", mu.Class, orcIssuesString(a.Issues))
			}
		case "inside-xhtml":
			if a.Want.ErrMark != "" || len(a.Issues) != 0 {
				t.Errorf("%s expects nothing", mu.Class)
			}
		case "processing-instruction":
			if len(a.Issues) != 1 || a.Issues[0].Kind != "ProcessingInstruction" {
				t.Errorf("%s: %v", mu.Class, orcIssuesString(a.Issues))
			}
		default:
			if a.Want.ErrMark == "" {
				t.Errorf("%s: an error was expected", mu.Class)
			}
		}
	}
}

// ---------------------------------------------------------------------------
// The oracle against the whole corpus
// ---------------------------------------------------------------------------

func orcCorpusFiles(t *testing.T, version string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(examplesDir, version, "xml", "*.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Skipf("no %s XML corpus in %s: run scripts/fetch-examples.sh", version, examplesDir)
	}
	sort.Strings(files)
	// A tree of the 23 MB dataelements.xml takes 700 MB of memory. The oracle works on the
	// documents up to orcMaxDocBytes: the few larger ones are collections of definitions,
	// and the round-trip inventory (TestRoundTrip) already reads them.
	kept := files[:0]
	skipped := 0
	for _, f := range files {
		if fi, err := os.Stat(f); err == nil && fi.Size() > orcMaxDocBytes {
			skipped++
			continue
		}
		kept = append(kept, f)
	}
	if skipped > 0 {
		t.Logf("%s: %d documents above %d MB are left out of the tree-based oracle tests", version, skipped, orcMaxDocBytes>>20)
	}
	return kept
}

// orcMaxDocBytes bounds the size of a corpus document the oracle builds a tree of.
const orcMaxDocBytes = 2 << 20

// TestOracleCorpusConsistency walks every official example with the resolver. The
// corpus is valid FHIR XML, so the resolver must define every element, the ranks of
// the siblings must not decrease, and no 0..1 element may repeat. That checks the
// resolver against 3600 documents it was not written from; it also reads each
// document, writes it back and reads it again.
func TestOracleCorpusConsistency(t *testing.T) {
	for _, v := range orcVersions {
		t.Run(v, func(t *testing.T) {
			spec := orcSpecFor(t, v)
			start := time.Now()
			files := orcCorpusFiles(t, v)
			var elems int
			for _, path := range files {
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				tr, err := orcParse(data)
				if err != nil {
					t.Errorf("%s: %v", filepath.Base(path), err)
					continue
				}
				known, unknown := spec.walk(tr)
				elems += len(known)
				if len(unknown) > 0 {
					t.Errorf("%s: %d elements the resolver does not define, first %v", filepath.Base(path), len(unknown), unknown[0].Name)
					continue
				}
				if msg := orcCheckOrderAndCardinality(spec, known); msg != "" {
					t.Errorf("%s: %s", filepath.Base(path), msg)
				}
				out, _ := orcSerialize(tr)
				back, err := orcParse(out)
				if err != nil {
					t.Errorf("%s: the serialization does not read: %v", filepath.Base(path), err)
					continue
				}
				if d := orcTreeEqual(tr.Top, back.Top); d != "" {
					t.Errorf("%s: the round trip changed the tree: %s", filepath.Base(path), d)
				}
			}
			t.Logf("%s: %d documents, %d defined elements, %v", v, len(files), elems, time.Since(start).Round(time.Millisecond))
		})
	}
}

// orcCheckOrderAndCardinality verifies, for each parent, that the element children
// keep a non-decreasing rank and that no 0..1 element (or choice) repeats.
func orcCheckOrderAndCardinality(spec *orcSpec, known []*orcElem) string {
	type state struct {
		high int
		seen map[string]bool
	}
	states := map[*orcNode]*state{}
	for _, e := range known {
		if e.Def == nil {
			continue
		}
		st := states[e.Parent]
		if st == nil {
			st = &state{high: -1, seen: map[string]bool{}}
			states[e.Parent] = st
		}
		if e.Def.Rank < st.high {
			return fmt.Sprintf("element %s is out of order", e.N.Name.Local)
		}
		st.high = e.Def.Rank
		if e.Def.Max1 {
			if st.seen[e.Def.Group] {
				return fmt.Sprintf("element %s repeats a 0..1 element", e.N.Name.Local)
			}
			st.seen[e.Def.Group] = true
		}
	}
	return ""
}

// TestOracleMutatorOnCorpusSample applies every class to a sample of the corpus and
// checks the offsets, lines and columns against the decoder. It also measures what
// the oracle and the mutator alone cost per mutation, which fixes the size of the
// metamorphic test.
func TestOracleMutatorOnCorpusSample(t *testing.T) {
	const stride = 25 // every 25th document
	for _, v := range orcVersions {
		t.Run(v, func(t *testing.T) {
			spec := orcSpecFor(t, v)
			files := orcCorpusFiles(t, v)
			applied := map[string]int{}
			var docs, total int
			var bytesRead int64
			start := time.Now()
			for i := 0; i < len(files); i += stride {
				data, err := os.ReadFile(files[i])
				if err != nil {
					t.Fatal(err)
				}
				orig, err := orcParse(data)
				if err != nil {
					t.Fatal(err)
				}
				docs++
				bytesRead += int64(len(data))
				for _, mu := range orcMutations() {
					a, ok := orcMutate(spec, orig, mu, uint64(i)+1)
					if !ok {
						continue
					}
					applied[mu.Class]++
					total++
					orcCheckApplied(t, a)
				}
			}
			el := time.Since(start)
			t.Logf("%s: %d documents (%d KB), %d mutations in %v (%v per mutation, decoder check included)",
				v, docs, bytesRead/1024, total, el.Round(time.Millisecond), (el / time.Duration(max(total, 1))).Round(time.Microsecond))
			for _, mu := range orcMutations() {
				t.Logf("  %-30s %d", mu.Class, applied[mu.Class])
			}
		})
	}
}

// TestOracleMutatorTiming times the oracle and the mutator alone (no reader, no
// decoder check) over every 5th document, one mutation of each class. It fixes the
// size of the metamorphic test, which adds the reader's time to this one.
//
// It takes 19 s, so it runs only with XML_ORACLE_TIMING=1.
func TestOracleMutatorTiming(t *testing.T) {
	if os.Getenv("XML_ORACLE_TIMING") == "" {
		t.Skip("sizing aid: set XML_ORACLE_TIMING=1 to run it")
	}
	const stride = 5
	for _, v := range orcVersions {
		t.Run(v, func(t *testing.T) {
			spec := orcSpecFor(t, v)
			files := orcCorpusFiles(t, v)
			var docs, total int
			var bytesRead int64
			start := time.Now()
			for i := 0; i < len(files); i += stride {
				data, err := os.ReadFile(files[i])
				if err != nil {
					t.Fatal(err)
				}
				orig, err := orcParse(data)
				if err != nil {
					t.Fatal(err)
				}
				docs++
				bytesRead += int64(len(data))
				for _, mu := range orcMutations() {
					if _, ok := orcMutate(spec, orig, mu, uint64(i)+1); ok {
						total++
					}
				}
			}
			el := time.Since(start)
			t.Logf("%s: every %dth of %d documents: %d documents (%d KB), %d mutations, oracle+mutator alone %v (%v per mutation)",
				v, stride, len(files), docs, bytesRead/1024, total, el.Round(time.Millisecond), (el / time.Duration(max(total, 1))).Round(time.Microsecond))
		})
	}
}
