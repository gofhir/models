package conformance

// Cases added by the first code review of plan 002 (increment 002, models). Every
// expected value is written by hand from the specification or from the contract:
//
//   - XML 1.0 (https://www.w3.org/TR/xml/): 4.1 (character references and the Legal
//     Character well-formedness constraint), 4.3.3 and Appendix F (the UTF-8
//     signature, U+FEFF, is not part of the document's content).
//   - FHIR XML, http://hl7.org/fhir/R4/xml.html (2.6.1): elements in the FHIR
//     namespace; the order of the elements is the one of the definition.
//   - Plan 002 and contract 002-tests.md: an UnknownResource produces no findings,
//     the report holds the findings before the error, a resource written without its
//     wrapper takes the place of the wrapper in the order.

import (
	"encoding/json"
	"encoding/xml"
	"strings"
	"testing"

	"github.com/gofhir/models/r4/v2"
	"github.com/gofhir/models/r4b/v2"
	"github.com/gofhir/models/r5/v2"
)

const bom = "\ufeff"

func review1Cases() []rigorCase {
	return []rigorCase{
		// Known loss: encoding/xml turns a character reference to a surrogate into
		// U+FFFD (XML 1.0 §4.1, WFC Legal Character), golang/go#84231. models does
		// not read the source bytes to find it (plan 002, principle 10).
		{name: "loss-surrogate-char-ref", doc: pat(`<name><family value="&#xD800;"/></name>`),
			json: `{"resourceType":"Patient","name":[{"family":"\ufffd"}]}`},
		// A reference to a character that is not Char is refused by Go itself.
		{name: "char-ref-to-a-control", doc: pat(`<name><family value="&#x1;"/></name>`), err: "illegal character"},

		// The UTF-8 signature at the first byte is not content (§4.3.3, Appendix F).
		{name: "bom-at-the-start", doc: bom + pat(`<active value="true"/>`),
			json: `{"resourceType":"Patient","active":true}`},
		{name: "bom-then-declaration", doc: bom + `<?xml version="1.0" encoding="UTF-8"?>` + pat(`<active value="true"/>`),
			json: `{"resourceType":"Patient","active":true}`},
		{name: "bom-then-space", doc: bom + "\n" + pat(`<active value="true"/>`),
			json: `{"resourceType":"Patient","active":true}`},
		{name: "bom-with-a-finding-keeps-the-byte-offsets", doc: bom + pat(`<zz/>`),
			issues: []wantIssue{{"UnknownElement", "/Patient/zz[0]", `<zz/>`, 0, 0, 0}},
			json:   `{"resourceType":"Patient"}`},
		// Anywhere else it is text.
		{name: "bom-after-a-space", doc: " " + bom + pat(`<active value="true"/>`), err: "outside the root element"},
		{name: "bom-after-the-root", doc: pat(`<active value="true"/>`) + bom, err: "outside the root element"},
		{name: "bom-twice", doc: bom + bom + pat(`<active value="true"/>`), err: "outside the root element"},
		{name: "bom-inside-the-root", doc: pat(bom + `<active value="true"/>`), err: "unexpected text"},

		// An UnknownResource produces no findings: its root attributes are not looked up.
		{name: "unknown-resource-root-attribute-is-not-a-finding", doc: `<Future xmlns="{F}" flag="x"><child/></Future>`},
		// ...and E2 is still checked in them.
		{name: "unknown-resource-root-xsi-attribute", doc: `<Future xmlns="{F}" xmlns:xsi="{XSI}"><child/></Future>`, err: "XMLSchema-instance"},

		// An <?xml?> inside the content of an UnknownResource is the loss of
		// golang/go#68499 and is accepted without a finding; inside its XHTML it
		// stays an error, as in the narrative.
		{name: "loss-xml-pi-in-an-unknown-resource", doc: `<Future xmlns="{F}"><?xml version="1.0"?><child/></Future>`},
		{name: "xml-pi-in-the-xhtml-of-an-unknown-resource", doc: `<Future xmlns="{F}"><div xmlns="{X}"><?xml version="1.0"?>x</div></Future>`, err: "processing instruction"},

		// An unwrapped resource in Bundle.entry takes the place of `resource`: the
		// elements of the definition are link, fullUrl, resource, search, request, response.
		{name: "unwrapped-resource-then-fullurl-is-out-of-order",
			doc: `<Bundle xmlns="{F}"><entry><Basic/><fullUrl value="urn:a"/></entry></Bundle>`,
			issues: []wantIssue{
				{"UnwrappedResource", "/Bundle/entry[0]/Basic[0]", `<Basic/>`, 0, 0, 0},
				{"OutOfOrderElement", "/Bundle/entry[0]/fullUrl[0]", `<fullUrl value="urn:a"/>`, 0, 0, 0},
			},
			json: `{"resourceType":"Bundle","entry":[{"fullUrl":"urn:a","resource":{"resourceType":"Basic"}}]}`},
		{name: "fullurl-then-unwrapped-resource-is-in-order",
			doc:    `<Bundle xmlns="{F}"><entry><fullUrl value="urn:a"/><Basic/></entry></Bundle>`,
			issues: []wantIssue{{"UnwrappedResource", "/Bundle/entry[0]/Basic[0]", `<Basic/>`, 0, 0, 0}},
			json:   `{"resourceType":"Bundle","entry":[{"fullUrl":"urn:a","resource":{"resourceType":"Basic"}}]}`},
		{name: "unwrapped-resource-then-search-is-in-order",
			doc:    `<Bundle xmlns="{F}"><entry><Basic/><search><mode value="match"/></search></entry></Bundle>`,
			issues: []wantIssue{{"UnwrappedResource", "/Bundle/entry[0]/Basic[0]", `<Basic/>`, 0, 0, 0}},
			json:   `{"resourceType":"Bundle","entry":[{"resource":{"resourceType":"Basic"},"search":{"mode":"match"}}]}`},
	}
}

