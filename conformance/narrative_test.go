package conformance

// Narrative fidelity against the source is covered by C1 and C5 of
// narrative_corpus_test.go with an exact oracle; the targeted cases remain here.

import (
	"strings"
	"testing"

	// The corpus-wide checks drive all three versions through codecs(); the
	// targeted cases below need concrete types, and r4 is representative — the
	// XHTML handling is generated from one template for all three.
	"github.com/gofhir/models/r4/v2"
)

// TestNarrativeXHTMLIsNotRewritten pins the boundary between the self-closing
// rewrite and the narrative.
//
// MarshalResourceXML post-processes its output with a regular expression that
// turns <tag attr=""></tag> into <tag attr=""/>, because encoding/xml cannot emit
// self-closing elements and FHIR spells primitives that way. That rewrite used to
// run over the whole document, narrative included, so an author's
// <a href="q"></a> came back as <a href="q"/> — the same element in XML, a
// different one to an HTML parser, and either way not the verbatim carriage the
// specification asks for.
//
// The cases below are the ones that make the cut non-trivial: a div nested inside
// the narrative, a self-closing div, and the requirement that primitives outside
// the narrative still collapse.
func TestNarrativeXHTMLIsNotRewritten(t *testing.T) {
	const ns = `xmlns="http://www.w3.org/1999/xhtml"`

	tests := []struct {
		name     string
		div      string
		preserve []string
	}{
		{
			name:     "empty anchor keeps its closing tag",
			div:      `<div ` + ns + `><a href="q"></a></div>`,
			preserve: []string{`<a href="q"></a>`},
		},
		{
			name:     "nested div does not end the protected region early",
			div:      `<div ` + ns + `><div class="c"><a href="q"></a></div></div>`,
			preserve: []string{`<div class="c">`, `<a href="q"></a>`},
		},
		{
			name:     "mixed empty elements are left alone",
			div:      `<div ` + ns + `><br/><img src="a"></img></div>`,
			preserve: []string{`<br/>`, `<img src="a"></img>`},
		},
		{
			name:     "self-closing div does not swallow the rest",
			div:      `<div ` + ns + `/>`,
			preserve: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			patient := &r4.Patient{
				Id: r4.Ptr("x"),
				Text: &r4.Narrative{
					Status: r4.Ptr(r4.NarrativeStatusGenerated),
					Div:    r4.Ptr(tt.div),
				},
			}

			out, err := r4.MarshalResourceXML(patient)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			got := string(out)

			for _, want := range tt.preserve {
				if !strings.Contains(got, want) {
					t.Errorf("narrative was rewritten: %s is missing from\n  %s", want, got)
				}
			}

			// The rewrite must still apply everywhere else, or this fix would have
			// traded one defect for a document full of expanded primitives.
			if !strings.Contains(got, `<id value="x"/>`) {
				t.Errorf("primitives outside the narrative stopped collapsing:\n  %s", got)
			}

			// And the document still has to survive a round-trip.
			back, err := r4.UnmarshalResourceXML(out)
			if err != nil {
				t.Fatalf("re-parse: %v", err)
			}
			if back.(*r4.Patient).Text == nil || back.(*r4.Patient).Text.Div == nil {
				t.Error("narrative lost on re-parse")
			}
		})
	}
}

// TestMalformedNarrativeIsRejected covers the other half of the old behavior:
// the div was written into the document unchecked, so broken markup produced
// output that was not well-formed XML while MarshalResourceXML reported success.
func TestMalformedNarrativeIsRejected(t *testing.T) {
	for _, tt := range []struct {
		name string
		div  string
	}{
		{"unclosed element", `<div><p>unclosed</div>`},
		{"not a div", `<span xmlns="http://www.w3.org/1999/xhtml">x</span>`},
		{"plain text", `just text`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			patient := &r4.Patient{
				Text: &r4.Narrative{Div: r4.Ptr(tt.div)},
			}
			if _, err := r4.MarshalResourceXML(patient); err == nil {
				t.Error("malformed narrative was accepted; it used to produce output that is not well-formed with a nil error")
			}
		})
	}
}
