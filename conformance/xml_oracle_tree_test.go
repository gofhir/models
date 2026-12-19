package conformance

// Independent oracle for the XML reader rigor tests (plan 002, contract 002-tests.md
// section 6). This file is a generic XML tree: it reads with encoding/xml, writes
// with its own serializer and records, for every element and processing
// instruction it writes, the byte offset the reader is expected to report.
//
// It does not import the generated r4, r4b or r5 packages, and nothing in it
// depends on the planned API, so it compiles and is tested today.

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// xsiNS is the XML Schema instance namespace (rule E2). The other namespaces are
// declared in xmlcheck_test.go.
const xsiNS = "http://www.w3.org/2001/XMLSchema-instance"

type orcKind int

const (
	orcDoc       orcKind = iota // the synthetic parent of the top-level nodes
	orcElement                  // an element
	orcText                     // character data
	orcCData                    // a CDATA section (only built by mutators; the decoder cannot tell it from text)
	orcComment                  // <!-- Text -->
	orcPI                       // <?Name.Local Text?>
	orcDirective                // <!Text>
	orcDecl                     // <?xml Text?>
)

// orcNode is a node of the generic tree.
type orcNode struct {
	Kind orcKind
	// Name is the expanded name of an element (Space is the namespace URI, not a
	// prefix) and, for a PI, the target in Local.
	Name xml.Name
	// Attrs holds the attributes with expanded names. Namespace declarations are
	// not attributes and are not kept.
	Attrs []xml.Attr
	Kids  []*orcNode
	// Text is the character data, the comment, the PI data, the directive or the
	// declaration's content.
	Text string
}

// orcTree is a parsed document. Top is a synthetic node whose children are the
// document's top-level nodes in order.
type orcTree struct{ Top *orcNode }

// root returns the first element among the top-level nodes.
func (t *orcTree) root() *orcNode {
	for _, n := range t.Top.Kids {
		if n.Kind == orcElement {
			return n
		}
	}
	return nil
}

// orcParse reads data into a generic tree.
func orcParse(data []byte) (*orcTree, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	top := &orcNode{Kind: orcDoc}
	stack := []*orcNode{top}
	add := func(n *orcNode) {
		p := stack[len(stack)-1]
		p.Kids = append(p.Kids, n)
	}
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &orcNode{Kind: orcElement, Name: t.Name}
			for _, a := range t.Attr {
				if a.Name.Space == "xmlns" || (a.Name.Space == "" && a.Name.Local == "xmlns") {
					continue // a namespace declaration, already applied by Token
				}
				n.Attrs = append(n.Attrs, a)
			}
			add(n)
			stack = append(stack, n)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			p := stack[len(stack)-1]
			// Merge adjacent character data: Token may split around a CDATA section.
			if k := len(p.Kids); k > 0 && p.Kids[k-1].Kind == orcText {
				p.Kids[k-1].Text += string(t)
			} else {
				add(&orcNode{Kind: orcText, Text: string(t)})
			}
		case xml.Comment:
			add(&orcNode{Kind: orcComment, Text: string(t)})
		case xml.ProcInst:
			if t.Target == "xml" && len(stack) == 1 {
				add(&orcNode{Kind: orcDecl, Text: string(t.Inst)})
			} else {
				add(&orcNode{Kind: orcPI, Name: xml.Name{Local: t.Target}, Text: string(t.Inst)})
			}
		case xml.Directive:
			add(&orcNode{Kind: orcDirective, Text: string(t)})
		}
	}
	return &orcTree{Top: top}, nil
}

// orcClone returns a deep copy of n.
func orcClone(n *orcNode) *orcNode {
	c := *n
	c.Attrs = append([]xml.Attr(nil), n.Attrs...)
	c.Kids = make([]*orcNode, len(n.Kids))
	for i, k := range n.Kids {
		c.Kids[i] = orcClone(k)
	}
	return &c
}

// ---------------------------------------------------------------------------
// Serializer with offsets
// ---------------------------------------------------------------------------

