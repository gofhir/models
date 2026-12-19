package conformance

import (
	"bytes"
	"testing"
)

// FuzzUnmarshalResourceXMLReport holds the invariants of the plan for the three
// versions: no panic; UnmarshalResourceXML and UnmarshalResourceXMLReport agree on
// the error and on the resource; the findings are ordered and have a position that
// the offset gives; and, with no error (findings or not), XML to JSON to XML to JSON
// is stable. The seeds are the hand cases and the oracle fixtures.
func FuzzUnmarshalResourceXMLReport(f *testing.F) {
	for _, doc := range rigorSeedDocs() {
		f.Add([]byte(doc))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, c := range rigorCodecs() {
			checkFuzzInput(t, c, data)
		}
	})
}

func checkFuzzInput(t *testing.T, c rigorCodec, data []byte) {
	t.Helper()
	resR, issues, errR := c.unmarshalXMLReport(data)
	res, err := c.unmarshalXML(data)

	if (err == nil) != (errR == nil) || (err != nil && err.Error() != errR.Error()) {
		t.Fatalf("%s: the two functions disagree: plain %v, report %v", c.name, err, errR)
	}
	if err != nil {
		if res != nil || resR != nil {
			t.Fatalf("%s: a resource came back with the error", c.name)
		}
		return
	}

	// Findings: ordered by offset and with the position the offset gives.
	prev := int64(-1)
	for _, x := range issues {
		if x.Offset < prev || x.Offset < 0 || x.Offset > int64(len(data)) {
			t.Fatalf("%s: findings out of order or out of range: %s", c.name, issuesString(issues))
		}
		prev = x.Offset
		line, col := orcLineCol(data, x.Offset)
		if x.Line != line || x.Column != col {
			t.Fatalf("%s: %s has the position %d:%d, the offset says %d:%d", c.name, issuesString([]xmlIssue{x}), x.Line, x.Column, line, col)
		}
	}

	a, okA := jsonOf(c, res)
	b, okB := jsonOf(c, resR)
	if okA != okB || !bytes.Equal(a, b) {
		t.Fatalf("%s: the two functions read different resources", c.name)
	}
	if !okA {
		return // a resource this version does not model cannot go through JSON
	}

	// XML to JSON to XML to JSON.
	back, err := c.unmarshalJSON(a)
	if err != nil {
		t.Fatalf("%s: the JSON it wrote does not read: %v", c.name, err)
	}
	x, err := c.marshalXML(back)
	if err != nil {
		t.Fatalf("%s: the resource read from XML cannot be written as XML: %v", c.name, err)
	}
	again, err := c.unmarshalXML(x)
	if err != nil {
		t.Fatalf("%s: the XML it wrote does not read: %v\n%s", c.name, err, x)
	}
	j2, err := c.marshalJSON(again)
	if err != nil || !bytes.Equal(a, j2) {
		t.Fatalf("%s: XML to JSON to XML to JSON is not stable: %v\n first  %s\n second %s", c.name, err, a, j2)
	}
}
