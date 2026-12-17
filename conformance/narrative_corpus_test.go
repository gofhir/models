package conformance

// Contract 001, section C: the official HL7 corpus against the source div.
//
// The main oracle (C1) compares each div of the source XML with the div of the JSON
// the library produces, using the exact O1 tree. HL7 also publishes its own JSON of
// the same source (C2): it serves as a reference, not as truth, because another
// publisher writes it. Differences against it are classified and kept in a
// ratchet; the "ours" class (the difference is ours) always fails.
//
// Everything is done in a single pass per file and released as soon as it is
// compared, so the whole corpus is never held in memory.

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const narrativeHL7Dir = "testdata/narrative_hl7"

// requireCorpus returns the corpus files. If it is missing, it fails in CI and
// is skipped locally.
func requireCorpus(t *testing.T, version, kind string) []string {
	t.Helper()
	dir := filepath.Join(examplesDir, version, kind)
	files, err := filepath.Glob(filepath.Join(dir, "*."+kind))
	if err != nil {
		t.Fatalf("globbing %s: %v", dir, err)
	}
	if len(files) == 0 {
		if os.Getenv("CI") != "" {
			t.Fatalf("no %s corpus in %s (required in CI) — run scripts/fetch-examples.sh", kind, dir)
		}
		t.Skipf("no %s corpus in %s — run scripts/fetch-examples.sh", kind, dir)
	}
	sort.Strings(files)
	return files
}

// srcDiv is a div as written in the source.
type srcDiv struct {
	tree  []string // O1 tree
	shape []string // elements in order, with "/" if they were self-closed
}

// analyzeDivs walks doc and returns every XHTML div. With rootIsDiv the document
// is a fragment whose root element is the div; otherwise, a div is an XHTML `div`
// child of a FHIR `text` element. Names come translated by encoding/xml, so a
// prefix declared outside the div resolves the same way.
func analyzeDivs(doc []byte, rootIsDiv bool) ([]srcDiv, error) {
	dec := xml.NewDecoder(bytes.NewReader(doc))
	var (
		out   []srcDiv
		stack []xml.Name
		depth int
		cur   *treeBuilder
		shape []string
	)
	for {
		before := dec.InputOffset()
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		after := dec.InputOffset()

		switch t := tok.(type) {
		case xml.StartElement:
			starts := false
			if depth == 0 {
				if rootIsDiv {
					starts = len(stack) == 0 && t.Name.Local == "div"
				} else {
					starts = t.Name == xml.Name{Space: xhtmlNS, Local: "div"} &&
						len(stack) > 0 && stack[len(stack)-1] == xml.Name{Space: fhirNS, Local: "text"}
				}
				if starts {
					cur = &treeBuilder{}
					shape = nil
				}
			}
			stack = append(stack, t.Name)
			if depth > 0 || starts {
				depth++
				cur.feed(t)
				name := "{" + t.Name.Space + "}" + t.Name.Local
				if bytes.HasSuffix(doc[before:after], []byte("/>")) {
					name += "/"
				}
				shape = append(shape, name)
			}
		case xml.EndElement:
			stack = stack[:len(stack)-1]
			if depth > 0 {
				cur.feed(t)
				depth--
				if depth == 0 {
					out = append(out, srcDiv{tree: cur.done(), shape: shape})
					cur = nil
				}
			}
		default:
			if depth > 0 {
				cur.feed(tok)
			}
		}
	}
}

// hl7Name is the name of the HL7 JSON that corresponds to an XML: name(id).xml
// and name.xml give name.json.
var parenSuffix = regexp.MustCompile(`^(.*)\([^()]*\)$`)

func hl7JSONName(xmlFile string) string {
	base := strings.TrimSuffix(filepath.Base(xmlFile), ".xml")
	if m := parenSuffix.FindStringSubmatch(base); m != nil {
		base = m[1]
	}
	return base + ".json"
}

