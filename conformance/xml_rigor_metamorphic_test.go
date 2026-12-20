package conformance

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Metamorphic test of the XML reader rigor (plan 002, "Tests y datos", contract
// section 6). Every document of the official corpus gets one mutation of each class
// of the plan; the oracle (xml_oracle_*_test.go, independent of the generated code)
// computes what the reader must answer, and the reader is compared with it: an
// error with the mark of its rule, or the exact list of findings with class,
// location, offset, line and column.
//
// Size. The oracle and the mutator alone cost 1.6 ms per mutation in R4 and R4B and
// 2.0 ms in R5, measured with TestOracleMutatorTiming on every 5th document: 3387,
// 3436 and 4046 mutations, 5.3 s, 5.5 s and 8.1 s. The current reader costs about
// 1 ms per read of the same documents (measured over 3405, 3465 and 4080 reads,
// 3.2 s, 3.2 s and 5.1 s). Each mutation is read twice (UnmarshalResourceXML and
// UnmarshalResourceXMLReport), so every 5th document is about 11 000 mutations,
// 22 000 reads and an estimated 45 s for the three versions. The plan estimated
// 36 000 reads; the stride of 5 keeps the test under the 60 s asked for it.
const metamorphicStride = 5

func orcToIssues(list []orcIssue) []xmlIssue {
	var out []xmlIssue
	for _, x := range list {
		out = append(out, xmlIssue{Kind: x.Kind, Location: x.Location, Offset: x.Offset, Line: x.Line, Column: x.Column})
	}
	return out
}

// checkMutated reads a mutated document with both functions and compares the answer
// with the oracle. It returns a description of the first difference, or "".
//
// When same is not nil it is the JSON of the unmutated document as UnmarshalResourceXML
// reads it, and both functions must give exactly that resource.
func checkMutated(c rigorCodec, data []byte, want orcWant, issues []orcIssue, same []byte) string {
	resR, gotIssues, errR := c.unmarshalXMLReport(data)
	res, err := c.unmarshalXML(data)
	if (err == nil) != (errR == nil) || (err != nil && err.Error() != errR.Error()) {
		return fmt.Sprintf("the two functions disagree: plain %v, report %v", err, errR)
	}
	if want.ErrMark != "" {
		if err == nil {
			return "no error, want one with " + want.ErrMark
		}
		if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(want.ErrMark)) {
			return fmt.Sprintf("the error does not carry %q: %v", want.ErrMark, err)
		}
		if res != nil || resR != nil {
			return "a resource came back with the error"
		}
		return ""
	}
	if err != nil {
		return "unexpected error: " + err.Error()
	}
	if same != nil {
		for name, r := range map[string]any{"UnmarshalResourceXML": res, "UnmarshalResourceXMLReport": resR} {
			got, err := c.marshalJSON(r)
			if err != nil {
				return name + ": JSON: " + err.Error()
			}
			if !bytes.Equal(got, same) {
				return name + ": the resource is not the one of the unmutated document: " + firstByteDiff(got, same)
			}
		}
	}
	exp := orcToIssues(issues)
	if len(exp) != len(gotIssues) {
		return fmt.Sprintf("findings: got %s, want %s", issuesString(gotIssues), issuesString(exp))
	}
	for i := range exp {
		if exp[i] != gotIssues[i] {
			return fmt.Sprintf("finding %d: got %s, want %s", i, issuesString(gotIssues[i:i+1]), issuesString(exp[i:i+1]))
		}
	}
	return ""
}

func sameFor(class string, base []byte) []byte {
	if orcSameResource[class] {
		return base
	}
	return nil
}

func TestXMLMetamorphic(t *testing.T) {
	for _, c := range rigorCodecs() {
		t.Run(c.name, func(t *testing.T) {
			spec := orcSpecFor(t, c.name)
			files := orcCorpusFiles(t, c.name)
			applied := map[string]int{}
			failures, total := 0, 0
			report := func(file, class string, data []byte, msg string) {
				t.Errorf("%s %s: %s", filepath.Base(file), class, msg)
				failures++
				if failures >= 25 {
					t.Fatalf("stopping after %d failures", failures)
				}
			}
			for i := 0; i < len(files); i += metamorphicStride {
				data, err := os.ReadFile(files[i])
				if err != nil {
					t.Fatal(err)
				}
				orig, err := orcParse(data)
				if err != nil {
					t.Fatal(err)
				}
				// The control: the unmutated tree, written by the oracle, reads with no finding.
				plain, _ := orcSerialize(orig)
				// The resource of the unmutated document as today's reader reads it. It is
				// read from the oracle's own writing: the oracle writes an empty element as
				// <x/>, and the narrative keeps the spelling of the source (<x></x>).
				var base []byte
				if r, err := c.unmarshalXML(plain); err == nil {
					base, _ = jsonOf(c, r)
				}
				if msg := checkMutated(c, plain, orcWant{}, nil, base); msg != "" {
					report(files[i], "control", plain, msg)
				}
				for _, mu := range orcMutations() {
					a, ok := orcMutate(spec, orig, mu, uint64(i)+1)
					if !ok {
						continue
					}
					applied[mu.Class]++
					total++
					if msg := checkMutated(c, a.Data, a.Want, a.Issues, sameFor(mu.Class, base)); msg != "" {
						report(files[i], mu.Class, a.Data, msg)
					}
				}
			}
			t.Logf("%s: %d mutations over every %dth document", c.name, total, metamorphicStride)
			for _, mu := range orcMutations() {
				if applied[mu.Class] == 0 {
					t.Errorf("the class %s was never applied", mu.Class)
				}
			}
		})
	}
}
