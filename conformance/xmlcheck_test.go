package conformance

// Oracles for the narrative tests (contract 001, section D). They are test
// code, independent of the library's implementation.
//
//   - O1 (exact tree): parses with encoding/xml and compares elements,
//     attributes and text by expanded name, ignoring xmlns declarations.
//   - O2 (strict well-formedness): checks with RawToken and its own namespace
//     stack what encoding/xml lets through.

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

const (
	xhtmlNS = "http://www.w3.org/1999/xhtml"
	fhirNS  = "http://hl7.org/fhir"
	xlinkNS = "http://www.w3.org/1999/xlink"
	xmlNS   = "http://www.w3.org/XML/1998/namespace"
	xmlnsNS = "http://www.w3.org/2000/xmlns/"
)

// nsSub expands the {X}, {F} and {L} markers of the case tables.
var nsSub = strings.NewReplacer("{X}", xhtmlNS, "{F}", fhirNS, "{L}", xlinkNS)

// ---------------------------------------------------------------------------
// O1 — exact tree
// ---------------------------------------------------------------------------

// treeOpts builds the mutated oracles of step 7 and the normalizations of the
// classification against HL7 (C2).
type treeOpts struct {
	ignoreAttrs   bool // mutation: an O1 that ignores attributes
	collapseSpace bool // mutation / whitespace class: collapses and drops whitespace
	crToLF        bool // cr-literal class: CR in attribute values is read as LF
}

// treeBuilder builds the O1 sequence from tokens already translated by
// encoding/xml (names carry the namespace URI).
type treeBuilder struct {
	opts  treeOpts
	nodes []string
	text  strings.Builder
}

func (b *treeBuilder) flush() {
	if b.text.Len() == 0 {
		return
	}
	s := b.text.String()
	b.text.Reset()
	if b.opts.collapseSpace {
		s = strings.Join(strings.Fields(s), " ")
		if s == "" {
			return
		}
	}
	b.nodes = append(b.nodes, "text "+fmt.Sprintf("%q", s))
}

func (b *treeBuilder) feed(tok xml.Token) {
	switch t := tok.(type) {
	case xml.StartElement:
		b.flush()
		var attrs []string
		if !b.opts.ignoreAttrs {
			for _, a := range t.Attr {
				if a.Name.Space == "xmlns" || (a.Name.Space == "" && a.Name.Local == "xmlns") {
					continue
				}
				v := a.Value
				if b.opts.crToLF {
					v = strings.ReplaceAll(strings.ReplaceAll(v, "\r\n", "\n"), "\r", "\n")
				}
				attrs = append(attrs, fmt.Sprintf("@{%s}%s=%q", a.Name.Space, a.Name.Local, v))
			}
			sort.Strings(attrs)
		}
		b.nodes = append(b.nodes, fmt.Sprintf("start {%s}%s %s", t.Name.Space, t.Name.Local, strings.Join(attrs, " ")))
	case xml.EndElement:
		b.flush()
		b.nodes = append(b.nodes, "end")
	case xml.CharData:
		b.text.Write(t)
	case xml.Comment:
		b.flush()
		b.nodes = append(b.nodes, fmt.Sprintf("comment %q", string(t)))
	case xml.ProcInst:
		b.flush()
		b.nodes = append(b.nodes, fmt.Sprintf("pi %s %q", t.Target, string(t.Inst)))
	}
}

func (b *treeBuilder) done() []string {
	b.flush()
	return b.nodes
}

// treeOf returns the O1 tree of a document or fragment. The leading XML
// declaration is not part of the tree, nor is whitespace outside the root
// element (the line break after the declaration, for example).
func treeOf(doc []byte, opts treeOpts) ([]string, error) {
	dec := xml.NewDecoder(bytes.NewReader(doc))
	b := &treeBuilder{opts: opts}
	first := true
	depth := 0
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return b.done(), nil
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
		case xml.EndElement:
			depth--
		case xml.CharData:
			if depth == 0 && len(bytes.TrimSpace(t)) == 0 {
				continue
			}
		}
		if pi, ok := tok.(xml.ProcInst); ok && first && pi.Target == "xml" {
			first = false
			continue
		}
		first = false
		b.feed(tok)
	}
}

// treeDiff describes the first difference between two trees ("" if equal).
func treeDiff(a, b []string) string {
	n := min(len(a), len(b))
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			return fmt.Sprintf("node %d: %s != %s", i, shorten(a[i]), shorten(b[i]))
		}
	}
	if len(a) != len(b) {
		return fmt.Sprintf("tree lengths differ: %d != %d", len(a), len(b))
	}
	return ""
}