// c2Class classifies the difference between ours and the HL7 JSON from the O1
// trees (those of our string, of the source and of HL7). It returns "" if there is
// no difference, "ours" if ours differs from the source, "unclassified" if the
// difference fits no class, or the classes that explain it joined with "+" and
// sorted. A file can combine classes (for example whitespace and cr-literal), so
// the smallest set of normalizations that makes the two trees equal is searched
// for. "ours" and "unclassified" always fail.
//
// The normalizations are:
//   - whitespace: a blank text node is equivalent to an absent node, and
//     whitespace is collapsed;
//   - cr-literal, directional: CR from the source (from a &#xD;) where HL7 has
//     LF, in attributes and in text. Only our side is normalized;
//   - comment-whitespace, directional: the HL7 comment is ours with each run of
//     whitespace collapsed to a single space (edges not trimmed);
//   - source-differs: same element skeleton and attribute names, and the text or
//     attribute values differ.
func c2Class(ours, source []string, hl7 string) string {
	if treeDiff(ours, source) != "" {
		return "ours"
	}
	h, err := analyzeDivs([]byte(hl7), true)
	if err != nil || len(h) != 1 {
		return "unclassified"
	}
	ht := h[0].tree
	if treeDiff(ours, ht) == "" {
		return ""
	}
	names := []string{"whitespace", "cr-literal", "comment-whitespace", "source-differs"}
	var best []string
	for mask := 1; mask < 1<<len(names); mask++ {
		var used []string
		a, b := ours, ht
		for i, n := range names {
			if mask&(1<<i) == 0 {
				continue
			}
			used = append(used, n)
			switch n {
			case "whitespace":
				a, b = collapseTree(a), collapseTree(b)
			case "cr-literal":
				a = crToLFTree(a)
			case "comment-whitespace":
				a = collapseComments(a)
			case "source-differs":
				a, b = valueSkeleton(a), valueSkeleton(b)
			}
		}
		if treeDiff(a, b) == "" && (best == nil || len(used) < len(best)) {
			best = used
		}
	}
	if best == nil {
		return "unclassified"
	}
	sort.Strings(best)
	return strings.Join(best, "+")
}

// collapseComments collapses each run of whitespace inside comments to a single
// space. It does not trim the edges.
func collapseComments(tree []string) []string {
	out := make([]string, len(tree))
	for i, n := range tree {
		if rest, ok := strings.CutPrefix(n, "comment "); ok {
			var c string
			if _, err := fmt.Sscanf(rest, "%q", &c); err == nil {
				n = "comment " + fmt.Sprintf("%q", spaceRun.ReplaceAllString(c, " "))
			}
		}
		out[i] = n
	}
	return out
}

var spaceRun = regexp.MustCompile(`[ \t\r\n]+`)

// collapseTree collapses whitespace in text nodes and drops the ones that end up
// empty.
func collapseTree(tree []string) []string {
	out := make([]string, 0, len(tree))
	for _, n := range tree {
		if rest, ok := strings.CutPrefix(n, "text "); ok {
			var s string
			if _, err := fmt.Sscanf(rest, "%q", &s); err != nil {
				out = append(out, n)
				continue
			}
			s = strings.Join(strings.Fields(s), " ")
			if s == "" {
				continue
			}
			n = "text " + fmt.Sprintf("%q", s)
		}
		out = append(out, n)
	}
	return out
}

// crToLFTree reads a CR in an attribute value or in text as LF. It normalizes the
// already-decoded values, never the %q representation: a backslash followed by
// "r" is text, not a CR.
func crToLFTree(tree []string) []string {
	fix := func(v string) string {
		return strings.ReplaceAll(strings.ReplaceAll(v, "\r\n", "\n"), "\r", "\n")
	}
	out := make([]string, len(tree))
	for i, n := range tree {
		switch {
		case strings.HasPrefix(n, "text "):
			if v, err := strconv.Unquote(strings.TrimPrefix(n, "text ")); err == nil {
				n = "text " + strconv.Quote(fix(v))
			}
		case strings.HasPrefix(n, "start "):
			n = attrValue.ReplaceAllStringFunc(n, func(m string) string {
				v, err := strconv.Unquote(m[1:])
				if err != nil {
					return m
				}
				return "=" + strconv.Quote(fix(v))
			})
		}
		out[i] = n
	}
	return out
}

var attrValue = regexp.MustCompile(`="(?:[^"\\]|\\.)*"`)

// valueSkeleton replaces the content of text nodes and attribute values, to
// compare only structure and names.
func valueSkeleton(tree []string) []string {
	out := make([]string, len(tree))
	for i, n := range tree {
		switch {
		case strings.HasPrefix(n, "text "):
			n = "text"
		case strings.HasPrefix(n, "start "):
			n = attrValue.ReplaceAllString(n, `=""`)
		}
		out[i] = n
	}
	return out
}

// corpusFinding is a failure of a C check for a file.
type corpusFinding struct{ file, detail string }

type corpusReport struct {
	c1, c3, c4xml, c4json, c5 []corpusFinding
	c2fail                    []corpusFinding // "ours" and "unclassified" classes: always fail
	c2pairing                 []corpusFinding
	exemptHit                 map[string]bool // conversion exemptions that were used
	c2lines                   []string        // "file path class" of the acceptable classes
	files, withDivs, divs     int
	jsonFiles, jsonSkipped    int
}