// orcOffsets maps an element, or a processing instruction, to the byte offset the
// reader is expected to report for it (contract section 4): for an element the
// byte after the '>' of its start tag (after "/>" for an empty element), for a PI
// the byte after its "?>".
type orcOffsets map[*orcNode]int64

// orcSerialize writes the tree. Elements use the default namespace; a namespace
// declaration is written on an element only when its namespace differs from the
// one inherited. An attribute in a namespace gets a generated prefix, declared on
// its own element.
func orcSerialize(t *orcTree) ([]byte, orcOffsets) {
	var buf bytes.Buffer
	offs := orcOffsets{}
	for _, n := range t.Top.Kids {
		orcWrite(&buf, offs, n, "")
	}
	return buf.Bytes(), offs
}

func orcWrite(buf *bytes.Buffer, offs orcOffsets, n *orcNode, def string) {
	switch n.Kind {
	case orcText:
		orcEscapeText(buf, n.Text)
	case orcCData:
		buf.WriteString("<![CDATA[" + n.Text + "]]>")
	case orcComment:
		buf.WriteString("<!--" + n.Text + "-->")
	case orcDirective:
		buf.WriteString("<!" + n.Text + ">")
	case orcDecl:
		buf.WriteString("<?xml " + n.Text + "?>")
	case orcPI:
		buf.WriteString("<?" + n.Name.Local)
		if n.Text != "" {
			buf.WriteString(" " + n.Text)
		}
		buf.WriteString("?>")
		offs[n] = int64(buf.Len())
	case orcElement:
		buf.WriteString("<" + n.Name.Local)
		if n.Name.Space != def {
			buf.WriteString(` xmlns="` + n.Name.Space + `"`)
		}
		next := 0
		var decls strings.Builder
		for _, a := range n.Attrs {
			switch a.Name.Space {
			case "":
				buf.WriteString(" " + a.Name.Local + `="`)
			case xmlNS:
				buf.WriteString(" xml:" + a.Name.Local + `="`)
			default:
				p := "p" + strconv.Itoa(next)
				next++
				decls.WriteString(` xmlns:` + p + `="` + a.Name.Space + `"`)
				buf.WriteString(" " + p + ":" + a.Name.Local + `="`)
			}
			orcEscapeAttr(buf, a.Value)
			buf.WriteString(`"`)
		}
		buf.WriteString(decls.String())
		if len(n.Kids) == 0 {
			buf.WriteString("/>")
			offs[n] = int64(buf.Len())
			return
		}
		buf.WriteString(">")
		offs[n] = int64(buf.Len())
		for _, k := range n.Kids {
			orcWrite(buf, offs, k, n.Name.Space)
		}
		buf.WriteString("</" + n.Name.Local + ">")
	}
}

func orcEscapeText(buf *bytes.Buffer, s string) {
	for _, r := range s {
		switch r {
		case '&':
			buf.WriteString("&amp;")
		case '<':
			buf.WriteString("&lt;")
		case '>':
			buf.WriteString("&gt;")
		case '\r':
			buf.WriteString("&#xD;")
		default:
			buf.WriteRune(r)
		}
	}
}

func orcEscapeAttr(buf *bytes.Buffer, s string) {
	for _, r := range s {
		switch r {
		case '&':
			buf.WriteString("&amp;")
		case '<':
			buf.WriteString("&lt;")
		case '>':
			buf.WriteString("&gt;")
		case '"':
			buf.WriteString("&quot;")
		case '\n':
			buf.WriteString("&#xA;")
		case '\r':
			buf.WriteString("&#xD;")
		case '\t':
			buf.WriteString("&#x9;")
		default:
			buf.WriteRune(r)
		}
	}
}

// ---------------------------------------------------------------------------
// Locations, lines and columns
// ---------------------------------------------------------------------------

// orcSegment is the location segment of an expanded name: the local name in the
// FHIR namespace, {uri}local elsewhere (grammar v1 of the plan).
func orcSegment(name xml.Name) string {
	if name.Space == fhirNS {
		return name.Local
	}
	return "{" + name.Space + "}" + name.Local
}

