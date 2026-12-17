# 001 — Contrato de los tests

Contrato de los tests del [plan 001](001-narrativa-xhtml.md). Cada caso corre en R4, R4B y R5
(`codecs()` de `conformance/versions_test.go`). Notación: `X` es `http://www.w3.org/1999/xhtml`, `F`
es `http://hl7.org/fhir`. Los casos escritos a mano envuelven el `div` en
`<Patient xmlns="F"><text><status value="generated"/>DIV</text></Patient>` (XML) o en
`{"resourceType":"Patient","text":{"status":"generated","div":DIV}}` (JSON).

## Reglas de salida (contrato que fija la implementación)

De XML a JSON el `div` se re-serializa con estas reglas, que salen de la ronda adversarial del plan:

1. **Elemento en `X`:** sin prefijo. La raíz declara `xmlns="X"`. Un descendiente declara
   `xmlns="X"` solo si el default de salida vigente no es `X`.
2. **Elemento sin namespace:** sin prefijo, con `xmlns=""` si el default de salida vigente no está
   vacío.
3. **Elemento en otro namespace:** con prefijo, nunca por default.
4. **Atributo con namespace:** siempre con prefijo, incluido el `X` (Namespaces in XML §6.3: un
   atributo sin prefijo no tiene namespace). El namespace `xml` se escribe `xml:` y no se declara.
5. **Elección del prefijo:**
   - se usa el que el autor declaró en un alcance vigente dentro del `div`, si es el último
     ligado a esa URI y sigue vigente (si un descendiente lo tapó, no se busca uno anterior:
     se genera uno nuevo);
   - si no hay ninguno, se genera `ns1`, `ns2`…: el primero que no esté ligado en la pila de
     salida ni declarado en el mismo elemento, contando desde el último generado. El contador
     nunca retrocede, sea cual sea quien ligó el prefijo (autor o generado) y el alcance en que
     lo hizo, así que puede saltarse un número libre (X16). Es determinista y nunca reutiliza
     un prefijo ligado;
   - la declaración va en el elemento donde se necesita por primera vez y se vuelve a resolver en
     cada alcance (un descendiente puede tapar el prefijo).
6. **Declaraciones:**
   - las `xmlns:p` del autor se conservan, menos `xmlns:xml`, que se omite;
   - el `xmlns="…"` del autor se reemplaza por lo que exigen las reglas 1 y 2.
7. **Orden de los atributos de un elemento:**
   1. el default (si corresponde);
   2. las declaraciones del autor, en el orden de origen;
   3. las generadas;
   4. los atributos normales, en el orden de origen.
8. **Forma:**
   - **Elementos vacíos:** un elemento autocerrado en el origen sale `<x/>` y `<x></x>` sale
     `<x></x>`. Si el decoder no da offsets confiables (no estricto, o un `TokenReader` que no lee
     bytes), siempre sale `<x></x>`.
   - **Texto:** se escapan `&` → `&amp;`, `<` → `&lt;`, `>` → `&gt;` y CR → `&#xD;`. El resto va
     literal (LF, TAB, `'` y `"`).
   - **Atributos:** se escapan `&`, `<`, `"`, TAB → `&#x9;`, LF → `&#xA;` y CR → `&#xD;`.
   - **CDATA:** se escribe como texto escapado.
   - **Comentarios y PI:** se conservan.

De JSON a XML no hay re-serialización: si el string pasa la validación, se escribe tal cual. Lo
único que se agrega es ` xmlns="X"` justo después de `<div` cuando la raíz no tiene `xmlns`.

## A. XML → JSON (valor esperado: el string `div` exacto del JSON)