func (r *corpusReport) add(list *[]corpusFinding, file, format string, args ...any) {
	*list = append(*list, corpusFinding{file, fmt.Sprintf(format, args...)})
}

func reportFindings(t *testing.T, name string, list []corpusFinding) {
	t.Helper()
	if len(list) == 0 {
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d failure(s):\n", len(list))
	for i, f := range list {
		if i == 10 {
			fmt.Fprintf(&b, "  ... and %d more\n", len(list)-10)
			break
		}
		fmt.Fprintf(&b, "  %s: %s\n", f.file, shorten(f.detail))
	}
	t.Errorf("%s: %s", name, b.String())
}

// c2Unpaired is the explicit list of XML files for which HL7 does not publish JSON
// (verified on disk on 17-11-2026). If one shows up paired, or a pair is missing
// that is not listed here, the test fails.
var c2Unpaired = map[string]map[string]string{
	"r4": {
		"conformance-ehrs-rle(conformance-ehrs-rle).xml": "HL7 publishes no JSON for it",
		"ehrsrle-auditevent.profile.xml":                 "HL7 publishes no JSON for it",
		"ehrsrle-provenance.profile.xml":                 "HL7 publishes no JSON for it",
	},
}

// conversionExempt lists the corpus files whose conversion between formats fails
// on purpose, with the reason. Key: version/format/file. If a listed file stops
// failing, the test fails: the list has to be honest.
var conversionExempt = map[string]string{
	"r4/json/package-min-ver.json": "not a resource: it has no resourceType (see expectedNonResources)",
}

func TestNarrativeCorpus(t *testing.T) {
	for _, c := range codecs() {
		t.Run(c.name, func(t *testing.T) {
			xmlFiles := requireCorpus(t, c.name, "xml")
			jsonFiles := requireCorpus(t, c.name, "json")

			rep := &corpusReport{files: len(xmlFiles), jsonFiles: len(jsonFiles), exemptHit: map[string]bool{}}
			jsonDir := filepath.Join(examplesDir, c.name, "json")

			// Pairing by name: a missing or ambiguous pair fails.
			jsonSet := map[string]bool{}
			for _, f := range jsonFiles {
				jsonSet[filepath.Base(f)] = true
			}
			owners := map[string][]string{}
			xmlSet := map[string]bool{}
			for _, f := range xmlFiles {
				owners[hl7JSONName(f)] = append(owners[hl7JSONName(f)], filepath.Base(f))
				xmlSet[filepath.Base(f)] = true
			}
			for name, xs := range owners {
				if len(xs) > 1 {
					rep.add(&rep.c2pairing, name, "ambiguous: %v", xs)
				}
			}
			for file, why := range c2Unpaired[c.name] {
				switch {
				case !xmlSet[file]:
					rep.add(&rep.c2pairing, file, "listed as unpaired (%s) but it is not in the corpus", why)
				case jsonSet[hl7JSONName(file)]:
					rep.add(&rep.c2pairing, file, "listed as unpaired (%s) but %s exists now", why, hl7JSONName(file))
				}
			}

			for _, path := range xmlFiles {
				corpusXMLFile(t, c, path, jsonDir, jsonSet, rep)
			}
			corpusJSONFiles(t, c, jsonFiles, rep)

			for key, why := range conversionExempt {
				if strings.HasPrefix(key, c.name+"/") && !rep.exemptHit[key] {
					rep.add(&rep.c4json, key, "listed as a conversion error (%s) but it converts now", why)
				}
			}

			t.Logf("%d xml files, %d with a narrative div (%d divs); %d json files (%d exempt by an explicit conversion error)",
				rep.files, rep.withDivs, rep.divs, rep.jsonFiles, rep.jsonSkipped)

			t.Run("C1_fidelity", func(t *testing.T) { reportFindings(t, "C1", rep.c1) })
			t.Run("C2_hl7", func(t *testing.T) {
				reportFindings(t, "C2 pairing", rep.c2pairing)
				reportFindings(t, "C2 ours/unclassified", rep.c2fail)
				checkHL7Ratchet(t, c.name, rep.c2lines)
			})
			t.Run("C3_empty_element_shape", func(t *testing.T) { reportFindings(t, "C3", rep.c3) })
			t.Run("C4_well_formed", func(t *testing.T) {
				reportFindings(t, "C4 (div from XML)", rep.c4xml)
				reportFindings(t, "C4 (XML from JSON)", rep.c4json)
			})
			t.Run("C5_idempotence", func(t *testing.T) { reportFindings(t, "C5", rep.c5) })
		})
	}
}

// conversionFailed records a conversion error of a corpus file. If it is in the
// exemption list it is counted and noted; otherwise, it is a failure in list.
func (r *corpusReport) conversionFailed(t *testing.T, version, kind, file string, list *[]corpusFinding, err error) {
	t.Helper()
	key := version + "/" + kind + "/" + file
	if why, ok := conversionExempt[key]; ok {
		r.exemptHit[key] = true
		r.jsonSkipped++
		t.Logf("exempt conversion error %s (%s): %v", key, why, err)
		return
	}
	r.add(list, file, "conversion error: %v", err)
}

func corpusXMLFile(t *testing.T, c codec, path, jsonDir string, jsonSet map[string]bool, rep *corpusReport) {
	t.Helper()
	file := filepath.Base(path)

	// HL7 pairing is verified for every XML, with or without narrative: there is no
	// "<div" prefilter because it would skip a prefixed <h:div>.
	_, unpaired := c2Unpaired[c.name][file]
	jname := hl7JSONName(path)
	if !unpaired && !jsonSet[jname] {
		rep.add(&rep.c2pairing, file, "no HL7 json %s", jname)
	}

	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	srcDivs, err := analyzeDivs(src, false)
	if err != nil {
		rep.add(&rep.c1, file, "the source does not parse: %v", err)
		return
	}
	if len(srcDivs) == 0 {
		return
	}
	rep.withDivs++
	rep.divs += len(srcDivs)

	res, err := c.unmarshalXML(src)
	if err != nil {
		rep.conversionFailed(t, c.name, "xml", file, &rep.c1, fmt.Errorf("unmarshal xml: %w", err))
		return
	}
	ourJSON, err := c.marshalJSON(res)
	if err != nil {
		rep.conversionFailed(t, c.name, "xml", file, &rep.c1, fmt.Errorf("marshal json: %w", err))
		return
	}
	ours, err := jsonDivs(ourJSON)
	if err != nil {
		rep.add(&rep.c1, file, "json output: %v", err)
		return
	}

	// C1, C3 and C4 (div): each div against the source.
	c1ok := len(ours) == len(srcDivs)
	ourTrees := make([][]string, len(ours))
	if !c1ok {
		rep.add(&rep.c1, file, "source has %d divs, output has %d", len(srcDivs), len(ours))
	} else {
		for i := range ours {
			got, err := analyzeDivs([]byte(ours[i].value), true)
			if err != nil || len(got) != 1 {
				rep.add(&rep.c1, file, "%s does not parse as one div: %v", ours[i].path, err)
				c1ok = false
				continue
			}
			ourTrees[i] = got[0].tree
			if d := treeDiff(srcDivs[i].tree, got[0].tree); d != "" {
				rep.add(&rep.c1, file, "%s: %s", ours[i].path, d)
				c1ok = false
			}
			if d := shapeDiff(srcDivs[i].shape, got[0].shape); d != "" {
				rep.add(&rep.c3, file, "%s: %s", ours[i].path, d)
			}
		}
	}
	for _, d := range ours {
		if err := wellFormed([]byte(d.value)); err != nil {
			rep.add(&rep.c4xml, file, "%s: %v", d.path, err)
		}
	}

	// C5: XML -> JSON1 -> XML2 -> JSON2, reusing the model already read.
	checkIdempotence(c, file, res, ours, srcDivs, rep)
	res = nil

	// C2: against the HL7 JSON.
	if unpaired || !jsonSet[jname] {
		return
	}
	hl7Data, err := os.ReadFile(filepath.Join(jsonDir, jname))
	if err != nil {
		t.Fatalf("reading %s: %v", jname, err)
	}
	hl7, err := jsonDivs(hl7Data)
	if err != nil {
		rep.add(&rep.c2pairing, file, "HL7 json %s: %v", jname, err)
		return
	}
	if len(hl7) != len(srcDivs) {
		if line, fail := countDiffers(file, len(hl7), len(srcDivs), c1ok); fail != "" {
			rep.add(&rep.c2fail, file, "%s", fail)
		} else {
			rep.c2lines = append(rep.c2lines, line)
		}
		return
	}
	if !c1ok {
		return // already a C1 failure
	}
	for i := range ours {
		switch class := c2Class(ourTrees[i], srcDivs[i].tree, hl7[i].value); class {
		case "":
		case "ours", "unclassified":
			rep.add(&rep.c2fail, file, "%s: class %s", ours[i].path, class)
		default:
			rep.c2lines = append(rep.c2lines, fmt.Sprintf("%s %s %s", file, ours[i].path, class))
		}
	}
}

// countDiffers decides what to do when HL7 and the source have a different number
// of divs: with C1 passing it is the "file $ count-differs" line; otherwise, a failure.
func countDiffers(file string, hl7, source int, c1ok bool) (line, failure string) {
	if !c1ok {
		return "", fmt.Sprintf("HL7 has %d divs, source %d, and C1 does not pass for this file", hl7, source)
	}
	return file + " $ count-differs", ""
}

func allTrue(b []bool) bool {
	for _, v := range b {
		if !v {
			return false
		}
	}
	return true
}

func shapeDiff(a, b []string) string {
	n := min(len(a), len(b))
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			return fmt.Sprintf("element %d: source %s, output %s", i, a[i], b[i])
		}
	}
	if len(a) != len(b) {
		return fmt.Sprintf("source has %d elements, output %d", len(a), len(b))
	}
	return ""
}

