# 001 — Narrativa XHTML fiel entre XML y JSON

**Issues:** #94, #95, #96, #97, #102 · **Rama:** `fix/narrative-xhtml` · **Inicio:** 17-11-2026
**Estado:** paso 5 (tests primero)

## Problema

`Narrative.div` (tipo `xhtml`) pasa entre formatos por dos funciones generadas desde
`internal/codegen/generator/templates/xml_helpers.go.tmpl`:

- **XML → modelo** (`xmlDecodeRawXHTML`): reconstruye el `div` token a token con `encoding/xml`.
  Pierde los prefijos (escribe la URI del namespace donde iba el prefijo: #94), quita el prefijo
  de un `h:div` sin declarar el namespace por defecto (#96), y cambia la forma de los bytes:
  `<br/>` pasa a `<br></br>`, `'` a `&#39;` y el salto de línea a `&#xA;` (#102).
- **Modelo → XML** (`xmlEncodeRawXHTML`): quita el `Space` de los atributos de la raíz, así que
  `xml:lang` sale como `lang` y, si ya había un `lang`, el atributo queda duplicado: **XML mal
  formado sin error** (#95). Además `xml.Unmarshal` ignora lo que viene después de `</div>`, que
  se pierde en silencio (#97).

`xmlDecodeUnknownResource` usa el mismo `xmlDecodeRawXHTML`, así que también le aplica la
corrección.

## Revisión previa (paso 1)

**`gofhir/server`:** no tiene una implementación propia. Para XML delega en `models`
(`internal/fhirtypes/*/marshaler.go`). Su sanitizador de narrativa
(`internal/narrative/sanitize.go`) acepta `xml:lang` en la lista blanca, lo que confirma que el
caso es real. **Se descarta:** no hay nada que tomar.

**Especificación (R4, igual en R4B y R5):**
- json.html §2.6.2.1: «The XHTML `<div>` element in the Narrative datatype is represented as a
  single escaped string of XHTML … The XHTML SHALL still conform to the rules described for the
  Narrative». §2.6.2.4: «The xhtml root element needs to be a `<div>` in the xhtml namespace».
- narrative.html: el `div` solo contiene XHTML básico; `lang` SHOULD acompañar al idioma del
  recurso (y `xml:lang` es el atributo XML equivalente).
- xml.html §2.6.1: «The only other namespace that occurs in FHIR resources is the XHTML namespace».
- XML 1.0 §3.1 (WFC *Unique Att Spec*): un atributo no puede repetirse. §3.3.3: en un atributo,
  un salto de línea literal se normaliza a espacio; solo una referencia de carácter lo conserva.
  §2.11: los fines de línea se normalizan a LF.
- Namespaces in XML 1.0 §3: el prefijo `xml` está ligado a `http://www.w3.org/XML/1998/namespace`
  y no se declara.

**Referencia:** los ejemplos JSON oficiales de HL7 son la salida del publicador Java de HL7 a partir
del mismo origen que los XML. Sonda del 17-11-2026 (scratchpad, se pasa al repo en el paso 5):
XML → JSON con `models` y comparación del `div` con el JSON de HL7.

| Versión | Bytes iguales | Mismo árbol XML, bytes distintos | Árbol distinto |
| --- | --- | --- | --- |
| R4 | 222 | 867 | 2 |
| R4B | 186 | 883 | 6 |
| R5 | 189 | 1090 | 8 |

Hoy el árbol coincide salvo 16 casos, que son de la referencia o de los datos y no de `models`:
- 12 por un atributo con `&#xD;` en el origen. HL7 escribe un CR literal en el string JSON, y un
  lector XML lo normaliza a LF (XML 1.0 §2.11). `models` conserva la referencia de carácter.
  **Diferencia de la referencia.**
- 3 en R4B (`4.3.0-cibuild` frente a `4.3.0`): el XML y el JSON salieron de builds distintos.
  **Diferencia de los datos.**
- 1 en R5 (`ingredient-example-strength-repeat`): el contenido del origen difiere entre XML y JSON.
  **Diferencia de los datos.**

La diferencia de bytes se explica por la forma de reconstruir, no por el contenido. Además, el corpus
no tiene `xml:lang`, prefijos ni `xlink`, así que los defectos #94–#97 necesitan casos escritos a
mano.

**Medición del diseño:** `xml.Decoder.InputOffset()` no avanza entre un `StartElement` y el
`EndElement` de un elemento autocerrado (`<br/>`), y sí avanza en `<a></a>`. Así se conserva la
forma vacía sin acceder a los bytes de origen. También se comprobó que las declaraciones
`xmlns:p` llegan como atributos con `Space == "xmlns"`, lo que permite reconstruir el prefijo.

## Diseño

Un único serializador de un elemento XML a partir de `encoding/xml`, que reemplaza el cuerpo de
`xmlDecodeRawXHTML`:

1. **Namespaces.**
   - El namespace del elemento raíz (XHTML en el `div`, FHIR en un recurso desconocido) se escribe
     como namespace por defecto (`xmlns="…"`) en la raíz, y sus elementos van sin prefijo. Así un
     `h:div` sale como `<div xmlns="http://www.w3.org/1999/xhtml">` (#96).
   - Los atributos en el namespace `xml` se escriben `xml:…` (#94).
   - Cualquier otro namespace de un atributo o elemento se escribe con el prefijo que el autor
     declaró dentro del `div` (`xmlns:p` visto en el alcance). Si se declaró en un ancestro fuera
     del `div`, se declara en la raíz del `div`, porque el string JSON tiene que ser autónomo.
   - Las declaraciones `xmlns:p` del autor se conservan.
2. **Forma.**
   - Un elemento autocerrado en el origen sale autocerrado (detectado con `InputOffset`); un
     `<a></a>` sale igual.
   - Texto: se escapan solo `&`, `<` y `>`, y el CR como `&#xD;` para que no se normalice. Los
     saltos de línea, comillas y apóstrofos van literales.
   - Atributos: se escapan `&`, `<` y `"`, y TAB, LF y CR como referencia, porque XML los
     normaliza a espacio (§3.3.3; el código actual ya lo hace en `xmlEscapeAttr`).
   - Comentarios: se conservan, como hoy.
3. **Modelo → XML** (`xmlEncodeRawXHTML`). Se lee el string con un decoder y se reescribe con el
   mismo serializador, así que la salida queda bien formada por construcción. Además:
   - Lo que venga después del elemento raíz, salvo espacio en blanco, es error (#97).
   - Un atributo duplicado que salga de la reescritura (`xml:lang` y `lang` son atributos
     distintos y ambos se conservan) se detecta y es error en vez de emitirse (#95).
   - Lo que hoy es error se mantiene: XML mal formado y una raíz que no se llama como el elemento.

**Qué no cambia:**
- El JSON → JSON sigue intacto: el string no se toca.
- `collapseEmptyElements` sigue saltándose el `div`.
- No se valida el contenido XHTML (elementos permitidos, `head`, `script`): eso le toca a
  `validator`.

**Reglas 5 y excepciones:** no se escribe en código ningún nombre FHIR nuevo. Las constantes son
los namespaces XHTML y FHIR (ya existen) y el de XML, que fija la especificación de XML y no la de
FHIR. No requiere ADR.

**Dependencias nuevas:** ninguna.

## Fuera del alcance

- El rigor general del lector XML: namespace FHIR obligatorio, segunda raíz, DOCTYPE y caracteres
  de control (#93, #99, #100, #103). Es el incremento siguiente (frente C).
- Validar el XHTML contra las reglas de narrative.html.

## Criterio de salida

1. Cada caso de #94, #95, #96, #97 y #102 está cubierto por un test en R4, R4B y R5, con el valor
   esperado sacado de la especificación, y pasa.
2. XML → JSON contra el JSON de HL7, sobre todo el corpus oficial de las tres versiones:
   - el árbol XML del `div` es igual salvo las 16 diferencias clasificadas arriba, listadas por
     archivo en un ratchet (falla si aparece otra o si una desaparece sin registrarse);
   - el contador de ejemplos con bytes iguales a HL7 queda en un reporte generado. No es un
     criterio, porque HL7 normaliza el espacio en blanco de forma distinta según el generador.
3. Forma: en todo el corpus XML, cada elemento del `div` que en el origen es autocerrado sale
   autocerrado en el JSON, y viceversa.
4. Salida bien formada: todo `div` escrito a XML o JSON pasa un chequeo estricto que sí detecta
   atributos duplicados y prefijos sin declarar (`encoding/xml` no los detecta).
5. Ningún test de conformidad existente empeora: los ratchets de `known_failures` quedan iguales o
   mejores, y si mejoran se registra.
6. Rendimiento: un benchmark de XML → JSON sobre el corpus, antes y después (tiempo, asignaciones
   y RSS), sin regresión mayor al 10 %. Si la hay, se justifica.
7. `go vet` y `go test ./...` en verde en la raíz, en `conformance` y en los tres módulos. No hay
   `Makefile`: se usan los comandos de CI (`.github/workflows/ci.yml`).

## Tests (paso 5)

**El contrato detallado está en [001-tests.md](001-tests.md) y manda sobre esta sección.** Fija las
reglas de salida. En particular, un prefijo generado se declara en el elemento donde se necesita
por primera vez, no en la raíz del `div`.

Todos en `conformance/`, sobre `codecs()` (R4, R4B y R5).

| Test | Qué prueba | Fuente del valor esperado |
| --- | --- | --- |
| `TestNarrativeNamespacesXMLToJSON` | `xml:lang`, `xlink:href` con prefijo declarado en el `div` y en un ancestro, `h:div` con prefijo | Namespaces in XML §3, json.html §2.6.2.4 |
| `TestNarrativeAttributesJSONToXML` | `xml:lang` + `lang` en la raíz y en un hijo; atributos con prefijo propio | XML 1.0 §3.1, comparación del árbol con el de entrada |
| `TestNarrativeTrailingContent` | `</div><evil/>`, `</div>texto` → error; `</div>  ` → aceptado | json.html §2.6.2.4 (un único elemento) |
| `TestNarrativeFormPreserved` | `<br/>`, `<a></a>`, `'`, `"`, LF, CR y TAB en texto y atributos | XML 1.0 §2.11 y §3.3.3 |
| `TestNarrativeMatchesHL7` | Corpus: árbol igual a HL7 + ratchet de diferencias | JSON oficial de HL7 |
| `TestNarrativeEmptyElementForm` | Corpus: autocerrado ↔ autocerrado | Bytes del XML de origen |
| `TestNarrativeWellFormed` | Toda salida (corpus + casos) pasa el chequeo estricto | XML 1.0 §3.1, Namespaces §3 |
| **Metamórficos** | `div` con prefijo y sin prefijo → mismo JSON; reordenar atributos → mismo árbol; XML → JSON → XML → JSON es idempotente desde el primer JSON | Invariantes |
| **`FuzzNarrativeDiv`** | Un `div` arbitrario en JSON: o error, o XML bien formado cuyo árbol es igual al de entrada, y que vuelve a JSON con el mismo árbol | Invariantes |

El chequeo estricto de buena formación y el comparador de árboles son oráculos: se prueban con
mutaciones (paso 7).

La ronda adversarial 1 sumó estos tests (detalle en la tabla de la ronda):
- alcance del namespace por defecto (reglas a–e);
- prefijos declarados en un ancestro;
- entradas mal formadas de modelo → XML;
- comentarios y CDATA con `div` falsos;
- recursos desconocidos con XHTML;
- `TokenReader` propio, `Strict=false` y un lector que no es `io.ByteReader`;
- la pérdida conocida de los atributos con LF literal;
- narrativas anidadas en el inventario del corpus.

## Mutaciones previstas para los oráculos (paso 7)

En una copia del repo, cada una tiene que hacer fallar al menos un test:
1. Volver a escribir la URI en lugar del prefijo (#94).
2. Quitar el `xml:` de los atributos de la raíz (#95).
3. No declarar el namespace por defecto en un `h:div` (#96).
4. Ignorar lo que sigue a `</div>` (#97).
5. Escribir siempre `<x></x>` en vez de autocerrar (#102).
6. Escapar `'` como `&#39;` (#102).
7. Escribir un LF literal dentro de un atributo.
8. Que el comparador de árboles ignore los atributos.
9. Que el chequeo de buena formación no detecte duplicados.

## Ronda adversarial del plan

### Ronda 1 (Codex, 17-11-2026)

Todos los hallazgos se verificaron antes de resolverlos. Las sondas están en el scratchpad de la
sesión; las que importan pasan a tests en el paso 5.

| # | Sev. | Hallazgo | Verificación | Resolución |
| --- | --- | --- | --- | --- |
| 1 | Alta | La sonda emparejaba por `resourceType/id`, que se repite: R5 `ingredient-example` e `ingredient-example-strength-repeat` tienen los dos `id: example`. Además las diferencias `cibuild` en R4B son 4, no 3 | Confirmado: `grep` en `r5/json` y en el listado de diferencias | **Aceptado.** El emparejamiento se hace por nombre de archivo (`nombre(id).xml` ↔ `nombre.json`). Un par ambiguo o ausente es un error del test, no se salta. Las cifras de la revisión previa se recalculan con el test del repo, y la tabla de arriba queda como histórica |
| 2 | Alta | Desde dentro del `div` no se puede recuperar el prefijo que un ancestro declaró: `encoding/xml` reemplaza el prefijo por la URI, y su mapa de namespaces es privado | Confirmado leyendo `encoding/xml` | **Aceptado.** Prefijos declarados dentro del `div`: se conservan. Prefijos declarados fuera: se genera uno determinista (`ns1`, `ns2`…, sin chocar con los que están en uso) y se declara en la raíz del `div`. Si dos prefijos apuntan a la misma URI, cada uno se conserva donde está declarado |
| 3 | Alta | Falta un algoritmo de alcance para el namespace por defecto: `xmlns=""` dentro del `div`, un `xmlns="urn:otro"` junto a `h:div`, hijos XHTML con prefijo bajo otro default | Por lectura; Namespaces in XML §6.1–6.2 | **Aceptado.** Se definen dos pilas, una de entrada (la que resuelve `encoding/xml`) y otra de salida. Reglas: (a) un elemento en el namespace raíz se escribe sin prefijo; si el default de salida en ese alcance no es ese, se declara `xmlns="<raíz>"` en el elemento. (b) Un elemento sin namespace se escribe sin prefijo con `xmlns=""` si el default de salida no está vacío. (c) Un elemento en otro namespace va con prefijo, nunca por default. (d) Un atributo sin prefijo no tiene namespace (§6.3): un atributo en cualquier namespace, incluido el XHTML, va siempre con prefijo. (e) `xmlns:xml` con su URI correcta es legal (§3) y se omite en la salida porque el prefijo `xml` no se declara. Cada regla tiene su test |
| 4 | Alta | `encoding/xml` no normaliza a espacio un LF o TAB literal dentro de un atributo (XML 1.0 §3.3.3), y lo entrega igual que una referencia `&#xA;`. Después no hay forma de distinguirlos | Confirmado: `t="x\ny\tz"` → `"x\ny\tz"` y `t="x&#xA;y"` → `"x\ny"` | **Aceptado como defecto de otra librería (principio 10).** No se rodea. Queda como pérdida conocida con un test que la documenta: un LF literal en un atributo sale como `&#xA;` cuando debería salir como espacio. El comportamiento actual ya es este (`xmlEscapeAttr`), así que no es una regresión. El defecto ya está reportado: golang/go#20614 («encoding/xml: add whitespace normalization from spec», abierto). Se enlaza desde el test y desde el godoc |
| 5 | Alta | «Bien formado por construcción» no está fundamentado: `encoding/xml` acepta prefijos sin declarar y atributos duplicados | Por lectura de `encoding/xml` | **Aceptado.** Modelo → XML: el string JSON es un documento completo, así que se valida antes de escribir: prefijos declarados, nombres expandidos únicos por elemento (incluido `p:a` y `q:a` sobre la misma URI) y uso correcto de los prefijos reservados (`xml`, `xmlns`). Si falla, es error. XML → JSON: la salida pasa la misma validación antes de devolverse; si no la pasa, es error, no se repara. Los tests incluyen entradas mal formadas, no solo salidas correctas |
| 6 | Alta | Un comentario que conserva `</div>` engaña a `endOfDiv`, y `collapseEmptyElements` autocierra lo que sigue en la narrativa | Confirmado: `<!-- </div> --><a href="q"></a>` sale como `<a href="q"/>` | **Aceptado.** El delimitador del `div` se calcula con el lexer de `encoding/xml` (offsets del decoder) en vez de buscar substrings, así que ignora comentarios y CDATA. Tests con `</div>` y `<div` falsos en comentarios y en CDATA, con `div` anidados, verificando el XML final del recurso |
| 7 | Alta | El comparador de la sonda no es un oráculo de árbol XML: colapsa el espacio en blanco y descarta el texto que solo tiene espacios, así que no ve pérdidas en `<pre>` ni con `xml:space`. El test existente además salta los errores de conversión | Confirmado leyendo `canon.go` y `narrative_test.go:81-129` | **Aceptado.** Hay dos comparadores: uno **exacto** (texto contiguo unido y comparado byte a byte; usado en los metamórficos, el fuzzing y la ida y vuelta) y otro **contra HL7**, que también es exacto. Cada diferencia contra HL7 se clasifica con evidencia y queda en el ratchet. Se cuenta como fallo todo error de conversión. Se inventarían todas las narrativas, también las de recursos anidados (`contained`, `Bundle.entry`). Mutaciones nuevas: perder espacio en blanco y partir un CDATA |
| 8 | Media | `InputOffset` sirve solo con un decoder que lee bytes: con un `TokenReader` propio el offset no avanza, y con `Strict=false` el decoder sintetiza cierres | Confirmado: con un `TokenReader` que envuelve otro `Decoder` el offset sí avanza; con uno que no lee bytes, no | **Aceptado.** Contrato: si el `StartElement` no consumió bytes, no hay información de forma y se escribe `<x></x>` (como hoy). Se documenta en el godoc. `Strict=false` no se soporta para la narrativa: si el decoder no es estricto se mantiene el comportamiento actual, con un test. También hay tests con un lector que no es `io.ByteReader` y con espacio antes de `/>` |
| 9 | Media | La integración del helper compartido está subespecificada: el recurso desconocido tiene su propio writer, faltan tests con indentación, y CDATA y PI no tienen regla | Por lectura de `xml_helpers.go.tmpl:1027-1070` | **Aceptado.** Tests de un recurso desconocido con XHTML adentro, solo y en `contained`/`Bundle.entry`. Reglas: CDATA se escribe como texto escapado (es el mismo contenido); una PI dentro del `div` se conserva; los comentarios se conservan. Si hay salida indentada en la API se prueba; si no, se registra que no aplica |
| 10 | Media | La exención de ADR contradice la carta: una regla en prosa que se programa (el `div` raíz en el namespace XHTML, autónomo dentro del string JSON) necesita un ADR | Confirmado: NUCLEO.md §2.2 | **Aceptado.** ADR `docs/adr/NNN-narrativa-xhtml.md`: la política de serialización de la narrativa, con las secciones citadas por versión (json.html §2.6.2.4, xml.html §2.6.1, narrative.html) y los tests que la verifican. Se separa lo que es mecánica genérica de XML de lo que es decisión FHIR |

### Ronda 2 (Codex, 17-11-2026)

Cerrados según el revisor: R1-1, R1-3, R1-6, R1-7, R1-9 y R1-10. Hallazgos nuevos:

| # | Sev. | Hallazgo | Verificación | Resolución |
| --- | --- | --- | --- | --- |
| 1 | Alta | Re-serializar el string JSON al escribir XML rompe un caso que hoy funciona. Los descendientes van tal cual por `,innerxml`, y un LF literal en un atributo se lee como espacio. Si se re-serializa, sale `&#xA;` y el valor cambia | Confirmado: `xmlEncodeRawXHTML` pasa el contenido interno tal cual (`xml_helpers.go.tmpl:631`), y la sonda de R1-4 muestra que el decoder no distingue | **Aceptado, y cambia el diseño §3.** Modelo → XML **no re-serializa**: el string se valida completo y se escribe tal cual. Lo único que se agrega es `xmlns="…xhtml"` en la etiqueta raíz si falta. Así #95 desaparece de raíz, porque no se reescribe ningún atributo, y el LF literal llega intacto a un lector conforme. Test de regresión con LF y TAB literales en un atributo descendiente y en uno de la raíz |
| 2 | Alta | El contrato de la raíz no es operativo: falta cómo se rechaza `<div xmlns="urn:otro">`, cómo se trata un `div` sin namespace, y que la raíz resultante sea XHTML | Confirmado por lectura | **Aceptado.** Modelo → XML: un `div` sin namespace recibe el XHTML (compatibilidad que ya existe hoy, registrada en el ADR); un namespace explícito distinto es error. XML → JSON: el `div` tiene que estar en el namespace XHTML. Un `div` en el namespace FHIR (se olvidó el `xmlns`) o en otro es error. En los dos sentidos, con un test cada uno. La captura genérica (recurso desconocido) queda separada de la validación de la narrativa |
| 3 | Alta | En XML → JSON se valida tarde: `encoding/xml` deja un prefijo sin declarar como `Name.Space` y no se puede distinguir de una URI. Además se acepta un `<?xml …?>` interno | Confirmado leyendo `Decoder.translate` | **Aceptado en parte.** (a) Dentro del `div`: se rechaza la PI con destino `xml` (en cualquier combinación de mayúsculas; XML 1.0 §2.6), un comentario con `--` (§2.5) y un `xmlns:p=""` (Namespaces 1.0 §3). (b) Un prefijo sin declarar en el documento completo **pasa al frente C** (#93, rigor del namespace en el lector XML). Ahí se tienen los bytes completos en `UnmarshalResourceXML`, mientras que desde el callback del decoder no se ve el contexto de los ancestros. En 001 queda como pérdida conocida, con un test que la documenta. Modelo → XML: se valida el string completo, que sí tiene todos sus bytes |
| 4 | Media | Un prefijo generado (`ns1`) puede quedar tapado por un descendiente que declare `ns1` con otra URI | Riesgo, no observado | **Aceptado.** Para cada elemento y cada atributo, la URI → prefijo se resuelve contra la pila de salida vigente en ese alcance. Si el prefijo antes generado ya no apunta a esa URI, se genera otro y se declara en ese elemento. Tests con un descendiente que tapa el prefijo, con la restauración en los hermanos y con la asignación determinista |
| 5 | Media | El fallback de `Strict=false` mantiene el writer actual, que escribe URIs como prefijos | Confirmado por lectura | **Aceptado.** La serialización de namespaces y la validación se aplican siempre. Lo único que se desactiva cuando no hay offsets confiables (decoder no estricto o `TokenReader` sin bytes) es deducir la forma autocerrada, y entonces se escribe `<x></x>` |

### Ronda 3 (Codex, 17-11-2026), sin converger

Cerrados según el revisor: R2-1, R2-4, R2-5, y R2-3 en parte (es aceptable diferir los prefijos sin
declarar a #93, siempre que el plan no prometa validar el namespace de la entrada). Quedan tres
hallazgos altos. Según la regla del tope de 3 rondas, el usuario aprobó la resolución
propuesta el 17-11-2026:

| # | Sev. | Hallazgo | Resolución propuesta |
| --- | --- | --- | --- |
| 1 | Alta | Agregar `xmlns` XHTML a una raíz con prefijo (`<h:div xmlns:h=…><p/>`) cambia el namespace de los descendientes sin prefijo; no agregarlo los deja heredar el de FHIR. `<div xmlns="">` no tiene una corrección definida | Modelo → XML solo acepta una raíz **sin prefijo** `div`: sin `xmlns` (se agrega el XHTML) o con `xmlns` XHTML. Una raíz con prefijo, `xmlns=""` o cualquier otro default es **error**. Es la forma que muestra json.html §2.6.2.4 y la única que produce XML → JSON, así que la ida y vuelta no se ve afectada. Tests de cada caso |
| 2 | Alta | El detector de la **apertura** del `div` (`indexNarrativeDiv`) sigue buscando substrings: no reconoce una raíz con prefijo y corta la etiqueta en el primer `>`, aunque esté dentro de un atributo (`title=">"`). Así el regex puede reescribir dentro de un CDATA | Las dos fronteras (apertura y cierre) se calculan con el lexer de `encoding/xml` sobre los bytes finales, reconociendo el `div` por su nombre expandido, y se protege el tramo completo. Tests: `>` dentro de un atributo, CR como separador, comentarios y CDATA, por `MarshalResourceXML` y por `MarshalResourceXMLIndent` |
| 3 | Alta | Que el string sea un documento válido por sí solo no basta para incrustarlo: una declaración `<?xml …?>` inicial, un `<!DOCTYPE>`, un BOM o una entidad que depende de un DTD lo hacen ilegal dentro del recurso | Se valida como **fragmento incrustable**: se rechazan la declaración XML, las directivas (`DOCTYPE`) y el BOM. Solo se admite espacio en blanco fuera de la raíz. Solo se aceptan referencias numéricas y las 5 entidades predefinidas. Los tests verifican los rechazos y que el documento FHIR completo de salida pasa el chequeo estricto |

## Revisión adversarial de los tests

### Ronda 1 (Codex, 17-11-2026)

Fue estática: el sandbox de Codex rechazó las escrituras en la copia, así que sus resultados de
mutación son predicciones. Las mutaciones reales se corren en el paso 7.

| # | Sev. | Hallazgo | Resolución |
| --- | --- | --- | --- |
| 1 | Alta | C3 usa el mismo detector de autocierre para el origen y la salida, y nada prueba el detector | **Aceptado.** Autotest con secuencias de forma literales (`<br/>`, `<br />`, `<a></a>`, anidados, comentarios y CDATA que parecen etiquetas) |
| 2 | Alta | C4 cuenta y salta los errores de conversión: una implementación que rechace JSON válido pasaría | **Aceptado.** Todo error falla, salvo una lista explícita con su motivo, que también falla si sobra una entrada |
| 3 | Alta | C2 falla aunque la implementación sea correcta: faltan las tres excepciones de R4 y el ratchet | **Aceptado en parte.** Lista explícita de excepciones (verificada en disco). La falta del ratchet es esperada antes de implementar: se genera en el paso 6 y se revisa en el paso 8 |
| 4 | Media | El clasificador de C2 no prueba su evidencia: `count-differs` sale como `source-differs`, `cr-literal` normaliza los dos lados y las diferencias estructurales caen en `source-differs` | **Aceptado.** Clases exactas según el contrato, `cr-literal` con dirección, una clase `unclassified` que siempre falla, y tests directos del clasificador |
| 5 | Media | La protección con mutaciones es despareja y los tests de «mutantes ciegos» no reemplazan corridas reales | **Aceptado.** Se cubre en el paso 7 con mutaciones reales registradas |
| 6 | Media | O2 usa `bytes.TrimSpace`, que acepta U+00A0 fuera de la raíz | **Aceptado.** Solo el espacio en blanco XML (producción S), con fixtures de rechazo |
| 7 | Media | El fuzzing corre solo en R4 y puede ser vacío si rechaza todo | **Aceptado.** Tres versiones y una propiedad con entradas válidas por construcción, que tienen que convertirse bien |
| 8 | Media | Trabajo duplicado: C5 reconstruye el modelo, el test viejo `TestNarrativeSurvivesXMLRoundTrip` queda superado y el benchmark retiene datos | **Aceptado.** Al revisarlo apareció un hueco: el test viejo era el único que comparaba XML → XML con el origen. C5 se extiende para compararlo con O1, y recién entonces se borra el test viejo |
| 9 | Baja | Comentarios en inglés en `versions_test.go` | **Rechazado:** son anteriores a este incremento y no se reescriben aquí. Los comentarios nuevos van en español |

**Ajustes después de la ronda 1.** Al revisar las fallas de C2 aparecieron siete casos
`unclassified` en R4 y R4B. No eran fallas de los datos sino huecos del clasificador, y se
corrigieron con evidencia por archivo:
- `KDN5`: un nodo de espacio en blanco contra un nodo ausente.
- `medicationadministration`/`practitioner`: `&#xD;` en un atributo.
- `cibuild`: diferencia en el valor de un atributo `title`.
- Comentario de `KDN5` (clase nueva y con dirección `comment-whitespace`): HL7 colapsa los tramos
  de espacio dentro de los comentarios.

No se ensanchó ninguna clase para absorber una diferencia sin explicación.

### Ronda 2 (Codex, 17-11-2026)

Codex volvió a quedar sin escritura: su sandbox no escribe bajo `/Volumes/dev`. Revisión estática:
cerró R1-1, 2, 3, 6, 7 y 8, y cerró R1-4 en parte. Hallazgos nuevos, los tres aceptados y
corregidos:

| # | Sev. | Hallazgo | Resolución |
| --- | --- | --- | --- |
| 1 | Media | El chequeo de pares de C2 se saltaba en los XML sin narrativa, y el prefiltro `<div` omitía las raíces con prefijo | El emparejamiento se verifica en cada XML antes de cualquier salida temprana, y se quitó el prefiltro |
| 2 | Media | `crToLFTree` normalizaba la representación `%q` y no el valor | Normaliza el valor decodificado, con un fixture negativo de `\` seguido de `r` |
| 3 | Media | La guarda de `count-differs` no tenía test aislado | Se extrajo `countDiffers`, con `TestNarrativeCountDiffers` |

**Mutaciones de los oráculos, corridas en la sesión principal (17-11-2026).** Se hicieron sobre
una copia, con solo los tests rápidos (`-run 'Oracle|ShapeDetector|C2Classifier|CountDiffers'`),
en 8 s en total. Resultados en el scratchpad (`mutations-tests-r2.txt`):

| Mutación | Resultado | La mata |
| --- | --- | --- |
| O1 ignora los atributos | muerta | `TestNarrativeC2Classifier` (los casos de CR en atributos) |
| O1 colapsa el espacio | muerta | `TestNarrativeC2Classifier` (los casos de whitespace) |
| O1 ignora el namespace del elemento | muerta | `TestOracleO1` |
| O2 no ve duplicados por nombre expandido | muerta | `TestOracleO2` |
| O2 no ve prefijos sin declarar | muerta | `TestOracleO2` |
| El detector de forma dice siempre autocerrado | muerta | `TestNarrativeShapeDetector` |
| El clasificador dice siempre `whitespace` | muerta | `TestNarrativeC2Classifier` |
| `cr-literal` en las dos direcciones | muerta | `TestNarrativeC2Classifier` |
| `count-differs` sin C1 | muerta | `TestNarrativeCountDiffers` |

### Ronda 3 (Codex, 17-11-2026): converge

Cerró los tres hallazgos de la ronda 2 y no encontró problemas nuevos de severidad media o mayor.
La revisión de los tests queda cerrada.

**Línea base del benchmark:** [evidencia/001-bench-antes.txt](evidencia/001-bench-antes.txt).

## Implementación (paso 6)

**Primera versión (17-11-2026).** Se desvió del plan en un punto: para escribir la etiqueta raíz
del `div` tal cual, usó estado global. Era un `sync.Map` por encoder, con un placeholder con nonce
que se reemplazaba al final de `MarshalResourceXML`, y solo era exacto por esa API. **El usuario
decidió reemplazarlo** por la alternativa sin estado global: el `MarshalXML` generado de los tipos
con un hijo `xhtml` (detectado desde las StructureDefinitions) escribe el padre con `,innerxml`.
Así el `div` sale tal cual por cualquier encoder.

**Hallazgos de la primera versión, que se corrigen:**
- `TestNarrativeUnknownResourceXML` fallaba por el oráculo O1, que contaba el espacio en blanco del
  prólogo.
- El harness de fuzz no se protegía del UTF-8 inválido, que `json.Marshal` cambia por U+FFFD.
- Faltaba rechazar un `]]>` literal en el texto (XML 1.0 §2.4). Pasa al contrato como JE16.
- `div: ""` se perdía en silencio; ahora es error (JE17, encontrado por el fuzzing).

**Segunda versión (17-11-2026).** Sin estado global: `hasXHTML` en
`internal/codegen/generator/template_loader.go`, a partir del código de tipo `xhtml` de las
StructureDefinitions. Solo `Narrative` cambia en R4, R4B y R5. Resultados:
- tests de narrativa y oráculos en verde;
- fuzzing de 60 s por fuzzer, sin crashers nuevos;
- ratchets `known_failures` sin cambios;
- benchmark +3 % en tiempo y bytes ([evidencia/001-bench-despues.txt](evidencia/001-bench-despues.txt)).

## Validación (paso 7)

**Mutaciones del código de producción (17-11-2026):** 14 mutaciones, la misma en las tres
versiones. Script y resultados en [evidencia/001-mutaciones-produccion.txt](evidencia/001-mutaciones-produccion.txt).
Murieron 11. Las tres que sobrevivieron:
- **P8 (`]]>`):** mutante equivalente. `encoding/xml` ya rechaza `]]>` fuera de un CDATA, así que
  el chequeo propio era código muerto y se elimina.
- **P4 (contenido después de la raíz):** un hueco de los tests. JE1 lo atrapaba otra
  verificación, y faltaba una segunda raíz `div`. Se agregó JE18.
- **P10 (atributos duplicados al leer XML):** un hueco de los tests. Se agregó XE4.

**Segunda corrida** ([evidencia/001-mutaciones-produccion.txt](evidencia/001-mutaciones-produccion.txt)
y la sonda del scratchpad):
- **P10:** ahora la mata `TestNarrativeXMLToJSONErrors` (XE4).
- **P4:** sigue viva, pero se comprobó que es **equivalente**. Si se saltea el chequeo `rootDone`,
  la segunda raíz no entra en la pila, así que su texto falla con «text outside its root element»
  y, si está vacía, su etiqueta de cierre falla con «end tag without a start tag». JE18 queda
  rechazado de todas formas. El chequeo se mantiene porque da un mensaje más claro.
- **P8:** el código se eliminó; en la línea queda solo el comentario.

Total: 12 muertas, 1 equivalente y 1 eliminada por ser código muerto.

## Code review (paso 8)

Codex llegó a su límite de uso hasta el 19-11-2026, así que, según la regla del usuario, las
rondas las hace un agente Opus autónomo. Ese agente sí puede ejecutar en una copia.

### Ronda 1 (Opus, 17-11-2026)

Todos los hallazgos se confirmaron con sondas, y las sondas clave se volvieron a correr en la sesión
principal.

| # | Sev. | Hallazgo | Resolución |
| --- | --- | --- | --- |
| 1 | Alta | La captura de namespaces era cúbica: con 4000 prefijos declarados en la raíz y usados dentro del `div`, 141 KB tardaban 16,9 s. Los duplicados eran O(n²): 80k atributos, 11,7 s | Ahora usa `xmlScope` con mapas y deshacer por alcance, y mapas para los duplicados desde 16 atributos. `TestNarrativeScaling`: 0,34 s en total |
| 2 | Alta | La ida y vuelta XML de `UnknownResource` inventaba un `xmlns:_` que se duplicaba en la segunda pasada y fallaba en la tercera | La raíz se separa con `RawToken` y los atributos conservan su nombre. Test de 3 pasadas |
| 3 | Media | Se aceptaban caracteres que no son Char en comentarios y PI, y referencias a surrogates, y se escribía XML mal formado | Se rechazan desde los bytes (JE19–JE23, XE5–XE7). Una referencia a surrogate leída desde XML es una pérdida conocida: golang/go#69503, ya reportado |
| 4 | Media | El oráculo O2 no detectaba esos caracteres | O2 verifica la producción Char |
| 5 | Baja | Un prefijo ligado a la URI `xmlns` se convertía en una declaración | Se rechaza |
| 6 | Baja | El regex reescribía comentarios fuera de la narrativa | Ahora salta léxicamente los comentarios, el CDATA y las PI |
| 7 | Baja | El parámetro `narrative bool` no se usaba | Eliminado |
| 8 | Baja | El idioma de los comentarios era mixto | **Decisión del usuario:** comentarios en inglés en `models` (excepción a NUCLEO §3, registrada en el `CLAUDE.md` del repo) |

### Ronda 2 (Opus, 17-11-2026)

Los 7 hallazgos de la ronda 1 quedaron cerrados y verificados con sondas. Nuevos:

| # | Sev. | Hallazgo | Resolución |
| --- | --- | --- | --- |
| F1 | Alta | Cuadrático: `unbindTo` bajaba `nextGen` y `freePrefix` volvía a recorrer ns1…nsN en cada hermano (542 KB, 2,5 s) | No se baja `nextGen` (27 ms medido por el revisor). Caso agregado a `TestNarrativeScaling` |
| F2 | Media | Cuadrático: `prefixFor` recorría las entradas tapadas (462 KB, 634 ms) | Solo se mira el tope de `byURI[uri]` (20 ms). Caso agregado a `TestNarrativeScaling` |
| F3 | Baja | El atajo `bytes.Contains("<div")` no protegía un `div` con prefijo dentro de un recurso desconocido | Corregido, con su test |
| F4 | Baja | Comentarios en español | Ya resuelto: el revisor trabajó sobre una copia anterior a la traducción |

Las correcciones de la ronda 2 también agregaron validar los nombres (`xmlValidLocalName`; XE8 y
JE24), porque el fuzzing encontró que `<h:0/>` se aceptaba.

### Ronda 3 (Opus, 17-11-2026): sin converger

Cerró F1, F2 y F3 (lineal y estable; además, F3 se probó con una mutación). Quedan:
- **M1 (media):** de XML a JSON no se valida el prefijo de `xmlns:0x`, y se produce un JSON que
  después no se puede leer.
- **L1 (baja, regresión):** `xmlValidLocalName` rechaza nombres válidos de la categoría Nl (`〇`,
  `ↀ`).
- **L2 (baja):** la regla 5 del contrato describe mal el contador de prefijos.

**Decisión del usuario (17-11-2026):** aplicar las tres correcciones y cerrar con verificación
propia (tests, sondas y mutaciones), sin una cuarta ronda. Se agrega una propiedad metamórfica
general: todo `div` que XML → JSON acepta tiene que aceptarlo también JSON → XML.

## Cierre (paso 9): verificación propia (17-11-2026)

- **Mutaciones finales:** 18 sobre el código ya corregido. Detectadas 17; P4 es equivalente.
  Evidencia en [evidencia/001-mutaciones-final.txt](evidencia/001-mutaciones-final.txt).
- **CI:**
  - build, vet y `go test -race` en root/internal, cmd/generator y los tres módulos: en verde;
  - gofmt limpio;
  - conformidad completa: 171 s y 671 MB de RSS. Solo fallan los 2 tests de alias, que con Go
    1.26 (la versión del CI) pasan;
  - deriva: regenerar con Go 1.26 no cambia ningún archivo. El reordenamiento de
    `fhirpath_model.go` venía de Go 1.27.2.
- **Benchmark de lectura (XML → JSON)**, intercalado con HEAD, 5 corridas, mismas condiciones:
  tiempo −2 % (ruido), memoria +3,6 %, asignaciones +0,02 %.
- **Benchmark de escritura (JSON → XML):** es nuevo (`BenchmarkNarrativeCorpusJSONToXML`), porque
  ese camino no tenía medición. Encontró una **regresión**: tiempo +34 %, memoria +25 %,
  asignaciones ×2,9. Causa medida con pprof: `collapseEmptyElements` volvía a tokenizar el
  documento completo con `encoding/xml` (80 % de las asignaciones). Se corrige con un lexer propio
  sin asignaciones. El finder con decoder queda como referencia de test, con un fuzz diferencial.

El benchmark de tiempo de esta versión no se puede comparar, porque la máquina tenía una carga
promedio de ~25. Se vuelve a medir al cerrar. La memoria y las asignaciones no cambian.

**Fuera del incremento, pendiente de reportar:**
- `TestDecodeErrorsDoNotMentionTheAlias` y `TestFHIRFieldsNamedAliasAreUntouched` fallan en HEAD
  limpio con Go 1.27.2, porque cambió el texto del error de `encoding/json`
  (`Organization.alias.0`). En Go 1.26, la versión de `go.mod`, no se verificó.
- Regenerar produce un reordenamiento grande en `*/fhirpath_model.go`, sin relación con este
  incremento. Se revirtió.

## Cierre (paso 9): verificación final (16-12-2026)

Se corrió con `GOTOOLCHAIN=go1.26.0`, la versión del CI.
- **Suite del CI:** pasan `go mod verify`, el build, vet y `go test -race` de `internal`, de `cmd/generator` y de los módulos r4, r4b y r5, y la conformidad completa.
  - La comprobación de deriva se corrió en una copia: se regeneraron r4, r4b y r5, `TestSummaryFlags` pasa, los tipos enumerados son 200 o más y no hay diferencias con el árbol.
  - Los tests de alias pasan con Go 1.26: lo que fallaba era Go 1.27.2.
- **Lint (golangci-lint 2.15 local, 2.11.4 en el CI):**
  - Hubo un `errcheck` en el código nuevo: el `filepath.Glob` sin revisar en `*/xml_collapse_internal_test.go`. Se corrigió, y ahora r4, r4b y r5 dan 0 issues.
  - En `internal/codegen/analyzer` quedan 6 `goconst`, que también aparecen en HEAD con el mismo linter. Vienen de antes del incremento y de la versión 2.15, así que quedan fuera.
- **Benchmark final:** [evidencia/001-bench-final.txt](evidencia/001-bench-final.txt), 5 rondas intercaladas con HEAD y la máquina cargada (load 13 a 18).
  - Escritura JSON → XML: 4,5 veces más rápida, 31 % menos memoria y 56 % menos asignaciones.
  - Lectura XML → JSON: el tiempo cambia +2,6 %, dentro del ruido; la memoria +4,8 % y las asignaciones +0,02 %.
- **Mutaciones:** [evidencia/001-mutaciones-final.txt](evidencia/001-mutaciones-final.txt). Solo sobrevive P4, que es equivalente.
- El ADR 001 pasó a «Aceptado».

## Registro

- Paso 1 (17-11-2026): revisión previa hecha (arriba).
- Paso 3, ronda 1 (17-11-2026): 10 hallazgos, todos aceptados (tabla arriba).
- Paso 3, ronda 2 (17-11-2026): 6 hallazgos de la ronda 1 cerrados y 5 nuevos, aceptados (R2-3 en
  parte). R2-1 cambia el diseño: de modelo a XML el `div` se valida y se copia tal cual, sin
  re-serializarlo.
- Paso 3, ronda 3 (17-11-2026): sin converger, con 3 hallazgos altos. No se abrió una cuarta ronda
  (tope de 3).
- Paso 4 (17-11-2026): el usuario aprobó el plan con las resoluciones de la ronda 3.
- Paso 9 (16-12-2026): verificación final en verde (arriba), ADR aceptado. El incremento queda cerrado; falta el commit `feat:`, cuando el usuario lo pida.
