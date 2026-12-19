package conformance

// The walker and the mutator of the independent oracle (contract 002-tests.md,
// section 6). The walker classifies every element of a document with the
// resolver; the mutator applies one mutation of each class of the plan and
// computes the expected result (an error with its mark, or the findings with
// class, location and offset) from the mutated tree, never from the reader.

import (
	"encoding/xml"
	"fmt"
	"math/rand/v2"
	"strings"
)

// orcElem is an element of a document with what the resolver says about it.
type orcElem struct {
	N      *orcNode
	Parent *orcNode // the containing node; the synthetic top node for the root
	Type   orcType  // what the element contains
	// Def is the definition in the parent, nil for the root, for the resource inside a
	// wrapper and for an unwrapped resource.
	Def *orcChild
	// Ctx is the type of the parent, zero for the root.
	Ctx orcType
	// Unwrapped is set for a resource written directly in a backbone, without the
	// wrapper element.
	Unwrapped bool
}

// orcWalk lists the elements the specification defines, in document order. An
// element the type does not define, and everything below it, is left out and
// returned in unknown. The content of an xhtml element is not walked.
func (s *orcSpec) walk(t *orcTree) (known []*orcElem, unknown []*orcNode) {
	var visit func(e *orcElem)
	visit = func(e *orcElem) {
		known = append(known, e)
		switch e.Type.Cat {
		case orcXHTML, orcUnknownRes:
			return
		case orcWrapper:
			for _, k := range e.N.Kids {
				if k.Kind != orcElement {
					continue
				}
				if k.Name.Space != fhirNS {
					unknown = append(unknown, k)
					continue
				}
				visit(&orcElem{N: k, Parent: e.N, Type: s.wrapped(k.Name.Local), Ctx: e.Type})
			}
			return
		}
		kids := map[string]orcChild{}
		for _, c := range s.children(e.Type) {
			kids[c.Name] = c
		}
		hasWrapper := false
		for _, c := range kids {
			if c.Type.Cat == orcWrapper {
				hasWrapper = true
			}
		}
		for _, k := range e.N.Kids {
			if k.Kind != orcElement {
				continue
			}
			// An element is in the FHIR namespace; the root of an xhtml subtree is in the
			// XHTML namespace.
			if c, ok := kids[k.Name.Local]; ok && k.Name.Space == orcNamespaceOf(c.Type) {
				c := c
				visit(&orcElem{N: k, Parent: e.N, Type: c.Type, Def: &c, Ctx: e.Type})
				continue
			}
			if hasWrapper && orcUnwrappable(e.Type) && k.Name.Space == fhirNS && s.isResourceName(k.Name.Local) {
				visit(&orcElem{N: k, Parent: e.N, Type: s.wrapped(k.Name.Local), Ctx: e.Type, Unwrapped: true})
				continue
			}
			unknown = append(unknown, k)
		}
	}
	root := t.root()
	if root == nil {
		return nil, nil
	}
	rt, ok := s.rootType(root.Name.Local)
	if !ok || root.Name.Space != fhirNS {
		return nil, []*orcNode{root}
	}
	visit(&orcElem{N: root, Parent: t.Top, Type: rt})
	return known, unknown
}

// ---------------------------------------------------------------------------
// Expectations
// ---------------------------------------------------------------------------

// orcIssueSpec says what a finding must be, in terms of nodes of the mutated
// tree; orcResolve turns it into a location, an offset, a line and a column.
type orcIssueSpec struct {
	Kind string // UnknownElement, UnknownAttribute, ...
	Node *orcNode
	// Attr is the attribute segment (@local) of an UnknownAttribute finding.
	Attr string
}

// orcWant is what the reader must do with a mutated document.
type orcWant struct {
	// ErrMark, when not empty, means an error whose message contains it
	// (compared without distinguishing case). The reader must return no resource.
	ErrMark string
	Issues  []orcIssueSpec
}

// orcIssue is a resolved expected finding.
type orcIssue struct {
	Kind     string
	Location string
	Offset   int64
	Line     int
	Column   int
}

