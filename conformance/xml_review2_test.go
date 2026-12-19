package conformance

// Cases added by the second code review of plan 002 (models increment 002). Each
// expected value is written by hand from the specification or from the contract:
//
//   - XML 1.0 (https://www.w3.org/TR/xml/) 4.3.3 and Appendix F: the signature is
//     the bytes EF BB BF at the start of the entity; the character U+FEFF written
//     as a reference or in a CDATA section is content, not a signature.
//   - Namespaces in XML 1.0 (https://www.w3.org/TR/xml-names/) 6.2: an element has
//     one default namespace declaration, and one attribute named xmlns.
//   - FHIR XML (http://hl7.org/fhir/R4/xml.html 2.6.1): the element is in the FHIR
//     namespace.
//   - Contract: a wrapper holds exactly one resource, and the findings stop at the
//     error.

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"strings"
	"testing"

	"github.com/gofhir/models/r4/v2"
	"github.com/gofhir/models/r4b/v2"
	"github.com/gofhir/models/r5/v2"
)

// An UnknownResource that is read again is the new one, whole: nothing of the
// previous read stays, in either format.
func TestXMLReview2ReusedUnknownResource(t *testing.T) {
	type view struct {
		typ, raw, rawXML string
		id               *string
	}
	type reuse struct {
		jsonThenXML func() (view, error)
		xmlThenJSON func() (view, error)
	}
	const jsonDoc = `{"resourceType":"Future","id":"old"}`
	const xmlDoc = `<Future xmlns="http://hl7.org/fhir"><id value="new"/></Future>`
	const jsonDoc2 = `{"resourceType":"Future","id":"new"}`
	versions := map[string]reuse{
		"r4": {
			func() (view, error) {
				var u r4.UnknownResource
				if err := json.Unmarshal([]byte(jsonDoc), &u); err != nil {
					return view{}, err
				}
				err := xml.Unmarshal([]byte(xmlDoc), &u)
				return view{u.Type, string(u.Raw), u.RawXML, u.GetId()}, err
			},
			func() (view, error) {
				var u r4.UnknownResource
				if err := xml.Unmarshal([]byte(xmlDoc), &u); err != nil {
					return view{}, err
				}
				err := json.Unmarshal([]byte(jsonDoc2), &u)
				return view{u.Type, string(u.Raw), u.RawXML, u.GetId()}, err
			},
		},
		"r4b": {
			func() (view, error) {
				var u r4b.UnknownResource
				if err := json.Unmarshal([]byte(jsonDoc), &u); err != nil {
					return view{}, err
				}
				err := xml.Unmarshal([]byte(xmlDoc), &u)
				return view{u.Type, string(u.Raw), u.RawXML, u.GetId()}, err
			},
			func() (view, error) {
				var u r4b.UnknownResource
				if err := xml.Unmarshal([]byte(xmlDoc), &u); err != nil {
					return view{}, err
				}
				err := json.Unmarshal([]byte(jsonDoc2), &u)
				return view{u.Type, string(u.Raw), u.RawXML, u.GetId()}, err
			},
		},
		"r5": {
			func() (view, error) {
				var u r5.UnknownResource
				if err := json.Unmarshal([]byte(jsonDoc), &u); err != nil {
					return view{}, err
				}
				err := xml.Unmarshal([]byte(xmlDoc), &u)
				return view{u.Type, string(u.Raw), u.RawXML, u.GetId()}, err
			},
			func() (view, error) {
				var u r5.UnknownResource
				if err := xml.Unmarshal([]byte(xmlDoc), &u); err != nil {
					return view{}, err
				}
				err := json.Unmarshal([]byte(jsonDoc2), &u)
				return view{u.Type, string(u.Raw), u.RawXML, u.GetId()}, err
			},
		},
	}
	for name, v := range versions {
		t.Run(name+"/json-then-xml", func(t *testing.T) {
			got, err := v.jsonThenXML()
			if err != nil {
				t.Fatal(err)
			}
			if got.id != nil {
				t.Errorf("the id of the JSON read stayed: %q", *got.id)
			}
			if got.raw != "" {
				t.Errorf("the raw JSON of the previous read stayed: %s", got.raw)
			}
			if !strings.Contains(got.rawXML, `<id value="new"/>`) {
				t.Errorf("RawXML is not the new one: %q", got.rawXML)
			}
		})
		t.Run(name+"/xml-then-json", func(t *testing.T) {
			got, err := v.xmlThenJSON()
			if err != nil {
				t.Fatal(err)
			}
			if got.rawXML != "" {
				t.Errorf("the RawXML of the previous read stayed: %q", got.rawXML)
			}
			if got.id == nil || *got.id != "new" || got.raw != `{"resourceType":"Future","id":"new"}` {
				t.Errorf("not the new JSON read: id %v, raw %s", got.id, got.raw)
			}
		})
	}
}

