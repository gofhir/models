package conformance

// Measurement for the "out of scope" section of plan 002: FHIR elements that are
// empty (<gender/>) and attributes that are empty (value=""), outside the wrapper
// elements. The specification forbids both (xml.html 2.6.1: "FHIR elements are
// never empty", "Attributes cannot be empty"), but they are not part of the issues
// of the plan; the corpus is measured so the user can decide on an issue of its own.
//
// The test never fails. It logs a summary and, when XML_EMPTY_REPORT names a file,
// writes the report there; otherwise the report is written under the test's
// temporary directory.

import (
	"bufio"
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
)

// emptyResolver tells, by the context of the element and not by its name, whether
// an element is a wrapper (type Resource). The name alone collides: Bundle.entry.response.outcome
// is a wrapper and ClaimResponse.outcome is a code.
type emptyResolver struct {
	spec     *orcSpec
	children map[orcType]map[string]orcChild
}

func newEmptyResolver(spec *orcSpec) *emptyResolver {
	return &emptyResolver{spec: spec, children: map[orcType]map[string]orcChild{}}
}

// child returns the type of the element name inside a parent of type parent; known
// is false when the parent does not define it (the type is then not a wrapper).
func (r *emptyResolver) child(parent orcType, name string) (orcType, bool) {
	switch parent.Cat {
	case orcWrapper:
		return r.spec.wrapped(name), true
	case orcComplex, orcPrimitive:
		m, ok := r.children[parent]
		if !ok {
			m = map[string]orcChild{}
			for _, c := range r.spec.children(parent) {
				m[c.Name] = c
			}
			r.children[parent] = m
		}
		if c, ok := m[name]; ok {
			return c.Type, true
		}
	}
	return orcType{Cat: orcUnknownRes}, false
}

type emptyStats struct {
	files, filesWith     int
	emptyElements        int
	emptyValueAttributes int
	byName               map[string]int
	examples             []string
}

func measureEmpty(r io.Reader, res *emptyResolver, st *emptyStats, file string) bool {
	d := xml.NewDecoder(bufio.NewReaderSize(r, 64<<10))
	type frame struct {
		name     string
		typ      orcType
		attrs    int
		children bool
		text     bool
		skip     bool
	}
	var stack []*frame
	xhtmlDepth := 0
	found := false
	for {
		tok, err := d.RawToken()
		if errors.Is(err, io.EOF) || err != nil {
			return found
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if xhtmlDepth > 0 {
				xhtmlDepth++
				continue
			}
			attrs := 0
			isXHTML := false
			for _, a := range t.Attr {
				if a.Name.Local == "xmlns" && a.Value == xhtmlNS {
					isXHTML = true
				}
				if a.Name.Local == "xmlns" || a.Name.Space == "xmlns" {
					continue
				}
				attrs++
				if a.Name.Local == "value" && a.Name.Space == "" && a.Value == "" {
					st.emptyValueAttributes++
					found = true
					if len(st.examples) < 5 {
						st.examples = append(st.examples, file+": <"+t.Name.Local+` value="">`)
					}
				}
			}
			if len(stack) > 0 {
				stack[len(stack)-1].children = true
			}
			if isXHTML && t.Name.Local == "div" {
				xhtmlDepth = 1
				continue
			}
			var typ orcType
			if len(stack) == 0 {
				typ, _ = res.spec.rootType(t.Name.Local)
			} else {
				typ, _ = res.child(stack[len(stack)-1].typ, t.Name.Local)
			}
			stack = append(stack, &frame{name: t.Name.Local, typ: typ, attrs: attrs})
		case xml.EndElement:
			if xhtmlDepth > 0 {
				xhtmlDepth--
				continue
			}
			if len(stack) == 0 {
				continue
			}
			f := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if !f.children && !f.text && f.attrs == 0 && f.typ.Cat != orcWrapper {
				st.emptyElements++
				st.byName[f.name]++
				found = true
				if len(st.examples) < 5 {
					st.examples = append(st.examples, file+": <"+f.name+"/>")
				}
			}
		case xml.CharData:
			if xhtmlDepth == 0 && len(stack) > 0 && len(bytes.TrimSpace(t)) > 0 {
				stack[len(stack)-1].text = true
			}
		}
	}
}