// orcAttrSegment is the last segment of an attribute location: @local, or
// @{uri}local when the attribute has a namespace.
func orcAttrSegment(name xml.Name) string {
	if name.Space == "" {
		return "@" + name.Local
	}
	return "@{" + name.Space + "}" + name.Local
}

// orcLocations returns the location of every element of the tree. The root has no
// index; every other segment carries the index of the element among the siblings
// with the same expanded name, starting at 0.
func orcLocations(t *orcTree) map[*orcNode]string {
	locs := map[*orcNode]string{}
	var walk func(parentLoc string, n *orcNode, isRoot bool)
	walk = func(parentLoc string, n *orcNode, isRoot bool) {
		seen := map[xml.Name]int{}
		for _, k := range n.Kids {
			if k.Kind != orcElement {
				continue
			}
			idx := seen[k.Name] // INDEX-MUTATION-POINT
			seen[k.Name]++
			var loc string
			if isRoot {
				loc = "/" + orcSegment(k.Name)
			} else {
				loc = parentLoc + "/" + orcSegment(k.Name) + "[" + strconv.Itoa(idx) + "]"
			}
			locs[k] = loc
			walk(loc, k, false)
		}
	}
	walk("", t.Top, true)
	return locs
}

// orcContainers maps every node to the element that contains it, nil for the
// top-level nodes.
func orcContainers(t *orcTree) map[*orcNode]*orcNode {
	parents := map[*orcNode]*orcNode{}
	var walk func(p, n *orcNode)
	walk = func(p, n *orcNode) {
		for _, k := range n.Kids {
			if p != nil {
				parents[k] = p
			}
			walk(k, k)
		}
	}
	for _, k := range t.Top.Kids {
		walk(k, k)
	}
	return parents
}

// orcLineCol derives the line and the column from an offset (contract section 4,
// the semantics of Decoder.InputPos): the line is 1 plus the number of '\n' before
// the offset; the column is the number of bytes since the last '\n', plus one.
func orcLineCol(data []byte, off int64) (line, col int) {
	before := data[:off]
	line = 1 + bytes.Count(before, []byte("\n"))
	last := bytes.LastIndexByte(before, '\n')
	col = int(off) - (last + 1) + 1
	return line, col
}

// orcTreeEqual reports the first difference between two trees, ignoring the XML
// declaration, namespace declarations and whitespace-only text between elements.
func orcTreeEqual(a, b *orcNode) string {
	return orcDiffNode("", a, b)
}

func orcDiffNode(path string, a, b *orcNode) string {
	if a.Kind != b.Kind || a.Name != b.Name || a.Text != b.Text {
		return fmt.Sprintf("%s: %v %v %q vs %v %v %q", path, a.Kind, a.Name, a.Text, b.Kind, b.Name, b.Text)
	}
	if len(a.Attrs) != len(b.Attrs) {
		return fmt.Sprintf("%s: %d attributes vs %d", path, len(a.Attrs), len(b.Attrs))
	}
	for i := range a.Attrs {
		if a.Attrs[i] != b.Attrs[i] {
			return fmt.Sprintf("%s: attribute %v vs %v", path, a.Attrs[i], b.Attrs[i])
		}
	}
	ka, kb := orcSignificant(a.Kids), orcSignificant(b.Kids)
	if len(ka) != len(kb) {
		return fmt.Sprintf("%s: %d children vs %d", path, len(ka), len(kb))
	}
	for i := range ka {
		if d := orcDiffNode(path+"/"+strconv.Itoa(i), ka[i], kb[i]); d != "" {
			return d
		}
	}
	return ""
}

func orcSignificant(kids []*orcNode) []*orcNode {
	var out []*orcNode
	for _, k := range kids {
		if k.Kind == orcDecl || (k.Kind == orcText && strings.TrimSpace(k.Text) == "") {
			continue
		}
		out = append(out, k)
	}
	return out
}
