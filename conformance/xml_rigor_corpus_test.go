package conformance

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// TestXMLReportCorpus is the criterion 2 of the plan: every official example reads
// with UnmarshalResourceXMLReport without an error and without findings, and gives
// the same resource as UnmarshalResourceXML (compared as the bytes of its JSON, which
// the same value always gives the same).
//
// It has the inventory of roundtrip_test.go (testdata/examples/<version>/xml) and is
// skipped, like it, when the corpus is absent.
func TestXMLReportCorpus(t *testing.T) {
	for _, c := range rigorCodecs() {
		t.Run(c.name, func(t *testing.T) {
			files, err := filepath.Glob(filepath.Join(examplesDir, c.name, "xml", "*.xml"))
			if err != nil {
				t.Fatal(err)
			}
			if len(files) == 0 {
				t.Skipf("no %s XML corpus in %s: run scripts/fetch-examples.sh", c.name, examplesDir)
			}
			sort.Strings(files)
			bad := 0
			for _, path := range files {
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				name := filepath.Base(path)
				resR, issues, errR := c.unmarshalXMLReport(data)
				res, err := c.unmarshalXML(data)
				switch {
				case errR != nil || err != nil:
					t.Errorf("%s: error: report %v, plain %v", name, errR, err)
				case len(issues) > 0:
					t.Errorf("%s: %d findings, first %s", name, len(issues), issuesString(issues[:1]))
				default:
					a, errA := c.marshalJSON(res)
					b, errB := c.marshalJSON(resR)
					if errA != nil || errB != nil {
						t.Errorf("%s: JSON: %v / %v", name, errA, errB)
					} else if !bytes.Equal(a, b) {
						t.Errorf("%s: the two functions read different resources: %s", name, firstByteDiff(a, b))
					}
				}
				if t.Failed() {
					if bad++; bad >= 25 {
						t.Fatal("stopping after 25 failures")
					}
				}
			}
		})
	}
}