// orcResolve computes the expected findings of a serialized document.
func orcResolve(t *orcTree, data []byte, offs orcOffsets, specs []orcIssueSpec) []orcIssue {
	locs := orcLocations(t)
	conts := orcContainers(t)
	out := make([]orcIssue, 0, len(specs))
	for _, sp := range specs {
		var loc string
		switch {
		case sp.Node.Kind == orcPI:
			if c := conts[sp.Node]; c != nil {
				loc = locs[c]
			} else {
				loc = "/"
			}
		case sp.Attr != "":
			loc = locs[sp.Node] + "/" + sp.Attr
		default:
			loc = locs[sp.Node]
		}
		off := offs[sp.Node]
		line, col := orcLineCol(data, off)
		out = append(out, orcIssue{Kind: sp.Kind, Location: loc, Offset: off, Line: line, Column: col})
	}
	return out
}

// ---------------------------------------------------------------------------
// Mutations
// ---------------------------------------------------------------------------

// orcMutation is one class of mutation of the plan. Apply edits the tree in place
// and returns what the reader must do, or false when the document has no place
// for the mutation.
type orcMutation struct {
	Class string
	Apply func(m *orcMut) (orcWant, bool)
}

// orcMut is the state a mutation works on.
type orcMut struct {
	spec  *orcSpec
	tree  *orcTree
	known []*orcElem
	rng   *rand.Rand
}

func (m *orcMut) pickElem(keep func(*orcElem) bool) *orcElem {
	var c []*orcElem
	for _, e := range m.known {
		if keep(e) {
			c = append(c, e)
		}
	}
	if len(c) == 0 {
		return nil
	}
	return c[m.rng.IntN(len(c))]
}

func orcInsert(parent *orcNode, at int, n *orcNode) {
	parent.Kids = append(parent.Kids, nil)
	copy(parent.Kids[at+1:], parent.Kids[at:])
	parent.Kids[at] = n
}

func orcIndexOf(parent, n *orcNode) int {
	for i, k := range parent.Kids {
		if k == n {
			return i
		}
	}
	return -1
}

// orcInsertRandom inserts n at a random position among the children of parent.
func (m *orcMut) insertRandom(parent, n *orcNode) {
	orcInsert(parent, m.rng.IntN(len(parent.Kids)+1), n)
}

func orcFHIRElem(name string, kids ...*orcNode) *orcNode {
	return &orcNode{Kind: orcElement, Name: orcName(fhirNS, name), Kids: kids}
}

func isContent(e *orcElem) bool { // an element whose children are FHIR elements or extension
	return e.Type.Cat == orcComplex || e.Type.Cat == orcPrimitive
}

// literalOf returns a valid value for a primitive type, and false when the
// oracle does not know one.
func orcLiteral(code string) (string, bool) {
	switch code {
	case "boolean":
		return "true", true
	case "string", "code", "id", "markdown":
		return "zz", true
	case "integer", "unsignedInt", "positiveInt":
		return "1", true
	case "dateTime", "date":
		return "2020", true
	case "uri", "url", "canonical", "oid":
		return "urn:zz:u", true
	case "decimal":
		return "1.5", true
	}
	return "", false
}

