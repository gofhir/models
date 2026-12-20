#!/usr/bin/env bash
# Compare the XML reader rigor of this library with the HL7 validator (plan 002, step 7).
# Outside CI: it needs java and the network.
#
#   scripts/compare-hl7-xml.sh [OUT_DIR]
#
# It downloads validator_cli.jar of a pinned release into a cache directory (not the
# repository), checks its SHA-256, exports the hand cases and a sample of the
# metamorphic mutations (go test, XML_RIGOR_EXPORT), runs the validator on each and
# writes OUT_DIR/classification.tsv: case, our class, the HL7 class and its messages.
set -euo pipefail

# Release https://github.com/hapifhir/org.hl7.fhir.core/releases/tag/7.0.10 (read 18-12-2026).
VALIDATOR_VERSION="7.0.10"
VALIDATOR_URL="https://github.com/hapifhir/org.hl7.fhir.core/releases/download/${VALIDATOR_VERSION}/validator_cli.jar"
VALIDATOR_SHA256="ffbde7e60e6a949a0bc6f73461732f06f47fad96e2df13bd95094c83e5143e37"
FHIR_VERSION="4.0.1"

root="$(cd "$(dirname "$0")/.." && pwd)"
cache="${HL7_CACHE_DIR:-$HOME/.cache/gofhir-models-hl7}"
out="${1:-$root/.hl7-compare}"
jar="$cache/validator_cli-$VALIDATOR_VERSION.jar"

sha256() { if command -v sha256sum >/dev/null; then sha256sum "$1" | cut -d' ' -f1; else shasum -a 256 "$1" | cut -d' ' -f1; fi; }

mkdir -p "$cache" "$out/cases" "$out/hl7"
if [ ! -f "$jar" ]; then
  curl -sSL --fail -o "$jar.tmp" "$VALIDATOR_URL"
  mv "$jar.tmp" "$jar"
fi
got="$(sha256 "$jar")"
if [ "$got" != "$VALIDATOR_SHA256" ]; then
  echo "SHA-256 mismatch for $jar: got $got, want $VALIDATOR_SHA256" >&2
  exit 1
fi

# Export the cases (R4) with our own classification.
rm -f "$out"/cases/*
(cd "$root/conformance" && GOWORK=off XML_RIGOR_EXPORT="$out/cases" \
  go test -run '^TestExportXMLRigorCasesForHL7$' -count=1 .)

# The CLI stops at the first document it cannot even parse, so the validator runs as
# a local server and every document is posted to it on its own.
port="${HL7_PORT:-18391}"
java -jar "$jar" server "$port" -version "$FHIR_VERSION" -tx n/a >"$out/hl7/server.log" 2>&1 &
server_pid=$!
trap 'kill "$server_pid" 2>/dev/null || true' EXIT
for _ in $(seq 1 90); do
  curl -s -o /dev/null -X POST --data-binary '<Patient xmlns="http://hl7.org/fhir"/>' \
    -H 'Content-Type: application/fhir+xml' "http://localhost:$port/validateResource" && break
  sleep 2
done
rm -f "$out"/hl7/*.json "$out"/hl7/*.code
for f in "$out"/cases/*.xml; do
  b="$(basename "$f")"
  curl -s -o "$out/hl7/$b.json" -w '%{http_code}' -X POST --data-binary @"$f" \
    -H 'Content-Type: application/fhir+xml' -H 'Accept: application/fhir+json' \
    "http://localhost:$port/validateResource" >"$out/hl7/$b.code" || echo 000 >"$out/hl7/$b.code"
done

# Join: one row per case with our class and the HL7 messages for it.
python3 -I - "$out" <<'PY'
import json, os, sys
out = sys.argv[1]
ours = {}
with open(os.path.join(out, "cases", "index.tsv"), encoding="utf-8") as f:
    next(f)
    for line in f:
        p = line.rstrip("\n").split("\t")
        ours[p[0]] = p[1:]
hl7 = {}
for name in ours:
    try:
        code = open(os.path.join(out, "hl7", name + ".code")).read().strip()
        oo = json.load(open(os.path.join(out, "hl7", name + ".json"), encoding="utf-8"))
        hl7[name] = (code, [(i.get("severity", ""), (i.get("details") or {}).get("text", "")) for i in oo.get("issue", [])])
    except Exception as exc:
        hl7[name] = ("000", [("fatal", "no answer: %s" % exc)])
rows = ["file\tgroup\tour_class\tour_detail\thl7_class\thl7_messages"]
for name, vals in sorted(ours.items()):
    group, cls, detail = vals[0], vals[1], " ".join(vals[2:])
    code, msgs = hl7[name]
    errs = [m for s_, m in msgs if s_ in ("error", "fatal")]
    if code == "500":
        hcls = "exception"
    else:
        hcls = "error" if errs else "ok"
    text = " || ".join(errs)[:400]
    rows.append("\t".join([name, group, cls, detail, hcls, text]))
with open(os.path.join(out, "classification.tsv"), "w", encoding="utf-8") as f:
    f.write("\n".join(rows) + "\n")
print(len(rows) - 1, "cases written to", os.path.join(out, "classification.tsv"))
PY
