package conformance

// The specification side of the independent oracle (contract 002-tests.md,
// section 6): the raw StructureDefinitions of specs/{r4,r4b,r5}, read with
// encoding/json into generic maps, and the resolver of the plan.
//
// Nothing here imports the generated packages.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const orcFHIRTypeExt = "http://hl7.org/fhir/StructureDefinition/structuredefinition-fhir-type"

// orcElemDef is the part of an ElementDefinition the oracle uses.
type orcElemDef struct {
	Path       string
	Types      []string // type codes; a FHIRPath system type is replaced by its fhir-type
	ContentRef string   // contentReference without the leading '#'
	Max        string
	Repr       []string // representation: xmlAttr, xhtml...
}

// orcSD is a StructureDefinition reduced to its snapshot.
type orcSD struct {
	Name  string
	Kind  string // primitive-type, complex-type, resource
	Elems []orcElemDef
}

// orcSpec is one FHIR version.
type orcSpec struct {
	Version string
	SDs     map[string]*orcSD
	// resources is the set of concrete resource type names.
	resources map[string]bool
}

var (
	orcSpecMu    sync.Mutex
	orcSpecCache = map[string]*orcSpec{}
)

// orcLoadSpec reads a version's StructureDefinitions once. The raw JSON is
// decoded entry by entry so the 46 MB resources file never sits in memory whole.
func orcLoadSpec(version string) (*orcSpec, error) {
	orcSpecMu.Lock()
	defer orcSpecMu.Unlock()
	if s, ok := orcSpecCache[version]; ok {
		return s, nil
	}
	s := &orcSpec{Version: version, SDs: map[string]*orcSD{}, resources: map[string]bool{}}
	for _, file := range []string{"profiles-types.json", "profiles-resources.json"} {
		path := filepath.Join("..", "specs", version, file)
		if err := s.readBundle(path); err != nil {
			return nil, fmt.Errorf("reading %s: %w", path, err)
		}
	}
	orcSpecCache[version] = s
	return s, nil
}

func (s *orcSpec) readBundle(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	dec := json.NewDecoder(f)
	// Walk to the "entry" array of the Bundle without decoding the rest.
	if _, err := dec.Token(); err != nil { // {
		return err
	}
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return err
		}
		if key, _ := keyTok.(string); key != "entry" {
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return err
			}
			continue
		}
		if _, err := dec.Token(); err != nil { // [
			return err
		}
		for dec.More() {
			var entry map[string]any
			if err := dec.Decode(&entry); err != nil {
				return err
			}
			res, _ := entry["resource"].(map[string]any)
			s.addSD(res)
		}
		if _, err := dec.Token(); err != nil { // ]
			return err
		}
	}
	return nil
}

func orcStr(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return v
}

// addSD keeps the StructureDefinitions that define a type: not the constraint
// profiles (SimpleQuantity and MoneyQuantity share the snapshot root of Quantity),
// not the logical models, not the other kinds of resource of the bundle.
func (s *orcSpec) addSD(res map[string]any) {
	if res == nil || orcStr(res, "resourceType") != "StructureDefinition" {
		return
	}
	kind := orcStr(res, "kind")
	if orcStr(res, "derivation") == "constraint" {
		return
	}
	if kind != "primitive-type" && kind != "complex-type" && kind != "resource" {
		return
	}
	snap, _ := res["snapshot"].(map[string]any)
	elems, _ := snap["element"].([]any)
	if len(elems) == 0 {
		return
	}
	sd := &orcSD{Kind: kind}
	for i, raw := range elems {
		e, _ := raw.(map[string]any)
		def := orcElemDef{Path: orcStr(e, "path"), Max: orcStr(e, "max"), ContentRef: strings.TrimPrefix(orcStr(e, "contentReference"), "#")}
		if i == 0 {
			sd.Name = def.Path
		}
		types, _ := e["type"].([]any)
		for _, tr := range types {
			t, _ := tr.(map[string]any)
			code := orcStr(t, "code")
			if strings.HasPrefix(code, "http://hl7.org/fhirpath/") {
				// A FHIRPath system type: the FHIR type is in an extension.
				code = "string"
				exts, _ := t["extension"].([]any)
				for _, xr := range exts {
					x, _ := xr.(map[string]any)
					if orcStr(x, "url") == orcFHIRTypeExt {
						for _, k := range []string{"valueUrl", "valueUri", "valueString"} {
							if v := orcStr(x, k); v != "" {
								code = v
							}
						}
					}
				}
			}
			def.Types = append(def.Types, code)
		}
		reprs, _ := e["representation"].([]any)
		for _, r := range reprs {
			if rs, ok := r.(string); ok {
				def.Repr = append(def.Repr, rs)
			}
		}
		sd.Elems = append(sd.Elems, def)
	}
	s.SDs[sd.Name] = sd
	if kind == "resource" && res["abstract"] != true {
		s.resources[sd.Name] = true
	}
}

// ---------------------------------------------------------------------------
// Resolver
// ---------------------------------------------------------------------------

type orcCat int

const (
	orcComplex    orcCat = iota // a resource, a datatype or a backbone: children from a snapshot
	orcPrimitive                // a primitive: only extension, attributes id and value
	orcXHTML                    // an xhtml subtree: its content is not FHIR
	orcWrapper                  // an element of type Resource: wraps exactly one resource
	orcUnknownRes               // a resource of a type this version does not define
)

// orcType is what an element contains: its category and, for a complex element,
// the snapshot it reads its children from.
type orcType struct {
	Cat  orcCat
	SD   string // the StructureDefinition holding the children
	Path string // the path whose direct children are this element's children
}