// checkIdempotence does XML -> JSON1 -> XML2 -> JSON2 reusing the model read
// from the source. It compares the JSON1 and JSON2 divs byte by byte and also the
// XML2 div against the source XML one with O1 (XML to XML fidelity).
func checkIdempotence(c codec, file string, res any, divs1 []jsonDiv, src []srcDiv, rep *corpusReport) {
	xml2, err := c.marshalXML(res)
	if err != nil {
		rep.add(&rep.c5, file, "model to xml: %v", err)
		return
	}
	d2, err := analyzeDivs(xml2, false)
	switch {
	case err != nil:
		rep.add(&rep.c5, file, "xml2 does not parse: %v", err)
	case len(d2) != len(src):
		rep.add(&rep.c5, file, "source has %d divs, xml2 has %d", len(src), len(d2))
	default:
		for i := range src {
			if d := treeDiff(src[i].tree, d2[i].tree); d != "" {
				rep.add(&rep.c5, file, "xml2 div %d differs from the source: %s", i, d)
			}
		}
	}
	res2, err := c.unmarshalXML(xml2)
	if err != nil {
		rep.add(&rep.c5, file, "reading our own xml: %v", err)
		return
	}
	json2, err := c.marshalJSON(res2)
	if err != nil {
		rep.add(&rep.c5, file, "second json: %v", err)
		return
	}
	divs2, err := jsonDivs(json2)
	if err != nil {
		rep.add(&rep.c5, file, "second json output: %v", err)
		return
	}
	if len(divs1) != len(divs2) {
		rep.add(&rep.c5, file, "%d divs became %d", len(divs1), len(divs2))
		return
	}
	for i := range divs1 {
		if divs1[i].value != divs2[i].value {
			rep.add(&rep.c5, file, "%s: %s", divs1[i].path, firstByteDiff([]byte(divs1[i].value), []byte(divs2[i].value)))
		}
	}
}