| ID | Entrada (el `div` dentro de `text`) | `div` esperado | Fuente |
| --- | --- | --- | --- |
| X1 | `<div xmlns="X" xml:lang="es"><p>hola</p></div>` | `<div xmlns="X" xml:lang="es"><p>hola</p></div>` | #94; Namespaces §3 |
| X2 | `<div xmlns="X" xmlns:xl="L"><a xl:href="#x">a</a></div>` | idéntico | #94; regla 5 |
| X3 | raíz `<Patient xmlns="F" xmlns:z="L">`, `<div xmlns="X"><a z:href="#x">a</a></div>` | `<div xmlns="X"><a xmlns:ns1="L" ns1:href="#x">a</a></div>` | R1-2; regla 5 |
| X4 | `<h:div xmlns:h="X"><h:p>x</h:p></h:div>` | `<div xmlns="X" xmlns:h="X"><p>x</p></div>` | #96; reglas 1 y 6 |
| X5 | `<div xmlns="X"><p>a<br/>b 'q' "d"⏎l</p><a href="q"></a></div>` (⏎ = LF literal) | idéntico | #102; regla 8 |
| X6 | `<div xmlns="X"><p title="a&#xA;b&#x9;c&#xD;d">e&#xD;f &amp; &lt; &gt;</p></div>` | idéntico | XML 1.0 §2.11, §3.3.3 |
| X7 | `<div xmlns="X"><p title="a⏎b">x</p></div>` | `<div xmlns="X"><p title="a&#xA;b">x</p></div>` | **Pérdida conocida**, golang/go#20614 (lo correcto sería `title="a b"`) |
| X8 | `<div xmlns="X"><p><![CDATA[<a href="q"></a> & x]]></p></div>` | `<div xmlns="X"><p>&lt;a href="q"&gt;&lt;/a&gt; &amp; x</p></div>` | regla 8 |
| X9 | `<div xmlns="X"><!-- c --><?pi data?><p>x</p></div>` | idéntico | regla 8; xml.html §2.6.1 (las PI se permiten) |
| X10 | `<div xmlns="X"><svg xmlns="urn:s"><g/></svg><p/></div>` | `<div xmlns="X"><ns1:svg xmlns:ns1="urn:s"><ns1:g/></ns1:svg><p/></div>` | reglas 3 y 5 |
| X11 | `<div xmlns="X"><p xmlns=""><b/></p><i/></div>` | idéntico | regla 2; Namespaces §6.2 |
| X12 | `<h:div xmlns:h="X"><h:p h:class="c"/></h:div>` | `<div xmlns="X" xmlns:h="X"><p h:class="c"/></div>` | regla 4 |
| X13 | `<div xmlns="X" xmlns:xml="http://www.w3.org/XML/1998/namespace" xml:lang="es">x</div>` | `<div xmlns="X" xml:lang="es">x</div>` | regla 6; Namespaces §3 |
| X14 | raíz con `xmlns:z="urn:A"`, `<div xmlns="X"><p z:t="1"><q xmlns:ns1="urn:B" z:t="2"/></p></div>` | `<div xmlns="X"><p xmlns:ns1="urn:A" ns1:t="1"><q xmlns:ns1="urn:B" xmlns:ns2="urn:A" ns2:t="2"/></p></div>` | R2-4; regla 5 |
| X15 | `<h:div xmlns:h="X" xmlns="urn:o"><h:p/><q/></h:div>` | `<div xmlns="X" xmlns:h="X"><p/><ns1:q xmlns:ns1="urn:o"/></div>` | R1-3; reglas 1, 3 y 6 |
| X16 | `<div xmlns="X"><p><a xmlns="urn:A"><b xmlns="urn:B"/></a></p><c xmlns="urn:C"/></div>` | `<div xmlns="X"><p><ns1:a xmlns:ns1="urn:A"><ns2:b xmlns:ns2="urn:B"/></ns1:a></p><ns2:c xmlns:ns2="urn:C"/></div>` | regla 5: el contador no retrocede (se salta ns1) |

**Errores de XML → JSON** (se espera `err != nil`):

