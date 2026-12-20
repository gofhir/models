package conformance

// Export of the XML rigor cases for scripts/compare-hl7-xml.sh (plan 002, step 7).
// It is not a test of the library: it only runs when XML_RIGOR_EXPORT names a
// directory, and then it writes there the hand cases and a sample of the
// metamorphic mutations (R4) as <name>.xml, with an index.tsv that says how this
// library classifies each one (error, findings or ok).

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func exportName(s string) string {
	return strings.NewReplacer("/", "__", " ", "_", ":", "_", "<", "_", ">", "_", "\"", "_").Replace(s)
}

func exportClass(c rigorCodec, data []byte) string {
	_, issues, err := c.unmarshalXMLReport(data)
	switch {
	case err != nil:
		return "error\t" + strings.ReplaceAll(err.Error(), "\n", " ")
	case len(issues) > 0:
		kinds := make([]string, 0, len(issues))
		for _, x := range issues {
			kinds = append(kinds, x.Kind+"@"+x.Location)
		}
		return "findings\t" + strings.Join(kinds, " | ")
	}
	return "ok\t"
}

func TestExportXMLRigorCasesForHL7(t *testing.T) {
	dir := os.Getenv("XML_RIGOR_EXPORT")
	if dir == "" {
		t.Skip("XML_RIGOR_EXPORT is not set")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var index strings.Builder
	index.WriteString("file\tgroup\tour_class\tour_detail\n")
	c := rigorCodecs()[0] // R4

	hand := map[string][]rigorCase{
		"E1": e1Cases(), "E2": e2Cases(), "E3": e3Cases(), "E4": e4Cases(),
		"E5": e5Cases(), "E6": e6Cases(), "E7": e7Cases(),
		"findings": findingCases(), "knownloss": knownLossCases(),
	}
	groups := []string{"E1", "E2", "E3", "E4", "E5", "E6", "E7", "findings", "knownloss"}
	n := 0
	for _, g := range groups {
		for _, tc := range hand[g] {
			if tc.only != "" && tc.only != "r4" {
				continue
			}
			doc := rigorSub.Replace(tc.doc)
			file := "hand-" + g + "-" + exportName(tc.name) + ".xml"
			if err := os.WriteFile(filepath.Join(dir, file), []byte(doc), 0o644); err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(&index, "%s\thand/%s\t%s\n", file, g, exportClass(c, []byte(doc)))
			n++
		}
	}

	// A sample of the metamorphic mutations: one per class on every 60th document.
	spec := orcSpecFor(t, "r4")
	files := orcCorpusFiles(t, "r4")
	m := 0
	for i := 0; i < len(files); i += 60 {
		data, err := os.ReadFile(files[i])
		if err != nil {
			t.Fatal(err)
		}
		orig, err := orcParse(data)
		if err != nil {
			t.Fatal(err)
		}
		for _, mu := range orcMutations() {
			a, ok := orcMutate(spec, orig, mu, uint64(i)+1)
			if !ok {
				continue
			}
			file := fmt.Sprintf("meta-%s-%s", mu.Class, strings.TrimSuffix(filepath.Base(files[i]), ".xml")) + ".xml"
			if err := os.WriteFile(filepath.Join(dir, file), a.Data, 0o644); err != nil {
				t.Fatal(err)
			}
			want := "ok"
			if a.Want.ErrMark != "" {
				want = "error(" + a.Want.ErrMark + ")"
			} else if len(a.Issues) > 0 {
				want = "findings"
			}
			fmt.Fprintf(&index, "%s\tmeta/%s\t%s\toracle expects %s\n", file, mu.Class, exportClass(c, a.Data), want)
			m++
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "index.tsv"), []byte(index.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("exported %d hand cases and %d metamorphic documents to %s", n, m, dir)
}