// orcMutations is the list of the plan, one entry per class.
func orcMutations() []orcMutation {
	return []orcMutation{
		{"unknown-element", func(m *orcMut) (orcWant, bool) {
			e := m.pickElem(isContent)
			if e == nil {
				return orcWant{}, false
			}
			u := orcFHIRElem("zzUnknown", orcFHIRElem("zzDescendant"))
			m.insertRandom(e.N, u)
			return orcWant{Issues: []orcIssueSpec{{Kind: "UnknownElement", Node: u}}}, true
		}},
		{"unknown-attribute", func(m *orcMut) (orcWant, bool) {
			e := m.pickElem(isContent)
			if e == nil {
				return orcWant{}, false
			}
			e.N.Attrs = append(e.N.Attrs, orcAttr("", "zzAttr", "1"))
			return orcWant{Issues: []orcIssueSpec{{Kind: "UnknownAttribute", Node: e.N, Attr: "@zzAttr"}}}, true
		}},
		{"repeat-singleton", func(m *orcMut) (orcWant, bool) {
			e := m.pickElem(func(e *orcElem) bool {
				return e.Def != nil && e.Def.Max1 && e.Type.Cat != orcXHTML
			})
			if e == nil {
				return orcWant{}, false
			}
			c := orcClone(e.N)
			orcInsert(e.Parent, orcIndexOf(e.Parent, e.N)+1, c)
			return orcWant{Issues: []orcIssueSpec{{Kind: "DuplicateElement", Node: c}}}, true
		}},
		{"swap-adjacent", func(m *orcMut) (orcWant, bool) {
			type pair struct{ a, b *orcElem }
			var cands []pair
			byNode := map[*orcNode]*orcElem{}
			for _, e := range m.known {
				byNode[e.N] = e
			}
			for _, e := range m.known {
				var prev *orcElem
				for _, k := range e.N.Kids {
					if k.Kind != orcElement {
						continue
					}
					cur := byNode[k]
					if cur != nil && cur.Def != nil && prev != nil && prev.Def != nil && prev.Def.Rank < cur.Def.Rank {
						cands = append(cands, pair{prev, cur})
					}
					prev = cur
				}
			}
			if len(cands) == 0 {
				return orcWant{}, false
			}
			p := cands[m.rng.IntN(len(cands))]
			parent := p.a.Parent
			i, j := orcIndexOf(parent, p.a.N), orcIndexOf(parent, p.b.N)
			parent.Kids[i], parent.Kids[j] = parent.Kids[j], parent.Kids[i]
			// a is now after b, below the high-water mark b set.
			return orcWant{Issues: []orcIssueSpec{{Kind: "OutOfOrderElement", Node: p.a.N}}}, true
		}},
		{"change-namespace", func(m *orcMut) (orcWant, bool) {
			e := m.pickElem(func(e *orcElem) bool { return e.Type.Cat != orcXHTML })
			if e == nil {
				return orcWant{}, false
			}
			spaces := []string{"urn:zz:other", ""}
			e.N.Name.Space = spaces[m.rng.IntN(len(spaces))]
			return orcWant{ErrMark: "FHIR namespace"}, true
		}},
		{"text-in-element", func(m *orcMut) (orcWant, bool) {
			e := m.pickElem(isContent)
			if e == nil {
				return orcWant{}, false
			}
			m.insertRandom(e.N, &orcNode{Kind: orcText, Text: "zz"})
			return orcWant{ErrMark: "unexpected text"}, true
		}},
		{"second-resource-in-wrapper", func(m *orcMut) (orcWant, bool) {
			e := m.pickElem(func(e *orcElem) bool { return e.Type.Cat == orcWrapper })
			if e == nil {
				return orcWant{}, false
			}
			e.N.Kids = append(e.N.Kids, orcFHIRElem("Basic"))
			return orcWant{ErrMark: "exactly one resource"}, true
		}},
		{"processing-instruction", func(m *orcMut) (orcWant, bool) {
			// The candidates are the elements and the top level (before or after the root).
			e := m.pickElem(isContent)
			pi := &orcNode{Kind: orcPI, Name: orcName("", "zz-pi"), Text: "data"}
			if e == nil || m.rng.IntN(4) == 0 {
				at := m.rootIndex()
				if m.rng.IntN(2) == 0 {
					at++
				}
				orcInsert(m.tree.Top, at, pi)
			} else {
				m.insertRandom(e.N, pi)
			}
			return orcWant{Issues: []orcIssueSpec{{Kind: "ProcessingInstruction", Node: pi}}}, true
		}},
		{"doctype", func(m *orcMut) (orcWant, bool) {
			orcInsert(m.tree.Top, m.rootIndex(), &orcNode{Kind: orcDirective, Text: "DOCTYPE zz"})
			return orcWant{ErrMark: "directive"}, true
		}},
		{"second-root", func(m *orcMut) (orcWant, bool) {
			second := orcFHIRElem("Basic")
			at := m.rootIndex()
			if m.rng.IntN(2) == 0 {
				at++
			}
			orcInsert(m.tree.Top, at, second)
			return orcWant{ErrMark: "outside the root element"}, true
		}},
		{"second-choice-variant", func(m *orcMut) (orcWant, bool) {
			var cands []*orcElem
			var names [][2]string
			for _, e := range m.known {
				if e.Def == nil || !e.Def.Choice || !e.Def.Max1 {
					continue
				}
				// The variants the oracle can write a value for, other than the present one.
				for _, v := range m.spec.children(e.Ctx) {
					if v.Group != e.Def.Group || v.Name == e.Def.Name {
						continue
					}
					if lit, ok := orcLiteral(v.Variant); ok && v.Type.Cat == orcPrimitive {
						cands = append(cands, e)
						names = append(names, [2]string{v.Name, lit})
						break
					}
				}
			}
			if len(cands) == 0 {
				return orcWant{}, false
			}
			i := m.rng.IntN(len(cands))
			e := cands[i]
			n := orcFHIRElem(names[i][0])
			n.Attrs = []xml.Attr{orcAttr("", "value", names[i][1])}
			orcInsert(e.Parent, orcIndexOf(e.Parent, e.N)+1, n)
			return orcWant{Issues: []orcIssueSpec{{Kind: "DuplicateElement", Node: n}}}, true
		}},
		{"empty-wrapper", func(m *orcMut) (orcWant, bool) {
			e := m.pickElem(func(e *orcElem) bool { return e.Type.Cat == orcWrapper })
			if e == nil {
				return orcWant{}, false
			}
			e.N.Kids = nil
			return orcWant{ErrMark: "exactly one resource"}, true
		}},
		{"doctype-in-unknown", func(m *orcMut) (orcWant, bool) {
			e := m.pickElem(isContent)
			if e == nil {
				return orcWant{}, false
			}
			m.insertRandom(e.N, orcFHIRElem("zzUnknown", &orcNode{Kind: orcDirective, Text: "DOCTYPE zz"}))
			return orcWant{ErrMark: "directive"}, true
		}},
		{"text-outside-root", func(m *orcMut) (orcWant, bool) {
			n := &orcNode{Kind: orcText, Text: "zz"}
			if m.rng.IntN(2) == 0 {
				n.Kind = orcCData
			}
			at := m.rootIndex()
			if m.rng.IntN(2) == 0 {
				at++
			}
			orcInsert(m.tree.Top, at, n)
			return orcWant{ErrMark: "outside the root element"}, true
		}},
		{"unwrapped-with-wrapped", func(m *orcMut) (orcWant, bool) {
			e := m.pickElem(func(e *orcElem) bool {
				return e.Type.Cat == orcWrapper && orcUnwrappable(e.Ctx) && len(e.N.Kids) > 0
			})
			if e == nil {
				return orcWant{}, false
			}
			at := orcIndexOf(e.Parent, e.N)
			if m.rng.IntN(2) == 0 {
				at++
			}
			orcInsert(e.Parent, at, orcFHIRElem("Basic"))
			return orcWant{ErrMark: "exactly one resource"}, true
		}},
		{"unwrapped-alone", func(m *orcMut) (orcWant, bool) {
			e := m.pickElem(func(e *orcElem) bool {
				if e.Type.Cat != orcWrapper || !orcUnwrappable(e.Ctx) {
					return false
				}
				n := 0
				for _, k := range e.N.Kids {
					if k.Kind == orcElement {
						n++
					}
				}
				return n == 1
			})
			if e == nil {
				return orcWant{}, false
			}
			var res *orcNode
			for _, k := range e.N.Kids {
				if k.Kind == orcElement {
					res = k
				}
			}
			e.Parent.Kids[orcIndexOf(e.Parent, e.N)] = res
			return orcWant{Issues: []orcIssueSpec{{Kind: "UnwrappedResource", Node: res}}}, true
		}},
		{"namespace-on-known-attribute", func(m *orcMut) (orcWant, bool) {
			var cands []*orcElem
			for _, e := range m.known {
				if !isContent(e) {
					continue
				}
				known := m.spec.attrs(e.Type)
				for _, a := range e.N.Attrs {
					if a.Name.Space == "" && known[a.Name.Local] {
						cands = append(cands, e)
						break
					}
				}
			}
			if len(cands) == 0 {
				return orcWant{}, false
			}
			e := cands[m.rng.IntN(len(cands))]
			known := m.spec.attrs(e.Type)
			var idx []int
			for i, a := range e.N.Attrs {
				if a.Name.Space == "" && known[a.Name.Local] {
					idx = append(idx, i)
				}
			}
			i := idx[m.rng.IntN(len(idx))]
			e.N.Attrs[i].Name.Space = "urn:zz:a"
			return orcWant{Issues: []orcIssueSpec{{Kind: "UnknownAttribute", Node: e.N, Attr: orcAttrSegment(e.N.Attrs[i].Name)}}}, true
		}},
		{"xsi-attribute", func(m *orcMut) (orcWant, bool) {
			e := m.pickElem(isContent)
			if e == nil {
				return orcWant{}, false
			}
			e.N.Attrs = append(e.N.Attrs, orcAttr(xsiNS, "type", "zz:T"))
			return orcWant{ErrMark: "XMLSchema-instance"}, true
		}},
		{"inside-xhtml", func(m *orcMut) (orcWant, bool) {
			e := m.pickElem(func(e *orcElem) bool { return e.Type.Cat == orcXHTML })
			if e == nil {
				return orcWant{}, false
			}
			span := &orcNode{Kind: orcElement, Name: orcName(xhtmlNS, "span"), Kids: []*orcNode{
				{Kind: orcText, Text: "mixed "},
				{Kind: orcElement, Name: orcName(xhtmlNS, "b"), Kids: []*orcNode{{Kind: orcText, Text: "text"}}},
				{Kind: orcText, Text: " here"},
			}}
			e.N.Kids = append(e.N.Kids, span)
			// The narrative is XHTML: FHIR rules do not apply inside it.
			return orcWant{}, true
		}},
	}
}