func TestXMLReview1Reader(t *testing.T) { runRigorCases(t, review1Cases()) }

// The report holds the findings before a depth error: the processing instruction and
// the unknown element come before the resource that is too deep.
func TestXMLReview1ReportBeforeTheDepthError(t *testing.T) {
	doc := rigorSub.Replace(`<?audit x?>` + pat(`<future/><contained><Basic/></contained>`))
	for _, c := range rigorCodecs() {
		t.Run(c.name, func(t *testing.T) {
			old := c.getMaxDepth()
			c.setMaxDepth(1)
			defer c.setMaxDepth(old)
			res, issues, err := c.unmarshalXMLReport([]byte(doc))
			_, plainErr := c.unmarshalXML([]byte(doc))
			if err == nil || !strings.Contains(err.Error(), c.errMaxDepth.Error()) {
				t.Fatalf("want the depth error, got %v", err)
			}
			if plainErr == nil || plainErr.Error() != err.Error() {
				t.Errorf("the two functions disagree: %v / %v", plainErr, err)
			}
			if res != nil {
				t.Error("the resource must be nil")
			}
			want := expectedIssues(t, doc, []wantIssue{
				{"ProcessingInstruction", "/", `<?audit x?>`, 0, 0, 0},
				{"UnknownElement", "/Patient/future[0]", `<future/>`, 0, 0, 0},
			})
			if len(issues) != 2 || issues[0] != want[0] || issues[1] != want[1] {
				t.Errorf("findings before the error: got %s, want %s", issuesString(issues), issuesString(want))
			}
		})
	}
}

// xml.Unmarshal into an UnknownResource reads it (it used to return nil with
// nothing in it), and a root outside the FHIR namespace is E1.
func TestXMLReview1UnmarshalIntoUnknownResource(t *testing.T) {
	type got struct{ typ, raw string }
	read := map[string]func([]byte) (got, error){
		"r4": func(b []byte) (got, error) {
			var u r4.UnknownResource
			err := xml.Unmarshal(b, &u)
			return got{u.Type, u.RawXML}, err
		},
		"r4b": func(b []byte) (got, error) {
			var u r4b.UnknownResource
			err := xml.Unmarshal(b, &u)
			return got{u.Type, u.RawXML}, err
		},
		"r5": func(b []byte) (got, error) {
			var u r5.UnknownResource
			err := xml.Unmarshal(b, &u)
			return got{u.Type, u.RawXML}, err
		},
	}
	for name, f := range read {
		t.Run(name, func(t *testing.T) {
			g, err := f([]byte(rigorSub.Replace(`<Future xmlns="{F}"><child/></Future>`)))
			if err != nil {
				t.Fatal(err)
			}
			if g.typ != "Future" || !strings.HasPrefix(g.raw, "<Future") || !strings.Contains(g.raw, "<child/>") {
				t.Errorf("got type %q, raw %q", g.typ, g.raw)
			}
			for _, tc := range []struct{ doc, mark string }{
				{`<Future xmlns="urn:wrong"><child/></Future>`, "FHIR namespace"},
				{`<Future xmlns="{F}"><child xmlns="urn:wrong"/></Future>`, "FHIR namespace"},
				{`<Future xmlns="{F}" xmlns:xsi="{XSI}"/>`, "XMLSchema-instance"},
				{`<Future xmlns="{F}">text</Future>`, "unexpected text"},
			} {
				if _, err := f([]byte(rigorSub.Replace(tc.doc))); err == nil || !strings.Contains(err.Error(), tc.mark) {
					t.Errorf("%s: want an error with %q, got %v", tc.doc, tc.mark, err)
				}
			}
		})
	}
}