func shorten(s string) string {
	if len(s) > 120 {
		return s[:117] + "..."
	}
	return s
}

// ---------------------------------------------------------------------------
// O2 — strict well-formedness
// ---------------------------------------------------------------------------

// o2Options builds the mutated oracles of step 7.
type o2Options struct {
	skipDuplicates bool // mutation: an O2 that does not detect duplicates
	skipUndeclared bool // mutation: an O2 that does not detect undeclared prefixes
}

type o2Scope struct {
	name  xml.Name // qualified name as written
	binds map[string]string
}

// wellFormed checks that doc is a well-formed XML document with namespaces.
func wellFormed(doc []byte) error { return wellFormedWith(doc, o2Options{}) }

func wellFormedWith(doc []byte, opt o2Options) error {
	dec := xml.NewDecoder(bytes.NewReader(doc))
	dec.Strict = true

	var stack []o2Scope
	rootSeen, rootClosed := false, false
	index := 0

	lookup := func(prefix string) (string, bool) {
		switch prefix {
		case "xml":
			return xmlNS, true
		case "xmlns":
			return xmlnsNS, true
		}
		for i := len(stack) - 1; i >= 0; i-- {
			if uri, ok := stack[i].binds[prefix]; ok {
				return uri, true
			}
		}
		return "", prefix == "" // no default declared: no namespace
	}

	for {
		before := int(dec.InputOffset())
		tok, err := dec.RawToken()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("syntax: %w", err)
		}
		idx := index
		index++
		src := doc[before:int(dec.InputOffset())]

		// XML 1.0 §2.2 Char production. encoding/xml does not check it in comments
		// or processing instructions, and it accepts references to surrogates.
		switch t := tok.(type) {
		case xml.Comment:
			if err := checkChars(t); err != nil {
				return fmt.Errorf("comment: %w", err)
			}
		case xml.ProcInst:
			if err := checkChars(t.Inst); err != nil {
				return fmt.Errorf("processing instruction: %w", err)
			}
		case xml.CharData:
			if err := checkChars(t); err != nil {
				return fmt.Errorf("text: %w", err)
			}
			if !bytes.HasPrefix(src, []byte("<![CDATA[")) { // in a CDATA "&#" is text
				if err := checkCharRefs(src); err != nil {
					return err
				}
			}
		case xml.StartElement:
			for _, a := range t.Attr {
				if err := checkChars([]byte(a.Value)); err != nil {
					return fmt.Errorf("attribute %s: %w", a.Name.Local, err)
				}
			}
			if err := checkCharRefs(src); err != nil {
				return err
			}
		}

		switch t := tok.(type) {
		case xml.ProcInst:
			if strings.EqualFold(t.Target, "xml") {
				if t.Target != "xml" {
					return fmt.Errorf("reserved processing instruction target %q", t.Target)
				}
				if idx != 0 {
					return errors.New("XML declaration not at the start of the document")
				}
			}
		case xml.Directive:
			return fmt.Errorf("directive not allowed: <!%s>", string(t))
		case xml.CharData:
			// Outside the root only XML 1.0 whitespace is accepted (production S).
			if len(stack) == 0 && !isXMLSpace(t) {
				return fmt.Errorf("text outside the root element: %q", shorten(string(t)))
			}
		case xml.StartElement:
			if len(stack) == 0 {
				if rootClosed {
					return errors.New("second root element")
				}
				rootSeen = true
			}
			if strings.Contains(t.Name.Local, ":") {
				return fmt.Errorf("malformed qualified name %q", t.Name.Local)
			}
			scope := o2Scope{name: t.Name, binds: map[string]string{}}
			seenQ := map[string]bool{}
			for _, a := range t.Attr {
				q := a.Name.Space + ":" + a.Name.Local
				if !opt.skipDuplicates && seenQ[q] {
					return fmt.Errorf("duplicate attribute %q", q)
				}
				seenQ[q] = true
				if strings.Contains(a.Name.Local, ":") {
					return fmt.Errorf("malformed attribute name %q", a.Name.Local)
				}
				switch {
				case a.Name.Space == "" && a.Name.Local == "xmlns":
					if a.Value == xmlNS || a.Value == xmlnsNS {
						return fmt.Errorf("the default namespace cannot be %q", a.Value)
					}
					scope.binds[""] = a.Value
				case a.Name.Space == "xmlns":
					p := a.Name.Local
					switch {
					case p == "xmlns":
						return errors.New("the xmlns prefix cannot be declared")
					case p == "xml" && a.Value != xmlNS:
						return fmt.Errorf("the xml prefix is bound to %q", a.Value)
					case p != "xml" && a.Value == xmlNS:
						return fmt.Errorf("prefix %q bound to the xml namespace", p)
					case a.Value == xmlnsNS:
						return fmt.Errorf("prefix %q bound to the xmlns namespace", p)
					case a.Value == "":
						return fmt.Errorf("xmlns:%s=\"\" undeclares a prefix (Namespaces in XML 1.0 §3)", p)
					}
					scope.binds[p] = a.Value
				}
			}
			stack = append(stack, scope)

			// Element name.
			if t.Name.Space == "xmlns" {
				return errors.New("element with the xmlns prefix")
			}
			if _, ok := lookup(t.Name.Space); !ok && !opt.skipUndeclared {
				return fmt.Errorf("undeclared prefix %q on element %q", t.Name.Space, t.Name.Local)
			}

			// Attributes: declared prefixes and a unique expanded name.
			seenX := map[string]bool{}
			for _, a := range t.Attr {
				if a.Name.Space == "" && a.Name.Local == "xmlns" {
					continue
				}
				if a.Name.Space == "xmlns" {
					continue
				}
				uri := ""
				if a.Name.Space != "" {
					u, ok := lookup(a.Name.Space)
					if !ok && !opt.skipUndeclared {
						return fmt.Errorf("undeclared prefix %q on attribute %q", a.Name.Space, a.Name.Local)
					}
					uri = u
				}
				x := uri + "|" + a.Name.Local
				if !opt.skipDuplicates && seenX[x] {
					return fmt.Errorf("duplicate expanded attribute name {%s}%s", uri, a.Name.Local)
				}
				seenX[x] = true
			}
		case xml.EndElement:
			if len(stack) == 0 {
				return errors.New("end tag without a start tag")
			}
			top := stack[len(stack)-1]
			if top.name != t.Name {
				return fmt.Errorf("end tag </%s> does not match <%s>", qname(t.Name), qname(top.name))
			}
			stack = stack[:len(stack)-1]
			if len(stack) == 0 {
				rootClosed = true
			}
		}
	}
	if len(stack) > 0 {
		return fmt.Errorf("unclosed element <%s>", qname(stack[len(stack)-1].name))
	}
	if !rootSeen {
		return errors.New("no root element")
	}
	return nil
}

