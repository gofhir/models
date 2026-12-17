import sys,subprocess
M=sys.argv[1]; C=M+"/conformance"
FAST=["go","test","-run","TestNarrative|Oracle","-skip","TestNarrativeCorpus|TestNarrativeScaling","-count=1","."]
T="\t"
muts=[
("P1 URI written as prefix (#94)","c.out = append(c.out, p...)\n\t\t\tc.out = append(c.out, ':')","c.out = append(c.out, a.Name.Space...)\n\t\t\tc.out = append(c.out, ':')"),
("P2 xml: prefix dropped (#95)",'return "xml"','return ""'),
("P3 default xmlns not declared (#96)","c.out = append(c.out, ` xmlns=\"`...)","c.out = append(c.out, ` data-ns=\"`...)"),
("P4 content after root ignored (#97)",'return frag, fmt.Errorf("%s has content after its root element", name)','continue'),
("P4b text after root ignored (#97)",'return frag, fmt.Errorf("%s has text outside its root element", name)','continue'),
("P5 never self-close (#102)","c.pending && c.reliable","false && c.pending && c.reliable"),
("P6 apostrophe escaped (#102)","case '>':\n\t\t\tesc = \"&gt;\"","case '>', '\\'':\n\t\t\tesc = \"&gt;\""),
("P7 literal LF in attribute",'esc = "&#xA;"','esc = "\\n"'),
("P9 xmlns not inserted JSON->XML",'c.buf.WriteString(` xmlns="` + xhtmlNamespace + `"`)','c.buf.WriteString("")'),
("P10 duplicate attr check off (both paths)",None,None),
("P11 shadowed prefix not re-resolved","s.current[list[n-1]] == uri","true"),
("P12 collapse ignores narrative",'func collapseEmptyElements(xmlBytes []byte) []byte {','func collapseEmptyElements(xmlBytes []byte) []byte {\n\tif len(xmlBytes) >= 0 {\n\t\treturn collapseOutsideNarrative(xmlBytes)\n\t}'),
("P13 XML div namespace not checked",'if start.Name.Space != xhtmlNamespace {\n\t\treturn nil, fmt.Errorf("narrative','if false {\n\t\treturn nil, fmt.Errorf("narrative'),
("N1 xmlns prefix not validated (M1)",'case !xmlValidLocalName(a.Name.Local):\n\t\t\treturn fmt.Errorf("xmlns:%s declares','case false:\n\t\t\treturn fmt.Errorf("xmlns:%s declares'),
("N2 Nl range narrowed (L1)","(r >= 0x2070 && r <= 0x218F)","(r >= 0x2070 && r <= 0x2100)"),
("N3 name validation off",'func xmlValidLocalName(name string) bool {\n','func xmlValidLocalName(name string) bool {\n\tif len(name) >= 0 {\n\t\treturn true\n\t}\n'),
("N4 Char check off",'return fmt.Errorf("character %U is not allowed in XML", r)','b = b[size:]\n\t\t\tcontinue'),
("N5 surrogate refs accepted","n >= 0xD800 && n <= 0xDFFF","false"),
]
files=[M+"/"+v+"/xml_helpers.go" for v in ("r4","r4b","r5")]
dup=[("if attrs[i].Name == attrs[j].Name {","if false {"),("if _, dup := seen[a.Name]; dup {","if false {")]
for name,old,new in muts:
    origs=[open(f).read() for f in files]
    if old is None:
        ok=all(o.count(a)==1 for o in origs for a,_ in dup)
        if not ok: print(name,"PATTERN",[[o.count(a) for a,_ in dup] for o in origs],flush=True); continue
        mutated=[o for o in origs]
        for a,b in dup: mutated=[m.replace(a,b) for m in mutated]
    else:
        cnt=[o.count(old) for o in origs]
        if cnt!=[1,1,1]: print(name,"PATTERN",cnt,flush=True); continue
        mutated=[o.replace(old,new) for o in origs]
    for f,m in zip(files,mutated): open(f,"w").write(m)
    r=subprocess.run(FAST,cwd=C,capture_output=True,text=True)
    out=r.stdout+r.stderr
    st="BUILD-FAIL" if "build failed" in out or "cannot use" in out else ("KILLED" if r.returncode else "SURVIVED-FAST")
    fails=sorted({l.split()[2] for l in r.stdout.splitlines() if l.startswith("--- FAIL")})
    if st=="SURVIVED-FAST":
        r2=subprocess.run(["go","test","-run","TestNarrativeCorpus","-count=1","."],cwd=C,capture_output=True,text=True)
        st="KILLED-CORPUS" if r2.returncode else "SURVIVED"
    for f,o in zip(files,origs): open(f,"w").write(o)
    print(f"{name}: {st} {fails[:4]}",flush=True)