| ID | Entrada | Fuente |
| --- | --- | --- |
| XE1 | `<div><p>x</p></div>`: sin `xmlns`, así que el `div` queda en el namespace `F` | R2-2; json.html §2.6.2.4 |
| XE2 | `<div xmlns="urn:o">x</div>` | R2-2 |
| XE3 | `<div xmlns="X"><?xml version="1.0"?>x</div>` y `<?XmL a?>` | R2-3; XML 1.0 §2.6 |
| XE8 | `<h:div xmlns:h="X"><h:0/></h:div>` (NCName) | Namespaces §3 |
| XE9 | `xmlns:0x="urn:a"` y `xmlns:-x="urn:a"` (el prefijo declarado tiene que ser un NCName) | Namespaces §3 |
| XE4 | `<div xmlns="X" xmlns:a="urn:A" xmlns:b="urn:A"><p a:t="1" b:t="2"/></div>` (mismo nombre expandido) | Namespaces §6.3. Agregado por la mutación P10 del paso 7 |

**Propiedad:** todo `div` que XML a JSON acepta, JSON a XML lo acepta (se comprueba en el fuzzing y
en los generados).

**Nombres:** los nombres siguen NameStartChar y NameChar de XML 1.0 §2.3 (`TestNarrativeNameProductions`):
se aceptan `é`, `〇`, `ↀ`, `a·b`, `a.b`, `_x`, `a-1` y una marca combinante que no sea la primera, como elemento y como
atributo, en los dos sentidos; se rechazan `0x`, `-x`, `.x` y una marca combinante al inicio.

**Anidamiento:** un `div` de X1 o X4 dentro de `contained` y de `Bundle.entry.resource` produce el
mismo string.

**Recurso desconocido:** un `Bundle` con `entry.resource` de tipo `NotARealResource` que contiene
`<text><div xmlns="X" xml:lang="es" xmlns:xl="L"><a xl:href="#">a</a></div></text>`:
- XML → modelo → XML queda bien formado (oráculo O2);
- el árbol del recurso es igual al de entrada (oráculo O1).

**Contrato del decoder:** con `xml.Unmarshal` / `xml.NewDecoder` directo sobre `r4.Patient` (y sus
pares en R4B y R5):
- con un lector que no es `io.ByteReader` (`iotest.OneByteReader`), X5 da lo mismo;
- con un `TokenReader` propio que reproduce tokens sin leer bytes, X5 da `<br></br>` y el resto
  igual;
- con `Strict=false`, X1, X4 y X12 dan los namespaces de la tabla (los vacíos salen `<x></x>`).

## B. JSON → XML (valor esperado: el `div` en el XML de salida, o un error)

| ID | `div` del JSON | Esperado | Fuente |
| --- | --- | --- | --- |
| J1 | `<div xmlns="X" xml:lang="es" lang="es">hola</div>` | tal cual en el XML; documento bien formado | #95 |
| J2 | `<div>x</div>` | `<div xmlns="X">x</div>` | R2-2 (compatibilidad) |
| J3 | `<div xmlns="X"><p title="a⏎b⇥c">x</p></div>` y lo mismo en la raíz (⇥ = TAB literal) | bytes tal cual (LF y TAB literales dentro del atributo) | R2-1 |
| J4 | `<div xmlns="X">x</div>⏎  ` | `<div xmlns="X">x</div>` | R3-3 (espacio exterior) |
| J5 | `<div xmlns="X"><!-- </div> --><a href="q"></a></div>` | tal cual (el `<a></a>` no se autocierra) | R1-6 |
| J6 | `<div title=">" xmlns="X"><a href="q"></a></div>` | tal cual | R3-2 |
| J7 | `<div xmlns="X"><![CDATA[<a href="q"></a>]]></div>` | tal cual | R3-2 |
| J8 | `<div⏎xmlns="X"><a href="q"></a></div>` y con CR | tal cual | R3-2 |

J5 a J8 se prueban por `MarshalResourceXML` y por `MarshalResourceXMLIndent`.

**Errores de JSON → XML:**