// isXMLChar is the Char production of XML 1.0 §2.2.
func isXMLChar(r rune) bool {
	return r == 0x9 || r == 0xA || r == 0xD ||
		(r >= 0x20 && r <= 0xD7FF) ||
		(r >= 0xE000 && r <= 0xFFFD) ||
		(r >= 0x10000 && r <= 0x10FFFF)
}

// checkChars rejects bytes that are not UTF-8 and characters outside Char.
func checkChars(b []byte) error {
	for len(b) > 0 {
		r, size := utf8.DecodeRune(b)
		if r == utf8.RuneError && size == 1 {
			return errors.New("invalid UTF-8")
		}
		if !isXMLChar(r) {
			return fmt.Errorf("character %U is not in the Char production", r)
		}
		b = b[size:]
	}
	return nil
}

// checkCharRefs checks the numeric references in the original bytes: the
// decoder replaces them (a surrogate becomes U+FFFD), so they can no longer be
// told apart.
func checkCharRefs(src []byte) error {
	for {
		i := bytes.Index(src, []byte("&#"))
		if i < 0 {
			return nil
		}
		src = src[i+2:]
		base := 10
		if len(src) > 0 && src[0] == 'x' {
			base, src = 16, src[1:]
		}
		j := bytes.IndexByte(src, ';')
		if j < 0 {
			return nil // the decoder already rejected the malformed reference
		}
		n, err := strconv.ParseUint(string(src[:j]), base, 32)
		if err != nil || !isXMLChar(rune(n)) {
			return fmt.Errorf("character reference &#%s; is not in the Char production", src[:j])
		}
		src = src[j:]
	}
}

func qname(n xml.Name) string {
	if n.Space == "" {
		return n.Local
	}
	return n.Space + ":" + n.Local
}