// rootIndex is the index of the root among the top-level nodes.
func (m *orcMut) rootIndex() int {
	for i, n := range m.tree.Top.Kids {
		if n.Kind == orcElement {
			return i
		}
	}
	return len(m.tree.Top.Kids)
}

// orcApplied is a mutated document with its expected result.
type orcApplied struct {
	Class string
	Data  []byte
	Want  orcWant
	// Issues are the expected findings, resolved against Data.
	Issues []orcIssue
}

// orcMutate applies one mutation to a copy of the tree and serializes the result.
// It returns false when the document has no place for the mutation.
func orcMutate(spec *orcSpec, orig *orcTree, mu orcMutation, seed uint64) (orcApplied, bool) {
	t := &orcTree{Top: orcClone(orig.Top)}
	known, _ := spec.walk(t)
	m := &orcMut{spec: spec, tree: t, known: known, rng: rand.New(rand.NewPCG(seed, hashString(mu.Class)))}
	want, ok := mu.Apply(m)
	if !ok {
		return orcApplied{}, false
	}
	data, offs := orcSerialize(t)
	return orcApplied{Class: mu.Class, Data: data, Want: want, Issues: orcResolve(t, data, offs, want.Issues)}, true
}

func hashString(s string) uint64 {
	var h uint64 = 14695981039346656037
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= 1099511628211
	}
	return h
}