| ID | `div` | Fuente |
| --- | --- | --- |
| JE1 | `<div xmlns="X">x</div><evil/>` | #97 |
| JE2 | `<div xmlns="X">x</div>texto` | #97 |
| JE3 | `<h:div xmlns:h="X">x</h:div>` | R3-1 |
| JE4 | `<div xmlns="">x</div>` | R3-1 |
| JE5 | `<div xmlns="urn:o">x</div>` | R2-2 |
| JE6 | `<?xml version="1.0"?><div xmlns="X">x</div>` | R3-3 |
| JE7 | `<!DOCTYPE div><div xmlns="X">x</div>` | R3-3 |
| JE8 | BOM + `<div xmlns="X">x</div>` | R3-3 |
| JE9 | `<div xmlns="X">&nbsp;</div>`. En cambio `&#160;`, `&amp;`, `&lt;`, `&gt;`, `&quot;` y `&apos;` se aceptan | R3-3; narrative.html (sin entidades HTML) |
| JE10 | `<div xmlns="X"><?xml version="1.0"?></div>` | R2-3 |
| JE11 | `<div xmlns="X" xmlns:p="">x</div>` | Namespaces 1.0 §3 |
| JE12 | `<div xmlns="X" xmlns:a="urn:A" xmlns:b="urn:A"><p a:t="1" b:t="2"/></div>` | Namespaces §6.3 (nombre expandido único) |
| JE13 | `<div xmlns="X"><p q:t="1"/></div>` (prefijo sin declarar) | Namespaces §3 |
| JE14 | `<div xmlns="X" lang="a" lang="b">x</div>` | XML 1.0 §3.1 |
| JE15 | `<p xmlns="X">x</p>` (ya existe: raíz que no es `div`) | json.html §2.6.2.4 |
| JE16 | `<div xmlns="X">a]]>b</div>`: `]]>` literal en el texto, fuera de un CDATA. En cambio `a]]&gt;b` y `<![CDATA[a]]]]><![CDATA[>b]]>` se aceptan | XML 1.0 §2.4 |
| JE18 | `<div xmlns="X">x</div><div xmlns="X">y</div>` (segunda raíz `div`) | XML 1.0 §2.1. Agregado por la mutación P4 del paso 7 |
| JE19 | comentario con U+0001 | XML 1.0 §2.2 |
| JE20 | PI con U+0001 | XML 1.0 §2.2 |
| JE21 | `<p>&#xD800;</p>` (referencia a un sustituto) | XML 1.0 §4.1; golang/go#69503 |
| JE22 | `<p title="&#57343;">` (referencia decimal a un sustituto) | XML 1.0 §4.1 |
| JE23 | `xmlns:a="xmlns"` | Namespaces §3 |
| JE24 | `<h:0 xmlns:h="urn:h"/>` (nombre local que no es un NCName; lo halló el fuzzing) | Namespaces §3 |
| JE17 | `""` (string vacío) | json.html §2.6.2 (sin strings vacíos); narrative.html (contenido no vacío) |

**Mismo resultado por cualquier encoder (decisión del usuario, 17-11-2026: sin estado global).**
J1, J3 y J6 dan los mismos bytes del `div`:
- por `MarshalResourceXML`;
- por `xml.Marshal` del recurso concreto (`r4.Patient` y sus pares);
- por un `xml.NewEncoder` propio.

El `div` se escribe tal cual en los tres caminos.

## C. Corpus oficial (todas las versiones; falla si falta el corpus en CI, se salta en local)

- **C1. Fidelidad al origen (oráculo principal).** Para cada XML del corpus, y para cada `div`
  dentro de él (también en recursos anidados), se compara el árbol O1 del `div` de origen con el
  árbol O1 del string `div` del JSON producido. Tienen que ser iguales. Cualquier error de
  conversión es un fallo.