// isXMLSpace reports whether b holds only XML whitespace: space, TAB, CR and LF.
// It does not use bytes.TrimSpace because that also accepts U+00A0, U+0085 and
// others.
func isXMLSpace(b []byte) bool {
	for _, c := range b {
		if c != ' ' && c != '\t' && c != '\r' && c != '\n' {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// Oracle tests (must always pass: they do not depend on the library)
// ---------------------------------------------------------------------------

func TestOracleO2(t *testing.T) {
	good := []string{
		`<a/>`,
		`<a x="1" y="2">t<b/></a>`,
		`<?xml version="1.0"?><a/>`,
		`<!-- c --><a/><!-- d -->`,
		"<a/>\n",
		`<a xmlns="urn:x"><b xmlns=""><c/></b></a>`,
		`<p:a xmlns:p="urn:p" p:x="1"/>`,
		`<a xml:lang="es" xmlns:xml="http://www.w3.org/XML/1998/namespace"/>`,
		`<a xmlns:p="urn:p" xmlns:q="urn:q" p:t="1" q:t="2"/>`,
		`<a xmlns:p="urn:p"><b xmlns:p="urn:q" p:t="1"/></a>`,
		`<a><?pi data?></a>`,
		`<a><![CDATA[x]]></a>`,
		`<a>&#x9;&#xA;&#xD;&#x20;&#xD7FF;&#xE000;&#xFFFD;&#x10000;&#x10FFFF;</a>`,
		`<a><![CDATA[&#xD800;]]><!-- &#xD800; --></a>`, // literal text, not references
	}
	bad := map[string]string{
		"duplicate attribute":            `<a x="1" x="2"/>`,
		"duplicate expanded name":        `<a xmlns:p="urn:u" xmlns:q="urn:u" p:t="1" q:t="2"/>`,
		"undeclared prefix element":      `<p:a/>`,
		"undeclared prefix attribute":    `<a p:x="1"/>`,
		"prefix undeclared by xmlns:p":   `<a xmlns:p=""/>`,
		"xml bound elsewhere":            `<a xmlns:xml="urn:x"/>`,
		"other prefix on xml namespace":  `<a xmlns:p="http://www.w3.org/XML/1998/namespace"/>`,
		"xmlns prefix declared":          `<a xmlns:xmlns="urn:x"/>`,
		"default is the xml namespace":   `<a xmlns="http://www.w3.org/XML/1998/namespace"/>`,
		"xml declaration after space":    ` <?xml version="1.0"?><a/>`,
		"xml declaration after root":     `<a/><?xml version="1.0"?>`,
		"xml declaration inside":         `<a><?xml version="1.0"?></a>`,
		"reserved target spelling":       `<a><?XmL x?></a>`,
		"doctype":                        `<!DOCTYPE a><a/>`,
		"text after root":                `<a/>x`,
		"text before root":               `x<a/>`,
		"second root":                    `<a/><b/>`,
		"mismatched end":                 `<a></b>`,
		"unclosed":                       `<a><b></b>`,
		"empty":                          ``,
		"only a comment":                 `<!-- c -->`,
		"nbsp before root":               "\u00a0<a/>",
		"nbsp after root":                "<a/>\u00a0",
		"next line after root":           "<a/>\u0085",
		"bom":                            "\uFEFF<a/>",
		"prefix shadowed out of scope":   `<a><b xmlns:p="urn:p"/><c p:x="1"/></a>`,
		"entity not defined":             `<a>&nbsp;</a>`,
		"duplicate with different order": `<a y="1" x="2" y="3"/>`,
		"control char in comment":        "<a><!-- \x01 --></a>",
		"control char in PI":             "<a><?pi \x01?></a>",
		"invalid UTF-8 in comment":       "<a><!-- \xff --></a>",
		"non-character in comment":       "<a><!-- \uFFFE --></a>",
		"reference to a control char":    `<a>&#x1;</a>`,
		"reference to zero":              `<a>&#0;</a>`,
		"reference to a surrogate":       `<a>&#xD800;</a>`,
		"decimal reference to surrogate": `<a>&#57343;</a>`,
		"surrogate in an attribute":      `<a t="&#xDFFF;"/>`,
		"reference to U+FFFE":            `<a>&#xFFFE;</a>`,
	}
	for _, s := range good {
		if err := wellFormed([]byte(s)); err != nil {
			t.Errorf("O2 rejected a well-formed document %q: %v", s, err)
		}
	}
	for name, s := range bad {
		if err := wellFormed([]byte(s)); err == nil {
			t.Errorf("O2 accepted %s: %q", name, s)
		}
	}
}

// The oracle mutations have to stop detecting their defect class: that shows
// the test that uses O2 depends on that part of the check.
func TestOracleO2MutantsAreBlind(t *testing.T) {
	dup := []byte(`<a x="1" x="2"/>`)
	if wellFormedWith(dup, o2Options{}) == nil {
		t.Fatal("the real O2 must reject a duplicate attribute")
	}
	if wellFormedWith(dup, o2Options{skipDuplicates: true}) != nil {
		t.Error("the no-duplicates mutant still rejects a duplicate")
	}
	und := []byte(`<a p:x="1"/>`)
	if wellFormedWith(und, o2Options{}) == nil {
		t.Fatal("the real O2 must reject an undeclared prefix")
	}
	if wellFormedWith(und, o2Options{skipUndeclared: true}) != nil {
		t.Error("the no-undeclared mutant still rejects an undeclared prefix")
	}
}

func TestOracleO1(t *testing.T) {
	same := [][2]string{
		{`<a x="1" y="2"/>`, `<a y="2" x="1"/>`},
		{`<h:a xmlns:h="urn:u"><h:b/></h:a>`, `<a xmlns="urn:u"><b/></a>`},
		{`<a xmlns:p="urn:p"/>`, `<a/>`},
		{`<a>x<![CDATA[y]]>z</a>`, `<a>xyz</a>`},
		{`<a><b/></a>`, `<a><b></b></a>`},
		{`<?xml version="1.0"?><a/>`, `<a/>`},
		// whitespace outside the root: not part of the tree
		{"<?xml version=\"1.0\"?>\n<a/>\n", `<a/>`},
		{"  \n<a>x</a>\r\n", `<a>x</a>`},
		{`<p:a xmlns:p="urn:u" p:t="1"/>`, `<q:a xmlns:q="urn:u" q:t="1"/>`},
	}
	different := [][2]string{
		{`<a x="1"/>`, `<a x="2"/>`},
		{`<a x="1"/>`, `<a/>`},
		{`<a> </a>`, `<a>  </a>`},
		{"<a>\n</a>", `<a></a>`}, // inside the root the whitespace does count
		{`<a>x</a>`, `<a>y</a>`},
		{`<a xmlns="urn:u"/>`, `<a xmlns="urn:v"/>`},
		{`<a xmlns="urn:u"/>`, `<a/>`},
		{`<a><!-- c --></a>`, `<a><!-- d --></a>`},
		{`<a><?p x?></a>`, `<a><?p y?></a>`},
		{`<a x="1"/>`, `<a xmlns:p="urn:p" p:x="1"/>`},
		{`<a><b/><c/></a>`, `<a><c/><b/></a>`},
	}
	for _, p := range same {
		a, err1 := treeOf([]byte(p[0]), treeOpts{})
		b, err2 := treeOf([]byte(p[1]), treeOpts{})
		if err1 != nil || err2 != nil {
			t.Fatalf("parse: %v %v", err1, err2)
		}
		if d := treeDiff(a, b); d != "" {
			t.Errorf("O1 told %q and %q apart: %s", p[0], p[1], d)
		}
	}
	for _, p := range different {
		a, _ := treeOf([]byte(p[0]), treeOpts{})
		b, _ := treeOf([]byte(p[1]), treeOpts{})
		if treeDiff(a, b) == "" {
			t.Errorf("O1 did not tell %q and %q apart", p[0], p[1])
		}
	}

	// Mutants: they must lose exactly what they are meant to detect.
	blind := []struct {
		name string
		opts treeOpts
		a, b string
	}{
		{"ignore attributes", treeOpts{ignoreAttrs: true}, `<a x="1"/>`, `<a x="2"/>`},
		{"collapse whitespace", treeOpts{collapseSpace: true}, `<a> x </a>`, `<a>x</a>`},
	}
	for _, m := range blind {
		a, _ := treeOf([]byte(m.a), treeOpts{})
		b, _ := treeOf([]byte(m.b), treeOpts{})
		if treeDiff(a, b) == "" {
			t.Fatalf("%s: the real O1 must tell them apart", m.name)
		}
		ma, _ := treeOf([]byte(m.a), m.opts)
		mb, _ := treeOf([]byte(m.b), m.opts)
		if treeDiff(ma, mb) != "" {
			t.Errorf("%s mutant still tells %q and %q apart", m.name, m.a, m.b)
		}
	}
}