// orcChild is a child element defined by a type.
type orcChild struct {
	Name  string // the element name; one per type for a [x] element
	Rank  int    // position among the element children of the snapshot, shared by the [x] variants
	Max1  bool   // at most one occurrence
	Group string // the snapshot path: the variants of a choice share it, and it is the unit of the duplicate rule
	Type  orcType
	// Choice is true for a variant of a [x] element; Variant is its type code.
	Choice  bool
	Variant string
}

// rootType returns the type of a document root.
func (s *orcSpec) rootType(name string) (orcType, bool) {
	if !s.resources[name] {
		return orcType{}, false
	}
	return orcType{Cat: orcComplex, SD: name, Path: name}, true
}

// directChildren returns the elements of the snapshot whose parent path is path,
// in snapshot order.
func (sd *orcSD) directChildren(path string) []orcElemDef {
	var out []orcElemDef
	prefix := path + "."
	for _, e := range sd.Elems {
		if strings.HasPrefix(e.Path, prefix) && !strings.Contains(e.Path[len(prefix):], ".") {
			out = append(out, e)
		}
	}
	return out
}

func orcHas(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// typeOf resolves the type of one element definition found in sd.
func (s *orcSpec) typeOf(sd *orcSD, e orcElemDef, code string) orcType {
	if e.ContentRef != "" { // CONTENTREF-MUTATION-POINT
		return orcType{Cat: orcComplex, SD: strings.SplitN(e.ContentRef, ".", 2)[0], Path: e.ContentRef}
	}
	switch code {
	case "": // no type: a backbone written without one
		return orcType{Cat: orcComplex, SD: sd.Name, Path: e.Path}
	case "BackboneElement", "Element":
		return orcType{Cat: orcComplex, SD: sd.Name, Path: e.Path}
	case "Resource":
		return orcType{Cat: orcWrapper}
	}
	// xhtml comes before the primitives: it is a primitive-type in the
	// StructureDefinitions, but what is inside is not FHIR.
	if code == "xhtml" { // XHTML-MUTATION-POINT
		return orcType{Cat: orcXHTML}
	}
	if t, ok := s.SDs[code]; ok {
		if t.Kind == "primitive-type" {
			return orcType{Cat: orcPrimitive, SD: code, Path: code}
		}
		return orcType{Cat: orcComplex, SD: code, Path: code}
	}
	return orcType{Cat: orcComplex, SD: code, Path: code} // not reachable for the official definitions
}

// children returns the element children of a type, in snapshot order. The
// attributes (representation xmlAttr) are not children.
func (s *orcSpec) children(t orcType) []orcChild {
	switch t.Cat {
	case orcPrimitive:
		// Only extension: the one element child of a primitive.
		sd := s.SDs[t.SD]
		for _, e := range sd.directChildren(t.Path) {
			if strings.HasSuffix(e.Path, ".extension") {
				return []orcChild{{Name: "extension", Rank: 0, Group: e.Path, Type: s.typeOf(sd, e, e.Types[0])}}
			}
		}
		return nil
	case orcComplex:
	default:
		return nil
	}
	sd := s.SDs[t.SD]
	var out []orcChild
	rank := 0
	for _, e := range sd.directChildren(t.Path) {
		if orcHas(e.Repr, "xmlAttr") {
			continue
		}
		last := e.Path[strings.LastIndex(e.Path, ".")+1:]
		if strings.HasSuffix(last, "[x]") {
			base := strings.TrimSuffix(last, "[x]")
			for _, code := range e.Types {
				name := base + strings.ToUpper(code[:1]) + code[1:]
				out = append(out, orcChild{
					Name: name, Rank: rank, Max1: e.Max == "1", Group: e.Path,
					Type: s.typeOf(sd, e, code), Choice: true, Variant: code,
				})
			}
		} else {
			code := ""
			if len(e.Types) > 0 {
				code = e.Types[0]
			}
			out = append(out, orcChild{
				Name: last, Rank: rank, Max1: e.Max == "1" || e.Max == "0", Group: e.Path,
				Type: s.typeOf(sd, e, code),
			})
		}
		rank++
	}
	return out
}

// attrs returns the names of the attributes of a type: the elements marked
// representation xmlAttr.
func (s *orcSpec) attrs(t orcType) map[string]bool {
	if t.Cat != orcComplex && t.Cat != orcPrimitive {
		return nil
	}
	sd := s.SDs[t.SD]
	out := map[string]bool{}
	for _, e := range sd.directChildren(t.Path) {
		if orcHas(e.Repr, "xmlAttr") {
			out[e.Path[strings.LastIndex(e.Path, ".")+1:]] = true
		}
	}
	return out
}

// wrapped returns the type of the resource inside a wrapper, or of an unwrapped
// resource element: the element name is the resource type.
func (s *orcSpec) wrapped(name string) orcType {
	if t, ok := s.rootType(name); ok {
		return t
	}
	return orcType{Cat: orcUnknownRes}
}

// isResourceName reports whether name is a concrete resource type of the version.
func (s *orcSpec) isResourceName(name string) bool { return s.resources[name] }

// unwrappable reports whether a wrapper child of the given type context also
// accepts a resource written without the wrapper. The generated readers accept it
// in the backbone elements (Bundle.entry, Bundle.entry.response,
// Parameters.parameter) and not in the resource itself (contained, Bundle.issues).
// This is read from the generated code, not from the specification: it is the
// reading of the plan, "where today it is accepted".
func orcUnwrappable(parent orcType) bool {
	return parent.Cat == orcComplex && strings.Contains(parent.Path, ".")
}