// TestXMLEmptyMeasureFindsWhatItLooksFor checks the measurement on a document with
// one empty element, one empty value and the same shapes where they are allowed.
func TestXMLEmptyMeasureFindsWhatItLooksFor(t *testing.T) {
	const doc = `<Patient xmlns="http://hl7.org/fhir"><gender/><active value=""/>` +
		`<contained/><text><div xmlns="http://www.w3.org/1999/xhtml"><p/></div></text><name><family value="F"/></name></Patient>`
	st := &emptyStats{byName: map[string]int{}}
	measureEmpty(strings.NewReader(doc), newEmptyResolver(orcSpecFor(t, "r4")), st, "x")
	if st.emptyElements != 1 || st.byName["gender"] != 1 || st.emptyValueAttributes != 1 {
		t.Errorf("got %d empty elements %v and %d empty values, want gender and one value", st.emptyElements, st.byName, st.emptyValueAttributes)
	}
}

// TestXMLEmptyMeasureResolvesWrappersByContext holds the name collision: the empty
// outcome of Bundle.entry.response is a wrapper (not counted) and the empty outcome
// of a ClaimResponse is a code (counted).
func TestXMLEmptyMeasureResolvesWrappersByContext(t *testing.T) {
	const doc = `<Bundle xmlns="http://hl7.org/fhir"><type value="batch-response"/><entry>` +
		`<response><status value="200"/><outcome/></response></entry>` +
		`<entry><resource><ClaimResponse><outcome/></ClaimResponse></resource></entry></Bundle>`
	for _, v := range orcVersions {
		st := &emptyStats{byName: map[string]int{}}
		measureEmpty(strings.NewReader(doc), newEmptyResolver(orcSpecFor(t, v)), st, "x")
		if st.emptyElements != 1 || st.byName["outcome"] != 1 {
			t.Errorf("%s: got %d empty elements %v, want only the outcome of the ClaimResponse", v, st.emptyElements, st.byName)
		}
	}
}

func TestXMLCorpusEmptyElementsAndValues(t *testing.T) {
	var report strings.Builder
	for _, v := range orcVersions {
		files, err := filepath.Glob(filepath.Join(examplesDir, v, "xml", "*.xml"))
		if err != nil || len(files) == 0 {
			t.Logf("no %s XML corpus: skipped", v)
			continue
		}
		sort.Strings(files)
		res := newEmptyResolver(orcSpecFor(t, v))
		st := &emptyStats{byName: map[string]int{}}
		for _, f := range files {
			fh, err := os.Open(f)
			if err != nil {
				t.Fatal(err)
			}
			st.files++
			if measureEmpty(fh, res, st, filepath.Base(f)) {
				st.filesWith++
			}
			fh.Close()
		}
		names := make([]string, 0, len(st.byName))
		for n := range st.byName {
			names = append(names, n)
		}
		sort.Slice(names, func(i, j int) bool { return st.byName[names[i]] > st.byName[names[j]] })
		if len(names) > 10 {
			names = names[:10]
		}
		fmt.Fprintf(&report, "%s: %d files, %d with an empty element or value=\"\"; %d empty elements, %d value=\"\" attributes\n",
			v, st.files, st.filesWith, st.emptyElements, st.emptyValueAttributes)
		for _, n := range names {
			fmt.Fprintf(&report, "  %-24s %d\n", n, st.byName[n])
		}
		for _, e := range st.examples {
			fmt.Fprintf(&report, "  e.g. %s\n", e)
		}
	}
	path := os.Getenv("XML_EMPTY_REPORT")
	if path == "" {
		path = filepath.Join(t.TempDir(), "empty-elements-report.txt")
	}
	if err := os.WriteFile(path, []byte(report.String()), 0o644); err != nil {
		t.Logf("writing the report: %v", err)
	}
	t.Logf("report (%s):\n%s", path, report.String())
}