- **C2. Contra HL7.** Emparejamiento por nombre de archivo: `nombre(id).xml` ↔ `nombre.json`, y
  `nombre.xml` ↔ `nombre.json`. Un par que falta o es ambiguo es un fallo del test. Se comparan los
  `div` en orden de aparición, con O1. Cada diferencia se escribe en el ratchet
  `conformance/testdata/narrative_hl7/<v>.txt` (`archivo ruta-json clase`), con `-update-known`
  como el ratchet existente. La clase se calcula y no se asigna a mano:
  - `whitespace`: solo difieren nodos de texto en espacio en blanco, y lo nuestro es igual al
    origen (C1).
  - `cr-literal`: HL7 tiene LF donde el origen tiene `&#xD;` en un atributo, y lo nuestro es igual
    al origen.
  - `comment-whitespace`: solo difiere el contenido de un comentario, y el de HL7 es el de lo
    nuestro con cada tramo de espacio colapsado a un solo espacio (sin recortar los bordes); lo
    nuestro es igual al origen.
  - `source-differs`: el `div` de origen XML ya difiere del JSON de HL7 en texto que no es espacio
    en blanco, y lo nuestro es igual al origen.
  - `ours`: lo nuestro difiere del origen. **Falla siempre.**
  - **Excepciones del emparejamiento (verificadas en disco el 17-11-2026):** HL7 no publica el JSON
    de tres XML de R4: `conformance-ehrs-rle`, `ehrsrle-auditevent.profile` y
    `ehrsrle-provenance.profile`. Están en una lista explícita del test. Si uno de ellos aparece
    emparejado, o si falta un par que no está en la lista, el test falla.
  - Si HL7 y el origen tienen distinta **cantidad** de `div`, la línea es `archivo $ count-differs`
    y solo se acepta cuando C1 pasa para ese archivo.
- **C3. Forma de los elementos vacíos.** En cada `div` de origen, la secuencia de elementos y si
  cada uno es autocerrado (leída de los bytes) es igual a la del string JSON producido.
- **C4. Buena formación.** Todo XML producido por `MarshalResourceXML` desde el JSON oficial, y
  todo string `div` producido desde el XML oficial, pasan O2.
- **C5. Idempotencia.** XML → JSON₁ → XML → JSON₂: el `div` de JSON₁ es igual byte a byte al de
  JSON₂.
- Se mantienen los ratchets existentes de `known_failures`.

## D. Oráculos de los tests (se prueban con mutaciones en el paso 7)

- **O1. Árbol exacto.** Se parsea con `encoding/xml`. La salida es una secuencia de:
  - elementos por nombre expandido;
  - atributos por nombre expandido, ordenados, sin las declaraciones `xmlns`;
  - texto contiguo unido, comparado exacto;
  - comentarios y PI.
  El CDATA cuenta como texto. Es código del test, independiente de la implementación.
- **O2. Buena formación estricta.** Un chequeo propio del test que sí detecta lo que
  `encoding/xml` deja pasar:
  - atributos duplicados, por nombre calificado y por nombre expandido;
  - prefijos sin declarar;
  - mal uso de `xml` y `xmlns`;
  - `xmlns:p=""`;
  - una declaración XML fuera del inicio y un `DOCTYPE`;
  - texto o una segunda raíz fuera del elemento raíz.

  Se usa `RawToken` y una pila propia de namespaces.
- **Mutaciones mínimas de los oráculos:** O1 que ignora los atributos; O1 que colapsa el espacio
  en blanco; O2 que no detecta duplicados; O2 que no detecta prefijos sin declarar. Cada una tiene
  que hacer fallar al menos un test.

## E. Fuzzing, metamórficos y benchmark

- **`FuzzNarrativeDivJSON`.** Semillas: todos los `div` de A y B. Para un `div` arbitrario, JSON
  → XML, o falla, o produce un documento que pasa O2. Si no falla, XML → JSON produce un `div` que
  pasa O2 y cuyo árbol O1 es igual al de la entrada, salvo el namespace agregado en J2.
- **`FuzzNarrativeDivXML`.** Semillas: los `div` de A. XML → JSON, o falla, o el árbol O1 del `div`
  de salida es igual al de entrada y pasa O2.
- **Metamórficos:**
  - X4 (`<h:div xmlns:h="X"><h:p>x</h:p></h:div>`) y su par
    `<div xmlns="X" xmlns:h="X"><p>x</p></div>` dan el mismo JSON (por la regla 6, la declaración
    del autor se conserva);
  - reordenar los atributos de entrada no cambia el árbol O1;
  - el mismo `div` en R4, R4B y R5 da el mismo string.
- **`BenchmarkNarrativeCorpusXMLToJSON`:** convierte los `div` del corpus R4 y reporta tiempo y
  asignaciones. Se corre antes y después de la implementación, y se registran los dos.