func (a orcIssue) String() string {
	return fmt.Sprintf("%s %s @%d (%d:%d)", a.Kind, a.Location, a.Offset, a.Line, a.Column)
}

func orcIssuesString(list []orcIssue) string {
	parts := make([]string, len(list))
	for i, x := range list {
		parts[i] = x.String()
	}
	return "[" + strings.Join(parts, "; ") + "]"
}

func orcName(space, local string) xml.Name { return xml.Name{Space: space, Local: local} }

func orcAttr(space, local, value string) xml.Attr {
	return xml.Attr{Name: orcName(space, local), Value: value}
}

// orcNamespaceOf is the namespace an element of this type is written in.
func orcNamespaceOf(t orcType) string {
	if t.Cat == orcXHTML {
		return xhtmlNS
	}
	return fhirNS
}

// orcSameResource lists the classes whose result is the resource of the unmutated
// document: they only add content the reader ignores or reports (an unknown element
// or attribute, a PI), reorder elements (the reader puts them back), repeat an
// element with an identical copy (the last one wins) or drop the wrapper of the only
// resource. The reader's answer for them must read as the original.
var orcSameResource = map[string]bool{
	"unknown-element": true, "unknown-attribute": true, "processing-instruction": true,
	"swap-adjacent": true, "repeat-singleton": true, "unwrapped-alone": true,
}
