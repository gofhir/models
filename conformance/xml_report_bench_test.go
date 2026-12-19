package conformance

// Report-mode counterpart of xml_decode_bench_test.go. Measured and recorded, no budget.

import (
	"sort"
	"testing"

	r4 "github.com/gofhir/models/r4/v2"
	r4b "github.com/gofhir/models/r4b/v2"
	r5 "github.com/gofhir/models/r5/v2"
)

func benchReporters() []benchDecoder {
	return []benchDecoder{
		{"r4", func(d []byte) error { _, _, err := r4.UnmarshalResourceXMLReport(d); return err }},
		{"r4b", func(d []byte) error { _, _, err := r4b.UnmarshalResourceXMLReport(d); return err }},
		{"r5", func(d []byte) error { _, _, err := r5.UnmarshalResourceXMLReport(d); return err }},
	}
}

func BenchmarkXMLReportCorpus(b *testing.B) {
	for _, d := range benchReporters() {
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

func BenchmarkXMLReportSynthetic(b *testing.B) {
	cases := benchSynthetic()
	names := make([]string, 0, len(cases))
	for n := range cases {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, d := range benchReporters() {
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