type reviewErr struct{ msg string }

func (e reviewErr) Error() string { return e.msg }

// A type of the caller that embeds a generated resource and writes itself
// differently is written by its own MarshalXML, not by the private method it
// inherited from the embedded resource.
type embeddedR4 struct{ r4.Patient }

func (embeddedR4) MarshalXML(*xml.Encoder, xml.StartElement) error {
	return reviewErr{"caller marshaler"}
}

type embeddedR4b struct{ r4b.Patient }

func (embeddedR4b) MarshalXML(*xml.Encoder, xml.StartElement) error {
	return reviewErr{"caller marshaler"}
}

type embeddedR5 struct{ r5.Patient }

func (embeddedR5) MarshalXML(*xml.Encoder, xml.StartElement) error {
	return reviewErr{"caller marshaler"}
}

func TestXMLReview2EmbeddedResourceKeepsItsOwnMarshaler(t *testing.T) {
	write := map[string]func() error{
		"r4": func() error {
			var b r4.Bundle
			b.Entry = []r4.BundleEntry{{Resource: &embeddedR4{}}}
			_, err := r4.MarshalResourceXML(&b)
			return err
		},
		"r4b": func() error {
			var b r4b.Bundle
			b.Entry = []r4b.BundleEntry{{Resource: &embeddedR4b{}}}
			_, err := r4b.MarshalResourceXML(&b)
			return err
		},
		"r5": func() error {
			var b r5.Bundle
			b.Entry = []r5.BundleEntry{{Resource: &embeddedR5{}}}
			_, err := r5.MarshalResourceXML(&b)
			return err
		},
	}
	for name, f := range write {
		t.Run(name, func(t *testing.T) {
			var want reviewErr
			if err := f(); !errors.As(err, &want) {
				t.Errorf("the error of the caller's MarshalXML was lost: %v", err)
			}
		})
	}
}

// The signature is bytes EF BB BF at the start of the input, nothing else.
func TestXMLReview2OnlyTheBytesAreASignature(t *testing.T) {
	runRigorCases(t, []rigorCase{
		{name: "bom-bytes", doc: "\xef\xbb\xbf" + pat(`<active value="true"/>`), json: `{"resourceType":"Patient","active":true}`},
		{name: "reference-to-feff", doc: "&#xFEFF;" + pat(`<active value="true"/>`), err: "outside the root element"},
		{name: "cdata-with-feff", doc: "<![CDATA[\ufeff]]>" + pat(`<active value="true"/>`), err: "outside the root element"},
		{name: "bom-bytes-then-reference-to-feff", doc: "\xef\xbb\xbf&#xFEFF;" + pat(`<active value="true"/>`), err: "outside the root element"},
	})
	for _, c := range rigorCodecs() {
		t.Run(c.name+"/rawxml", func(t *testing.T) {
			for _, prefix := range []string{"&#xFEFF;", "<![CDATA[\ufeff]]>"} {
				if out, err := c.marshalXML(c.newUnknown("Foo", prefix+rigorSub.Replace(`<Foo xmlns="{F}"/>`))); err == nil {
					t.Errorf("RawXML with %q in front was written: %s", prefix, out)
				}
			}
			if _, err := c.marshalXML(c.newUnknown("Foo", "\xef\xbb\xbf"+rigorSub.Replace(`<Foo xmlns="{F}"/>`))); err != nil {
				t.Errorf("RawXML with the signature bytes: %v", err)
			}
		})
	}
}

