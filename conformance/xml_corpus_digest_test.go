package conformance

// The corpus pinned against main.
//
// TestXMLReportCorpus compares the two reading functions with each other, so a
// reader that dropped Patient.gender in both would pass it. This test compares what
// the reader reads with what the reader of main (commit 7fdb180, before plan 002)
// read: for each example of the corpus, the SHA-256 of the JSON of the resource.
// Plan 002 changes what is an error, not what a valid document reads as, so no file
// is expected to differ. A file that legitimately would has to be listed in
// corpusJSONChanged below, with the reason.
//
// The digests are in testdata/xml-corpus-json-main.sha256, one line per file:
//
//	<version>/<file> <sha256 of the JSON, hex>
//
// To write them again (from a worktree of main, never from this branch):
//
//	git worktree add --detach /path/to/main 7fdb180
//	ln -s <this tree>/conformance/testdata/examples /path/to/main/conformance/testdata/examples
//	cd /path/to/main/conformance
//	XML_CORPUS_DIGEST_WRITE=/path/to/out.sha256 go test -run TestXMLCorpusJSONMatchesMain .
//
// and copy the file to testdata/xml-corpus-json-main.sha256. This test file uses
// only what main has, so it runs there as it is.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// corpusJSONChanged lists the files whose JSON legitimately differs from main's,
// with the reason. None is expected.
var corpusJSONChanged = map[string]string{}

const corpusDigestFile = "testdata/xml-corpus-json-main.sha256"

func TestXMLCorpusJSONMatchesMain(t *testing.T) {
	got := map[string]string{}
	var keys []string
	for _, c := range codecs() {
		files, err := filepath.Glob(filepath.Join(examplesDir, c.name, "xml", "*.xml"))
		if err != nil {
			t.Fatal(err)
		}
		sort.Strings(files)
		for _, path := range files {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			key := c.name + "/" + filepath.Base(path)
			sum := "error"
			if res, err := c.unmarshalXML(data); err == nil {
				js, err := c.marshalJSON(res)
				if err != nil {
					t.Fatalf("%s: %v", key, err)
				}
				h := sha256.Sum256(js)
				sum = hex.EncodeToString(h[:])
			}
			got[key] = sum
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		t.Skip("no XML corpus: run scripts/fetch-examples.sh")
	}

	if out := os.Getenv("XML_CORPUS_DIGEST_WRITE"); out != "" {
		var b strings.Builder
		for _, k := range keys {
			fmt.Fprintf(&b, "%s %s\n", k, got[k])
		}
		if err := os.WriteFile(out, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %d digests to %s", len(keys), out)
		return
	}

	pinned, err := os.ReadFile(corpusDigestFile)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	for _, line := range strings.Split(string(pinned), "\n") {
		if k, v, ok := strings.Cut(line, " "); ok {
			want[k] = v
		}
	}
	bad := 0
	for _, k := range keys {
		w, ok := want[k]
		switch {
		case !ok:
			t.Errorf("%s: not in %s", k, corpusDigestFile)
		case got[k] != w:
			if reason, listed := corpusJSONChanged[k]; listed {
				t.Logf("%s: differs from main as listed: %s", k, reason)
				continue
			}
			t.Errorf("%s: the JSON differs from the one main reads (%s, main %s)", k, got[k], w)
		}
		if t.Failed() {
			bad++
			if bad >= 25 {
				t.Fatal("stopping after 25 failures")
			}
		}
	}
	if len(want) != len(got) {
		t.Errorf("%d digests pinned, %d files read", len(want), len(got))
	}
}