// A datatype and a backbone written by xml.Marshal declare the FHIR namespace on
// their root, so that xml.Unmarshal reads what xml.Marshal wrote.
func roundTripStandalone[T any](t *testing.T, jsonIn, root string) {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(jsonIn), &v); err != nil {
		t.Fatal(err)
	}
	out, err := xml.Marshal(&v)
	if err != nil {
		t.Fatal(err)
	}
	if want := `<` + root + ` xmlns="http://hl7.org/fhir"`; !strings.HasPrefix(string(out), want) {
		t.Errorf("the root does not declare the FHIR namespace: want a prefix %s, got %s", want, out)
	}
	var back T
	if err := xml.Unmarshal(out, &back); err != nil {
		t.Fatalf("reading back what xml.Marshal wrote: %v\n%s", err, out)
	}
	got, _ := json.Marshal(&back) //nolint:errcheck // a value that was just read
	if d := jsonDiff([]byte(jsonIn), got); d != "" {
		t.Errorf("round trip: %s\n got %s", d, got)
	}
}

func TestXMLReview1StandaloneDatatypeAndBackbone(t *testing.T) {
	const name = `{"family":"Lee","given":["A"]}`
	const contact = `{"gender":"female"}`
	t.Run("r4", func(t *testing.T) {
		roundTripStandalone[r4.HumanName](t, name, "HumanName")
		roundTripStandalone[r4.PatientContact](t, contact, "PatientContact")
	})
	t.Run("r4b", func(t *testing.T) {
		roundTripStandalone[r4b.HumanName](t, name, "HumanName")
		roundTripStandalone[r4b.PatientContact](t, contact, "PatientContact")
	})
	t.Run("r5", func(t *testing.T) {
		roundTripStandalone[r5.HumanName](t, name, "HumanName")
		roundTripStandalone[r5.PatientContact](t, contact, "PatientContact")
	})
}

// The writer of an UnknownResource: a UTF-8 signature in front of RawXML is not
// content and is not written; a reference to a surrogate is the known loss (read as
// U+FFFD by Go); a reference to a control character is refused.
func TestXMLReview1WriteUnknownRawXML(t *testing.T) {
	for _, c := range rigorCodecs() {
		t.Run(c.name, func(t *testing.T) {
			out, err := c.marshalXML(c.newUnknown("Foo", rigorSub.Replace(bom+`<Foo xmlns="{F}"><a/></Foo>`)))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(out), bom) {
				t.Errorf("the signature was written: %q", out)
			}
			out, err = c.marshalXML(c.newUnknown("Foo", rigorSub.Replace(`<Foo xmlns="{F}" a="&#xD800;"/>`)))
			if err != nil {
				t.Fatalf("known loss: a reference to a surrogate is accepted: %v", err)
			}
			if s := string(out); !strings.Contains(s, "\ufffd") && !strings.Contains(strings.ToUpper(s), "&#XFFFD;") {
				t.Errorf("known loss: the surrogate reference is written as U+FFFD, got %s", out)
			}
			if out, err = c.marshalXML(c.newUnknown("Foo", rigorSub.Replace(`<Foo xmlns="{F}" a="&#x1;"/>`))); err == nil {
				t.Errorf("a reference to U+0001 was written: %s", out)
			}
		})
	}
}