// corpusJSONFiles is C4 over the official JSON: every XML we produce passes O2.
// A conversion error is a failure, unless the file is in conversionExempt.
func corpusJSONFiles(t *testing.T, c codec, files []string, rep *corpusReport) {
	t.Helper()
	for _, path := range files {
		file := filepath.Base(path)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("reading %s: %v", path, err)
		}
		res, err := c.unmarshalJSON(data)
		if err != nil {
			rep.conversionFailed(t, c.name, "json", file, &rep.c4json, fmt.Errorf("unmarshal json: %w", err))
			continue
		}
		out, err := c.marshalXML(res)
		if err != nil {
			rep.conversionFailed(t, c.name, "json", file, &rep.c4json, fmt.Errorf("marshal xml: %w", err))
			continue
		}
		if err := wellFormed(out); err != nil {
			rep.add(&rep.c4json, file, "%v", err)
		}
	}
}

// checkHL7Ratchet compares the acceptable differences against HL7 with the ratchet.
func checkHL7Ratchet(t *testing.T, version string, lines []string) {
	t.Helper()
	path := filepath.Join(narrativeHL7Dir, version+".txt")
	sort.Strings(lines)

	if *updateKnown {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		fmt.Fprintf(&b, "# Differences between our narrative div and the HL7 json example (%s): %d.\n", version, len(lines))
		b.WriteString("#\n# Regenerate with: cd conformance && go test -run TestNarrativeCorpus . -update-known\n")
		b.WriteString("# Format: <xml file> <json path> <class>[+<class>...]  (a file can combine classes)\n")
		b.WriteString("#   whitespace     only whitespace text nodes differ; ours equals the source\n")
		b.WriteString("#   cr-literal     HL7 has LF where the source has &#xD; in an attribute; ours equals the source\n")
		b.WriteString("#   source-differs the source xml already differs from the HL7 json; ours equals the source\n")
		b.WriteString("#   comment-whitespace the HL7 comment is ours with whitespace runs collapsed; ours equals the source\n")
		b.WriteString("#   count-differs  HL7 and the source have a different number of divs; C1 passes for the file\n")
		b.WriteString("# The classes \"ours\" and \"unclassified\" are never recorded: they always fail.\n\n")
		for _, l := range lines {
			b.WriteString(l + "\n")
		}
		if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("recorded %d differences in %s", len(lines), path)
		return
	}

	known, err := readKnownFailures(path)
	if err != nil {
		if os.IsNotExist(err) {
			t.Fatalf("no HL7 ratchet at %s.\nCreate it with: cd conformance && go test -run TestNarrativeCorpus . -update-known", path)
		}
		t.Fatalf("reading %s: %v", path, err)
	}
	current := map[string]bool{}
	for _, l := range lines {
		current[l] = true
	}
	var added, removed []string
	for l := range current {
		if !known[l] {
			added = append(added, l)
		}
	}
	for l := range known {
		if !current[l] {
			removed = append(removed, l)
		}
	}
	sort.Strings(added)
	sort.Strings(removed)
	if len(added) > 0 {
		t.Errorf("%d new difference(s) against HL7:\n  %s", len(added), strings.Join(head(added, 15), "\n  "))
	}
	if len(removed) > 0 {
		t.Errorf("%d recorded difference(s) are gone — record the progress with -update-known:\n  %s",
			len(removed), strings.Join(head(removed, 15), "\n  "))
	}
}

