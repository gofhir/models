import sys,subprocess,os
M=sys.argv[1]; C=M+"/conformance"
FAST="TestNarrative(XMLToJSON|JSONToXML|AnyEncoder|DecoderContract|UnknownResource|Metamorphic|Generated)"
muts=[
("P1 URI written as prefix (#94)",'if p := c.attrPrefix[i]; p != "" {\n\t\t\tc.out = append(c.out, p...)','if p := c.attrPrefix[i]; p != "" {\n\t\t\tc.out = append(c.out, a.Name.Space...)'),
("P2 xml: prefix dropped (#95)",'if uri == xmlNamespaceURI {\n\t\treturn "xml"','if uri == xmlNamespaceURI {\n\t\treturn ""'),
("P3 default xmlns not declared (#96)",'c.out = append(c.out, ` xmlns="`...)\n\t\tc.out = xmlAppendAttr(c.out, newDefault)','c.out = append(c.out, ` data-ns="`...)\n\t\tc.out = xmlAppendAttr(c.out, newDefault)'),
("P4 content after root ignored (#97)",'return frag, fmt.Errorf("%s has content after its root element", name)','continue'),
("P4b text after root ignored (#97)",'return frag, fmt.Errorf("%s has text outside its root element", name)','continue'),
("P5 never self-close (#102)",'if c.pending && c.reliable && c.d.InputOffset() == c.pendingOffset {','if false && c.pending && c.reliable && c.d.InputOffset() == c.pendingOffset {'),
("P6 apostrophe escaped (#102)","case '>':\n\t\t\tesc = \"&gt;\"\n\t\tcase '\\r':","case '>', '\\'':\n\t\t\tesc = \"&gt;\"\n\t\tcase '\\r':"),
("P7 literal LF in attribute",'esc = "&#xA;"','esc = "\\n"'),
("P8 ]]> check disabled",'strings.Contains(src, "]]>")','strings.Contains(src, "]]>]]>]]>")'),
("P9 xmlns not inserted JSON->XML",'c.buf.WriteString(` xmlns="` + xhtmlNamespace + `"`)','c.buf.WriteString("")'),
("P10 duplicate attr check off",'if attrs[i].Name == attrs[j].Name {','if false {'),
("P11 shadowed prefix not re-resolved",'hidden = true\n\t\t\t\tbreak','hidden = false\n\t\t\t\tbreak'),
("P12 collapse ignores narrative",'func collapseEmptyElements(xmlBytes []byte) []byte {','func collapseEmptyElements(xmlBytes []byte) []byte {\n\tif len(xmlBytes) >= 0 {\n\t\treturn collapseOutsideNarrative(xmlBytes)\n\t}'),
("P13 XML div namespace not checked",'if start.Name.Space != xhtmlNamespace {\n\t\treturn nil, fmt.Errorf("narrative','if false {\n\t\treturn nil, fmt.Errorf("narrative'),
]
files=[M+"/"+v+"/xml_helpers.go" for v in ("r4","r4b","r5")]
for name,old,new in muts:
    origs=[open(f).read() for f in files]
    cnt=[o.count(old) for o in origs]
    if cnt!=[1,1,1]: print(name,"PATTERN",cnt,flush=True); continue
    for f,o in zip(files,origs): open(f,"w").write(o.replace(old,new))
    r=subprocess.run(["go","test","-run",FAST,"-count=1","."],cwd=C,capture_output=True,text=True)
    st="BUILD-FAIL" if "build failed" in r.stdout+r.stderr else ("KILLED" if r.returncode else "SURVIVED-FAST")
    fails=sorted({l.strip().split()[2] for l in r.stdout.splitlines() if l.startswith("--- FAIL")})
    if st=="SURVIVED-FAST":
        r2=subprocess.run(["go","test","-run","TestNarrativeCorpus|TestXML|TestUnknown","-count=1","."],cwd=C,capture_output=True,text=True)
        st="KILLED-CORPUS" if r2.returncode else "SURVIVED"
        fails=sorted({l.strip().split()[2] for l in r2.stdout.splitlines() if l.strip().startswith("--- FAIL")})[:4]
    for f,o in zip(files,origs): open(f,"w").write(o)
    print(f"{name}: {st} {fails[:5]}",flush=True)