// Encoder.EncodeElement with a start that already binds the default namespace
// writes one binding, not two. A start that binds another default is an error:
// the element has to be in the FHIR namespace, and replacing what the caller asked
// for would hide the mistake.
func encodeWith[T any](t *testing.T, start xml.StartElement) (string, error) {
	t.Helper()
	var v T
	var buf bytes.Buffer
	enc := xml.NewEncoder(&buf)
	err := enc.EncodeElement(&v, start)
	if ferr := enc.Flush(); err == nil {
		err = ferr
	}
	return buf.String(), err
}

func checkNamespaceBinding[T any](t *testing.T) {
	t.Helper()
	const f = "http://hl7.org/fhir"
	good := map[string]xml.StartElement{
		"attr":    {Name: xml.Name{Local: "name"}, Attr: []xml.Attr{{Name: xml.Name{Local: "xmlns"}, Value: f}}},
		"space":   {Name: xml.Name{Space: f, Local: "name"}},
		"both":    {Name: xml.Name{Space: f, Local: "name"}, Attr: []xml.Attr{{Name: xml.Name{Local: "xmlns"}, Value: f}}},
		"neither": {Name: xml.Name{Local: "name"}},
	}
	for name, start := range good {
		out, err := encodeWith[T](t, start)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if n := strings.Count(out, "xmlns="); n != 1 {
			t.Errorf("%s: %d default namespace bindings, want 1: %s", name, n, out)
		}
	}
	bad := map[string]xml.StartElement{
		"other-attr":  {Name: xml.Name{Local: "name"}, Attr: []xml.Attr{{Name: xml.Name{Local: "xmlns"}, Value: "urn:other"}}},
		"other-space": {Name: xml.Name{Space: "urn:other", Local: "name"}},
	}
	for name, start := range bad {
		if out, err := encodeWith[T](t, start); err == nil || !strings.Contains(err.Error(), "FHIR namespace") {
			t.Errorf("%s: want an error naming the FHIR namespace, got %v (%s)", name, err, out)
		}
	}
}

func TestXMLReview2OneDefaultNamespaceBinding(t *testing.T) {
	t.Run("r4", func(t *testing.T) {
		checkNamespaceBinding[r4.HumanName](t)
		checkNamespaceBinding[r4.PatientContact](t)
		checkNamespaceBinding[r4.Patient](t)
	})
	t.Run("r4b", func(t *testing.T) {
		checkNamespaceBinding[r4b.HumanName](t)
		checkNamespaceBinding[r4b.PatientContact](t)
		checkNamespaceBinding[r4b.Patient](t)
	})
	t.Run("r5", func(t *testing.T) {
		checkNamespaceBinding[r5.HumanName](t)
		checkNamespaceBinding[r5.PatientContact](t)
		checkNamespaceBinding[r5.Patient](t)
	})
}

// The conflict between a resource written without its wrapper and one inside it is
// found on entering <resource>, before its content is read: the findings stop there.
func TestXMLReview2WrapperConflictStopsTheFindings(t *testing.T) {
	doc := rigorSub.Replace(`<Bundle xmlns="{F}"><entry><Basic/><resource><Patient><more/></Patient></resource></entry></Bundle>`)
	badDoc := strings.Replace(doc, "<Patient>", `<Patient xmlns="{F}">`, 1)
	for _, d := range []string{doc, badDoc} {
		for _, c := range rigorCodecs() {
			t.Run(c.name, func(t *testing.T) {
				_, issues, err := c.unmarshalXMLReport([]byte(d))
				if err == nil || !strings.Contains(strings.ToLower(err.Error()), "exactly one resource") {
					t.Fatalf("want the E6 error, got %v", err)
				}
				want := expectedIssues(t, d, []wantIssue{{"UnwrappedResource", "/Bundle/entry[0]/Basic[0]", `<Basic/>`, 0, 0, 0}})
				if len(issues) != 1 || issues[0] != want[0] {
					t.Errorf("findings: got %s, want %s", issuesString(issues), issuesString(want))
				}
			})
		}
	}
}