func head(s []string, n int) []string {
	if len(s) > n {
		return append(s[:n:n], fmt.Sprintf("... and %d more", len(s)-n))
	}
	return s
}

// BenchmarkNarrativeCorpusXMLToJSON converts the R4 corpus divs and reports time
// and allocations. It runs before and after the implementation.
func BenchmarkNarrativeCorpusXMLToJSON(b *testing.B) {
	files, err := filepath.Glob(filepath.Join(examplesDir, "r4", "xml", "*.xml"))
	if err != nil || len(files) == 0 {
		b.Skip("no r4 xml corpus — run scripts/fetch-examples.sh")
	}
	sort.Strings(files)
	// Only files with narrative, with a byte cap to bound memory.
	const maxBytes = 8 << 20
	var docs [][]byte
	total := 0
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			b.Fatal(err)
		}
		if !bytes.Contains(data, []byte("<div")) {
			continue
		}
		if total+len(data) > maxBytes {
			break
		}
		total += len(data)
		docs = append(docs, data)
	}
	b.Logf("%d documents, %d bytes", len(docs), total)
	c := codecs()[0]
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, d := range docs {
			res, err := c.unmarshalXML(d)
			if err != nil {
				b.Fatalf("decode: %v", err)
			}
			if _, err := c.marshalJSON(res); err != nil {
				b.Fatal(err)
			}
		}
	}
}

// BenchmarkNarrativeCorpusJSONToXML measures the write side: MarshalResourceXML over
// R4 JSON examples that carry a narrative. Decoding happens before the timer, so the
// number is the XML encoder alone, which is where the narrative's parent goes through
// a buffer and the div is validated before being copied.
func BenchmarkNarrativeCorpusJSONToXML(b *testing.B) {
	files, err := filepath.Glob(filepath.Join(examplesDir, "r4", "json", "*.json"))
	if err != nil || len(files) == 0 {
		b.Skip("no r4 json corpus — run scripts/fetch-examples.sh")
	}
	sort.Strings(files)
	// Same byte cap as the read benchmark, to bound memory.
	const maxBytes = 8 << 20
	c := codecs()[0]
	var models []any
	total := 0
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			b.Fatal(err)
		}
		if !bytes.Contains(data, []byte(`"div"`)) {
			continue
		}
		if total+len(data) > maxBytes {
			break
		}
		res, err := c.unmarshalJSON(data)
		if err != nil {
			continue // not a resource document; the round-trip suite owns those
		}
		total += len(data)
		models = append(models, res)
	}
	b.Logf("%d resources, %d JSON bytes", len(models), total)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, m := range models {
			if _, err := c.marshalXML(m); err != nil {
				b.Fatalf("encode: %v", err)
			}
		}
	}
}

