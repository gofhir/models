package conformance

// The per-version adapter of the XML rigor tests (contract 002-tests.md, section 2).
//
// It uses the API planned in plan 002, which does not exist yet: these files carry
// the xmlrigor tag, and step 6 removes it. Until then
//
//	go vet -tags xmlrigor ./...
//
// fails only on the names of that API.

import (
	"encoding/xml"
	"errors"

	"github.com/gofhir/models/r4/v2"
	"github.com/gofhir/models/r4b/v2"
	"github.com/gofhir/models/r5/v2"
)

// xmlIssue is the local form of the XMLIssue of each package. Kind is the name of
// the constant, converted with the exported constants of the package and not with
// their numbers.
type xmlIssue struct {
	Kind     string // UnknownElement, UnknownAttribute, DuplicateElement, OutOfOrderElement, ProcessingInstruction, UnwrappedResource
	Location string
	Offset   int64
	Line     int
	Column   int
}

// rigorCodec adds to a codec what the rigor tests need.
type rigorCodec struct {
	codec

	// unmarshalXMLReport is UnmarshalResourceXMLReport. On an error the resource is nil.
	unmarshalXMLReport func([]byte) (any, []xmlIssue, error)

	errXMLTooNested  error
	errJSONTooNested error

	// newUnknown builds an UnknownResource with the given type and captured XML.
	newUnknown func(typ, rawXML string) any

	// xmlMarshalDirect is encoding/xml.Marshal applied to a resource, which reaches
	// MarshalXML without going through MarshalResourceXML.
	xmlMarshalDirect func(any) ([]byte, error)

	// xmlUnmarshalPatient is encoding/xml.Unmarshal into the generated Patient, with
	// the resource back as JSON.
	xmlUnmarshalPatient func([]byte) ([]byte, error)

	// xmlUnmarshalInto is encoding/xml.Unmarshal straight into a generated type
	// (patient, humanname, contact for Patient.contact, bundle), returning only the error.
	xmlUnmarshalInto map[string]func([]byte) error
}

func rigorCodecs() []rigorCodec {
	base := codecs()
	return []rigorCodec{
		{
			codec: base[0],
			unmarshalXMLReport: func(b []byte) (any, []xmlIssue, error) {
				res, list, err := r4.UnmarshalResourceXMLReport(b)
				if res == nil {
					return nil, convertIssues(list, r4Issue), err
				}
				return res, convertIssues(list, r4Issue), err
			},
			errXMLTooNested:  r4.ErrXMLTooNested,
			errJSONTooNested: r4.ErrJSONTooNested,
			newUnknown:       func(typ, raw string) any { return &r4.UnknownResource{Type: typ, RawXML: raw} },
			xmlMarshalDirect: func(v any) ([]byte, error) { return xml.Marshal(v) },
			xmlUnmarshalPatient: func(b []byte) ([]byte, error) {
				var p r4.Patient
				if err := xml.Unmarshal(b, &p); err != nil {
					return nil, err
				}
				return r4.Marshal(&p)
			},
			xmlUnmarshalInto: map[string]func([]byte) error{
				"patient":   directInto[r4.Patient],
				"humanname": directInto[r4.HumanName],
				"contact":   directInto[r4.PatientContact],
				"bundle":    directInto[r4.Bundle],
			},
		},
		{
			codec: base[1],
			unmarshalXMLReport: func(b []byte) (any, []xmlIssue, error) {
				res, list, err := r4b.UnmarshalResourceXMLReport(b)
				if res == nil {
					return nil, convertIssues(list, r4bIssue), err
				}
				return res, convertIssues(list, r4bIssue), err
			},
			errXMLTooNested:  r4b.ErrXMLTooNested,
			errJSONTooNested: r4b.ErrJSONTooNested,
			newUnknown:       func(typ, raw string) any { return &r4b.UnknownResource{Type: typ, RawXML: raw} },
			xmlMarshalDirect: func(v any) ([]byte, error) { return xml.Marshal(v) },
			xmlUnmarshalPatient: func(b []byte) ([]byte, error) {
				var p r4b.Patient
				if err := xml.Unmarshal(b, &p); err != nil {
					return nil, err
				}
				return r4b.Marshal(&p)
			},
			xmlUnmarshalInto: map[string]func([]byte) error{
				"patient":   directInto[r4b.Patient],
				"humanname": directInto[r4b.HumanName],
				"contact":   directInto[r4b.PatientContact],
				"bundle":    directInto[r4b.Bundle],
			},
		},
		{
			codec: base[2],
			unmarshalXMLReport: func(b []byte) (any, []xmlIssue, error) {
				res, list, err := r5.UnmarshalResourceXMLReport(b)
				if res == nil {
					return nil, convertIssues(list, r5Issue), err
				}
				return res, convertIssues(list, r5Issue), err
			},
			errXMLTooNested:  r5.ErrXMLTooNested,
			errJSONTooNested: r5.ErrJSONTooNested,
			newUnknown:       func(typ, raw string) any { return &r5.UnknownResource{Type: typ, RawXML: raw} },
			xmlMarshalDirect: func(v any) ([]byte, error) { return xml.Marshal(v) },
			xmlUnmarshalPatient: func(b []byte) ([]byte, error) {
				var p r5.Patient
				if err := xml.Unmarshal(b, &p); err != nil {
					return nil, err
				}
				return r5.Marshal(&p)
			},
			xmlUnmarshalInto: map[string]func([]byte) error{
				"patient":   directInto[r5.Patient],
				"humanname": directInto[r5.HumanName],
				"contact":   directInto[r5.PatientContact],
				"bundle":    directInto[r5.Bundle],
			},
		},
	}
}

