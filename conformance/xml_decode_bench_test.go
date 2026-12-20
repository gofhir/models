package conformance

// Decode-only benchmarks of plan 002 (criterion 5): no JSON is written. The same
// file runs against main (UnmarshalResourceXML exists there) to interleave runs.
// The Report variants live in xml_report_bench_test.go, which main does not have.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	r4 "github.com/gofhir/models/r4/v2"
	r4b "github.com/gofhir/models/r4b/v2"
	r5 "github.com/gofhir/models/r5/v2"
)

const benchNS = `xmlns="http://hl7.org/fhir"`

type benchDecoder struct {
	name string
	read func([]byte) error
}

func benchDecoders() []benchDecoder {
	return []benchDecoder{
		{"r4", func(d []byte) error { _, err := r4.UnmarshalResourceXML(d); return err }},
		{"r4b", func(d []byte) error { _, err := r4b.UnmarshalResourceXML(d); return err }},
		{"r5", func(d []byte) error { _, err := r5.UnmarshalResourceXML(d); return err }},
	}
}

// benchCorpus loads the XML corpus of one version before the timer starts.
func benchCorpus(b *testing.B, version string) [][]byte {
	b.Helper()
	files, err := filepath.Glob(filepath.Join(examplesDir, version, "xml", "*.xml"))
	if err != nil || len(files) == 0 {
		b.Skipf("no %s XML corpus: run scripts/fetch-examples.sh", version)
	}
	sort.Strings(files)
	docs := make([][]byte, 0, len(files))
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			b.Fatal(err)
		}
		docs = append(docs, data)
	}
	return docs
}

// benchSynthetic returns the synthetic documents, valid in the three versions.
func benchSynthetic() map[string]string {
	var sb strings.Builder
	small := `<Patient ` + benchNS + `><id value="p1"/><active value="true"/>` +
		`<name><family value="Doe"/><given value="Jane"/></name><gender value="female"/>` +
		`<birthDate value="1980-01-01"/></Patient>`

	sb.Reset()
	sb.WriteString(`<Patient ` + benchNS + `>`)
	for i := 0; i < 2000; i++ {
		fmt.Fprintf(&sb, `<name><family value="F%d"/><given value="G%d"/><given value="H%d"/></name>`, i, i, i)
	}
	sb.WriteString(`</Patient>`)
	longArrays := sb.String()

	sb.Reset()
	sb.WriteString(`<Patient ` + benchNS + `>`)
	for i := 0; i < 500; i++ {
		fmt.Fprintf(&sb, `<contact><relationship><coding><system value="http://s"/><code value="c%d"/></coding></relationship>`+
			`<name><family value="F%d"/></name><telecom><value value="v%d"/></telecom></contact>`, i, i, i)
	}
	sb.WriteString(`</Patient>`)
	backbones := sb.String()

	sb.Reset()
	sb.WriteString(`<Questionnaire ` + benchNS + `><status value="draft"/>`)
	const depth = 60
	for i := 0; i < depth; i++ {
		fmt.Fprintf(&sb, `<item><linkId value="l%d"/><type value="group"/>`, i)
	}
	for i := 0; i < depth; i++ {
		sb.WriteString(`</item>`)
	}
	sb.WriteString(`</Questionnaire>`)
	deep := sb.String()

	sb.Reset()
	sb.WriteString(`<Bundle ` + benchNS + `><type value="collection"/>`)
	for i := 0; i < 300; i++ {
		fmt.Fprintf(&sb, `<entry><resource><Observation><status value="final"/><code><text value="t%d"/></code>`+
			`<valueQuantity><value value="%d"/><unit value="mg"/></valueQuantity></Observation></resource></entry>`, i, i)
	}
	sb.WriteString(`</Bundle>`)
	bundle := sb.String()

	return map[string]string{
		"small": small, "long_arrays": longArrays, "backbones": backbones,
		"deep_nesting": deep, "bundle": bundle,
	}
}

func BenchmarkXMLDecodeCorpus(b *testing.B) {
	for _, d := range benchDecoders() {
		docs := benchCorpus(b, d.name)
		b.Run(d.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for _, doc := range docs {
					if err := d.read(doc); err != nil {
						b.Fatal(err)
					}
				}
			}
		})
	}
}

func BenchmarkXMLDecodeSynthetic(b *testing.B) {
	cases := benchSynthetic()
	names := make([]string, 0, len(cases))
	for n := range cases {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, d := range benchDecoders() {
		for _, n := range names {
			doc := []byte(cases[n])
			b.Run(d.name+"/"+n, func(b *testing.B) {
				if err := d.read(doc); err != nil {
					b.Fatal(err)
				}
				b.SetBytes(int64(len(doc)))
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if err := d.read(doc); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