// TestNarrativeShapeDetector tests the self-closed element detector with literal
// expected sequences (C3): the shape is read from the bytes.
func TestNarrativeShapeDetector(t *testing.T) {
	const x = "{" + xhtmlNS + "}"
	cases := []struct {
		name string
		div  string
		want []string
	}{
		{"self-closed", `<div xmlns="{X}"><br/></div>`, []string{x + "div", x + "br/"}},
		{"space before slash", `<div xmlns="{X}"><br /></div>`, []string{x + "div", x + "br/"}},
		{"newline before slash", "<div xmlns=\"{X}\"><br\n/></div>", []string{x + "div", x + "br/"}},
		{"empty pair", `<div xmlns="{X}"><a></a></div>`, []string{x + "div", x + "a"}},
		{"self-closed with attribute", `<div xmlns="{X}"><img src="a/"/></div>`, []string{x + "div", x + "img/"}},
		{"attribute ending in slash", `<div xmlns="{X}"><a href="q/"></a></div>`, []string{x + "div", x + "a"}},
		{"nested", `<div xmlns="{X}"><p><b/><i></i></p><br/></div>`,
			[]string{x + "div", x + "p", x + "b/", x + "i", x + "br/"}},
		{"comment that looks like a tag", `<div xmlns="{X}"><!-- <b/> --><p></p></div>`, []string{x + "div", x + "p"}},
		{"cdata that looks like a tag", `<div xmlns="{X}"><![CDATA[<i></i>]]><p/></div>`, []string{x + "div", x + "p/"}},
		{"root self-closed", `<div xmlns="{X}"/>`, []string{x + "div/"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := analyzeDivs([]byte(nsSub.Replace(tc.div)), true)
			if err != nil || len(got) != 1 {
				t.Fatalf("analyze: %v (%d divs)", err, len(got))
			}
			if d := shapeDiff(tc.want, got[0].shape); d != "" {
				t.Errorf("shape %v, want %v: %s", got[0].shape, tc.want, d)
			}
		})
	}
}