// directInto is xml.Unmarshal into a value of the generated type T.
func directInto[T any](b []byte) error {
	var v T
	return xml.Unmarshal(b, &v)
}

func convertIssues[I any](in []I, f func(I) xmlIssue) []xmlIssue {
	if len(in) == 0 {
		return nil
	}
	out := make([]xmlIssue, len(in))
	for i, x := range in {
		out[i] = f(x)
	}
	return out
}

func kindName[K comparable](k K, names map[K]string) string {
	if n, ok := names[k]; ok {
		return n
	}
	return "?"
}

var r4Kinds = map[r4.XMLIssueKind]string{
	r4.XMLUnknownElement: "UnknownElement", r4.XMLUnknownAttribute: "UnknownAttribute",
	r4.XMLDuplicateElement: "DuplicateElement", r4.XMLOutOfOrderElement: "OutOfOrderElement",
	r4.XMLProcessingInstruction: "ProcessingInstruction", r4.XMLUnwrappedResource: "UnwrappedResource",
}

var r4bKinds = map[r4b.XMLIssueKind]string{
	r4b.XMLUnknownElement: "UnknownElement", r4b.XMLUnknownAttribute: "UnknownAttribute",
	r4b.XMLDuplicateElement: "DuplicateElement", r4b.XMLOutOfOrderElement: "OutOfOrderElement",
	r4b.XMLProcessingInstruction: "ProcessingInstruction", r4b.XMLUnwrappedResource: "UnwrappedResource",
}

var r5Kinds = map[r5.XMLIssueKind]string{
	r5.XMLUnknownElement: "UnknownElement", r5.XMLUnknownAttribute: "UnknownAttribute",
	r5.XMLDuplicateElement: "DuplicateElement", r5.XMLOutOfOrderElement: "OutOfOrderElement",
	r5.XMLProcessingInstruction: "ProcessingInstruction", r5.XMLUnwrappedResource: "UnwrappedResource",
}

func r4Issue(i r4.XMLIssue) xmlIssue {
	return xmlIssue{Kind: kindName(i.Kind, r4Kinds), Location: i.Location, Offset: i.Offset, Line: i.Line, Column: i.Column}
}

func r4bIssue(i r4b.XMLIssue) xmlIssue {
	return xmlIssue{Kind: kindName(i.Kind, r4bKinds), Location: i.Location, Offset: i.Offset, Line: i.Line, Column: i.Column}
}

func r5Issue(i r5.XMLIssue) xmlIssue {
	return xmlIssue{Kind: kindName(i.Kind, r5Kinds), Location: i.Location, Offset: i.Offset, Line: i.Line, Column: i.Column}
}

// errIsXMLTooNested is rule E8 (contract section 3): the new identity, and not the
// JSON one.
func (c rigorCodec) errIsXMLTooNested(err error) bool {
	return errors.Is(err, c.errXMLTooNested) && !errors.Is(err, c.errJSONTooNested)
}