// TestNarrativeC2Classifier tests the classification against HL7 with small
// fixtures, for each class and in both directions.
func TestNarrativeC2Classifier(t *testing.T) {
	tree := func(s string) []string {
		d, err := analyzeDivs([]byte(nsSub.Replace(s)), true)
		if err != nil || len(d) != 1 {
			t.Fatalf("fixture %q: %v", s, err)
		}
		return d[0].tree
	}
	cases := []struct {
		name         string
		ours, source string // our tree and the source one
		hl7          string
		want         string
	}{
		{"equal", `<div xmlns="{X}"><p a="1">x</p></div>`, `<div xmlns="{X}"><p a="1">x</p></div>`, `<div xmlns="{X}"><p a="1">x</p></div>`, ""},
		{"whitespace: more in ours", `<div xmlns="{X}"><p>a  b</p>
</div>`, `<div xmlns="{X}"><p>a  b</p>
</div>`, `<div xmlns="{X}"><p>a b</p></div>`, "whitespace"},
		{"whitespace: more in HL7", `<div xmlns="{X}"><p>a b</p></div>`, `<div xmlns="{X}"><p>a b</p></div>`, `<div xmlns="{X}"> <p>a   b</p> </div>`, "whitespace"},
		{"cr-literal: source CR, HL7 LF", `<div xmlns="{X}"><p t="a&#xD;b"/></div>`, `<div xmlns="{X}"><p t="a&#xD;b"/></div>`, "<div xmlns=\"{X}\"><p t=\"a\nb\"/></div>", "cr-literal"},
		{"cr: HL7 has the CR and the source the LF (not cr-literal)", "<div xmlns=\"{X}\"><p t=\"a\nb\"/></div>", "<div xmlns=\"{X}\"><p t=\"a\nb\"/></div>", `<div xmlns="{X}"><p t="a&#xD;b"/></div>`, "source-differs"},
		{"CR in text is whitespace", `<div xmlns="{X}"><p>a&#xD;b</p></div>`, `<div xmlns="{X}"><p>a&#xD;b</p></div>`, "<div xmlns=\"{X}\"><p>a\nb</p></div>", "whitespace"},
		{"cr-literal in an attribute, two CR", `<div xmlns="{X}"><span title="&#xD;&#xD;"/></div>`, `<div xmlns="{X}"><span title="&#xD;&#xD;"/></div>`, "<div xmlns=\"{X}\"><span title=\"\n\n\"/></div>", "cr-literal"},
		{"whitespace: absent node vs whitespace-only node", `<div xmlns="{X}"><p>x</p>
  </div>`, `<div xmlns="{X}"><p>x</p>
  </div>`, `<div xmlns="{X}"><p>x</p></div>`, "whitespace"},
		{"whitespace: whitespace-only node absent in ours", `<div xmlns="{X}"><p>x</p></div>`, `<div xmlns="{X}"><p>x</p></div>`, `<div xmlns="{X}"><p>x</p>
</div>`, "whitespace"},
		{"source-differs: attribute value", `<div xmlns="{X}"><p title="4.3.0-cibuild">x</p></div>`, `<div xmlns="{X}"><p title="4.3.0-cibuild">x</p></div>`, `<div xmlns="{X}"><p title="4.3.0">x</p></div>`, "source-differs"},
		{"combined: whitespace and cr-literal", "<div xmlns=\"{X}\"><p t=\"a&#xD;b\">x</p>\n</div>", "<div xmlns=\"{X}\"><p t=\"a&#xD;b\">x</p>\n</div>", "<div xmlns=\"{X}\"><p t=\"a\nb\">x</p></div>", "cr-literal+whitespace"},
		{"combined: whitespace and source-differs", `<div xmlns="{X}"><p t="1">x</p>
</div>`, `<div xmlns="{X}"><p t="1">x</p>
</div>`, `<div xmlns="{X}"><p t="2">x</p></div>`, "source-differs+whitespace"},
		{"comment-whitespace: runs collapsed in HL7", `<div xmlns="{X}"><!--  a   b  --><p>x</p></div>`, `<div xmlns="{X}"><!--  a   b  --><p>x</p></div>`, `<div xmlns="{X}"><!-- a b --><p>x</p></div>`, "comment-whitespace"},
		{"comment-whitespace: the other direction", `<div xmlns="{X}"><!-- a b --><p>x</p></div>`, `<div xmlns="{X}"><!-- a b --><p>x</p></div>`, `<div xmlns="{X}"><!--  a   b  --><p>x</p></div>`, "unclassified"},
		{"comment text differs", `<div xmlns="{X}"><!-- a b --><p>x</p></div>`, `<div xmlns="{X}"><!-- a b --><p>x</p></div>`, `<div xmlns="{X}"><!-- a c --><p>x</p></div>`, "unclassified"},
		{"literal backslash-r is not a CR", `<div xmlns="{X}"><p t="a\r">x</p></div>`, `<div xmlns="{X}"><p t="a\r">x</p></div>`, `<div xmlns="{X}"><p t="a\n">x</p></div>`, "source-differs"},
		{"attribute name differs", `<div xmlns="{X}"><p a="1">x</p></div>`, `<div xmlns="{X}"><p a="1">x</p></div>`, `<div xmlns="{X}"><p b="1">x</p></div>`, "unclassified"},
		{"source-differs: text", `<div xmlns="{X}"><p>x</p></div>`, `<div xmlns="{X}"><p>x</p></div>`, `<div xmlns="{X}"><p>y</p></div>`, "source-differs"},
		{"source-differs: text and spaces", `<div xmlns="{X}"><p>x</p></div>`, `<div xmlns="{X}"><p>x</p></div>`, `<div xmlns="{X}"> <p>y </p></div>`, "source-differs+whitespace"},
		{"ours differs from the source", `<div xmlns="{X}"><p>x</p></div>`, `<div xmlns="{X}"><p>y</p></div>`, `<div xmlns="{X}"><p>y</p></div>`, "ours"},
		{"ours differs and HL7 equals ours", `<div xmlns="{X}"><p>x</p></div>`, `<div xmlns="{X}"><p>y</p></div>`, `<div xmlns="{X}"><p>x</p></div>`, "ours"},
		{"attribute value differs", `<div xmlns="{X}"><p a="1">x</p></div>`, `<div xmlns="{X}"><p a="1">x</p></div>`, `<div xmlns="{X}"><p a="2">x</p></div>`, "source-differs"},
		{"structure differs", `<div xmlns="{X}"><p>x</p></div>`, `<div xmlns="{X}"><p>x</p></div>`, `<div xmlns="{X}"><b>x</b></div>`, "unclassified"},
		{"extra element in HL7", `<div xmlns="{X}"><p>x</p></div>`, `<div xmlns="{X}"><p>x</p></div>`, `<div xmlns="{X}"><p>x</p><br/></div>`, "unclassified"},
		{"malformed HL7", `<div xmlns="{X}"><p>x</p></div>`, `<div xmlns="{X}"><p>x</p></div>`, `<div xmlns="{X}"><p>x</div>`, "unclassified"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := c2Class(tree(tc.ours), tree(tc.source), nsSub.Replace(tc.hl7))
			if got != tc.want {
				t.Errorf("class %q, want %q", got, tc.want)
			}
		})
	}
}

func TestNarrativeCountDiffers(t *testing.T) {
	line, fail := countDiffers("a.xml", 2, 3, true)
	if line != "a.xml $ count-differs" || fail != "" {
		t.Errorf("with C1 passing: line %q, failure %q", line, fail)
	}
	line, fail = countDiffers("a.xml", 0, 1, false)
	if line != "" || fail == "" {
		t.Errorf("with C1 failing: line %q, failure %q; want a failure", line, fail)
	}
}
