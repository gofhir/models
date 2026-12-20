# 002 — Contrato de los tests

Contrato de los tests del [plan 002](002-rigor-lector-xml.md). Manda sobre la sección «Tests y
datos» del plan donde la precisa; no la contradice. Cada caso corre en R4, R4B y R5. Notación: `F`
es `http://hl7.org/fhir`, `X` es `http://www.w3.org/1999/xhtml`, `XSI` es
`http://www.w3.org/2001/XMLSchema-instance`, `XML` es `http://www.w3.org/XML/1998/namespace`.

## 1. Archivos y compilación durante el paso 5

Los tests se escriben antes que el código, así que los que usan la API nueva no compilan hasta el
paso 6. Para no romper el resto de `conformance` mientras tanto:

- Los archivos que usan la API nueva llevan `//go:build xmlrigor`. El paso 6 quita la etiqueta.
- El oráculo independiente (lectura de las StructureDefinitions crudas, árbol XML genérico,
  mutador y resolvedor) va en archivos **sin** etiqueta, con sus propios tests: no depende de la
  API nueva y se puede verificar y mutar ya.
- `versions_test.go` no cambia en el paso 5. El adaptador nuevo va en un archivo etiquetado
  (`xml_rigor_codecs_test.go`).

## 2. Adaptador por versión

Los tipos de cada paquete son distintos (`r4.XMLIssue`, `r4b.XMLIssue`…). El adaptador los
convierte a un tipo local:

```go
type xmlIssue struct {
    Kind     string // "UnknownElement", "UnknownAttribute", "DuplicateElement",
                    // "OutOfOrderElement", "ProcessingInstruction", "UnwrappedResource"
    Location string
    Offset   int64
    Line     int
    Column   int
}
```

La conversión de `Kind` usa las constantes exportadas de cada paquete (no los números). El
adaptador expone por versión: `unmarshalXMLReport`, `errXMLTooNested`, `errJSONTooNested`.

## 3. Cómo se reconoce cada error

Un test negativo exige `err != nil` **y** que el mensaje contenga la marca de su regla. Cada
negativo tiene un positivo gemelo que solo difiere en lo que la regla mira y que no da error. Así un
error por otra causa no pasa el test.

| Regla | Marca en el mensaje (sin distinguir mayúsculas) |
|---|---|
| E1 | `FHIR namespace` |
| E2 | `XMLSchema-instance` |
| E3 | `directive` |
| E4 | `outside the root element` |
| E5 | `unexpected text` |
| E6 | `exactly one resource` |
| E7 | `UTF-8` |
| E8 | `errors.Is(err, errXMLTooNested)`, `!errors.Is(err, errJSONTooNested)` y el mensaje contiene `XML` |
| Escritura, carácter inválido | `not allowed in XML` |
| Escritura, `Type` de `UnknownResource` | `does not match` (distinto de la raíz) y `invalid` (nombre XML inválido) |

`UnmarshalResourceXML` y `UnmarshalResourceXMLReport` dan el mismo error en todo caso (mismo
`err.Error()`); el informe además devuelve el recurso `nil`.

## 4. Hallazgos: valores esperados

Los valores esperados se calculan a mano desde la especificación y el texto de entrada, nunca
corriendo el código.

- **Orden de la lista:** por `Offset` creciente. Con el mismo `Offset`, por `Kind` en el orden de
  la enumeración (`UnknownElement` < `UnknownAttribute` < `DuplicateElement` < `OutOfOrderElement`
  < `ProcessingInstruction` < `UnwrappedResource`); con el mismo `Kind`, en el orden de origen.
  Los tests comparan la lista entera, no un conjunto.
- **`Offset`** de un elemento o de un atributo: índice del byte siguiente al `>` de la etiqueta de
  inicio del elemento (en `<a/>`, después de `/>`). De una PI: el byte siguiente a su `?>`. El test
  lo calcula buscando la etiqueta en el texto de entrada.
- **`Line` y `Column`** se derivan del `Offset` (semántica de `Decoder.InputPos`): `Line` = 1 + la
  cantidad de `\n` antes de `Offset`; `Column` = `Offset` − (índice del último `\n` antes de
  `Offset` + 1) + 1, en bytes. Hay casos multilínea, con CRLF y con caracteres de varios bytes.
- **`Location`:** gramática v1 del plan. La raíz va sin índice (`/Patient`); todo otro segmento
  lleva índice (`/Patient/name[1]/family[0]`, `/Bundle/entry[0]/resource[0]/Patient[0]`). El
  segmento de un elemento fuera de `F` es `{uri}local`, donde `uri` es el `Name.Space` que da Go
  (un prefijo de atributo sin declarar queda tal cual: `@{q}value`). `xml:lang` es
  `@{http://www.w3.org/XML/1998/namespace}lang`.
- **Un elemento con dos hallazgos** (en `a,b,a` el segundo `a` es duplicado y fuera de orden) da los
  dos, en el orden de la enumeración.
- **Lo que no genera hallazgos:** los descendientes de un elemento desconocido (salvo sus PI, que se
  informan con la ruta del elemento que las contiene), el contenido XHTML, el contenido de un
  `UnknownResource` (ni sus PI), las declaraciones `xmlns`, los comentarios y la declaración
  `<?xml?>`.
- **Un desconocido** no mueve la marca de agua del orden, pero cuenta para el índice de su propio
  nombre.

## 5. Casos escritos a mano (`xml_reader_rigor_test.go`, etiquetado)

Cada caso cita en un comentario la sección de la especificación (R4 y R4B `xml.html` §2.6.1 y
§2.6.1.1; R5 §2.1.6.3 y §2.1.6.3.4; XML 1.0; Namespaces in XML). Lista mínima, además de la del
plan:

- **E1:** hijo sin namespace (`xmlns=""`); hijo en otro namespace; desconocido en otro namespace;
  descendiente en otro namespace de un desconocido; recurso envuelto en otro namespace; hijo de un
  primitivo en otro namespace; prefijo de elemento sin declarar; `f:Patient` con `xmlns:f="F"`
  aceptado (positivo); `div` en `X` aceptado; `div` en `F` dentro de `text` (error de la narrativa
  del 001, se fija el comportamiento); contenido de `UnknownResource` en otro namespace.
- **E2:** `xmlns:xsi` declarado en la raíz, en un hijo y en un desconocido; `xsi:type` con el
  prefijo ligado a `XSI`; el texto `xsi:type` dentro de un valor es positivo.
- **E3:** DOCTYPE antes de la raíz; `<!DOCTYPE` dentro de un desconocido y de un `UnknownResource`
  (el decoder lo da como `Directive`).
- **E4:** texto, CDATA, segunda raíz antes y después; comentarios, PI y espacio en blanco antes y
  después son positivos (las PI se informan en `/`).
- **E5:** texto en recurso, complejo, backbone y primitivo; NBSP solo; CDATA solo en primitivo;
  espacio, TAB, CR y LF son positivos.
- **E6:** `contained`, `entry.resource`, `entry.response.outcome`, `parameter.resource` y, en R5,
  `Bundle.issues`: vacío, dos recursos, sin envoltorio + envuelto en los dos órdenes; uno solo
  envuelto es positivo; sin envoltorio solo es positivo con hallazgo `UnwrappedResource`.
- **E7:** `encoding="ISO-8859-1"` y `encoding="UTF-16"` con cuerpo ASCII; `encoding="utf-8"` es
  positivo.
- **E8:** anidamiento por encima del límite; los dos `errors.Is` del §3.
- **Hallazgos (C):** cada clase en recurso, tipo de dato, backbone, primitivo (`extension` es el
  único hijo conocido), `contained` y `Bundle.entry`; `3,1,2`; `a,b,a`; dos variantes de
  `deceased[x]` (las dos quedan en el recurso, con su metadata); `extension` después de los propios
  (fuera de orden por el rango heredado); `xml:id`, `xml:lang`, `p:value` con `p` ligado,
  `q:value` sin ligar: informados y sin llenar el campo; `value` sin namespace junto a `p:value`.
- **Resultado igual al de hoy:** para cada caso positivo con hallazgos, el JSON del recurso de
  `UnmarshalResourceXMLReport` es igual al de `UnmarshalResourceXML`, y el esperado está escrito a
  mano.
- **Pérdidas conocidas** (`TestXMLKnownLoss…`): atributos duplicados (golang/go#68295), declaración
  tardía (#65691) y mal formada (#68460), PI reservada (#68499), `xmlns:xml` a otra URI (#68296).
  Cada uno fija el comportamiento actual con las dos funciones de lectura y enlaza el issue.
- **`xml.Unmarshal` directo** sobre un tipo: con namespace es positivo; sin namespace en un hijo es
  error E1. Se revisan los cuatro usos actuales (`strictness_test.go` ×3,
  `backbone_extension_test.go`) y se ajustan a la nueva regla si leen fragmentos sin namespace.
- **Escritura (B):** cada clase de carácter inválido (C0 salvo TAB/LF/CR, U+FFFE, U+FFFF, UTF-8
  inválido) en `value` de un primitivo simple, en un elemento de un arreglo de primitivos, en `id`
  de primitivo, complejo y backbone, y en `url` de `Extension`; TAB, LF y CR vuelven iguales; con
  `MarshalResourceXML`, con la versión indentada y con `xml.Marshal` directo. `UnknownResource.RawXML`:
  dos raíces, texto o CDATA antes y después, raíz con prefijo (sale en `F` por defecto), `Type`
  distinto de la raíz, `Type` inválido.

## 6. Oráculo independiente y metamórficos (sin etiqueta el oráculo)

- **Lectura:** solo `specs/{r4,r4b,r5}/profiles-types.json` y `profiles-resources.json` con
  `encoding/json` a mapas genéricos, y el XML con `encoding/xml` como árbol genérico. No importa
  los paquetes generados.
- **Resolvedor:** el del plan (snapshot con lo heredado, `contentReference`, `[x]` con rango
  compartido, `xhtml` antes de primitivos, primitivos solo con `extension`, atributos por
  `representation: xmlAttr`, `Resource` como envoltorio).
- **Tests propios del oráculo** (sin etiqueta): sobre casos fijos, el resolvedor da los hijos, los
  rangos y los atributos que se leen en la especificación (por ejemplo `Patient.deceased[x]`
  comparte rango, `Bundle.entry.resource` es envoltorio, `Extension.url` es atributo,
  `Narrative.div` es XHTML, `Questionnaire.item.item` sale de `contentReference`); el mutador
  produce la ruta y el `Offset` esperados en un caso a mano.
- **Metamórficos** (etiquetado): por ejemplo del corpus, con semilla fija, una mutación de cada
  clase del plan; el resultado esperado (error con su marca, o hallazgo con clase, `Location` y
  `Offset`) lo calcula el mutador. Antes de fijar el tamaño se mide el tiempo con una muestra y se
  registra.
- **Mutaciones del oráculo** (paso 5, en una copia): el resolvedor sin lo heredado, sin
  `contentReference`, con rangos distintos por variante, con `div` como primitivo, con un índice
  de ruta corrido, y el mutador con el `Offset` corrido. Cada una tiene que hacer fallar un test
  propio del oráculo.

## 7. Corpus y fuzz (etiquetados)

- **Corpus:** el mismo inventario que `roundtrip_test.go`. `UnmarshalResourceXMLReport` sin error
  ni hallazgos, y JSON igual al de `UnmarshalResourceXML`. Además, sin etiqueta, una medición de
  elementos FHIR vacíos y `value=""` fuera de los envoltorios (plan, «Fuera del alcance»), escrita
  en un reporte, sin fallar.
- **`FuzzUnmarshalResourceXMLReport`:** las invariantes del plan, con semillas de los casos a mano.

## 8. Precisiones del paso 5 (18-12-2026)

Dudas que dejó la escritura de los tests, resueltas con el plan y la especificación:

1. **Forma sin envoltorio:** se lee solo donde hoy se acepta (plan, E6: «donde hoy se acepta»):
   los backbones con un campo `Resource` cuyo generador emite la rama de compatibilidad
   (`Bundle.entry`, `entry.response`, `Parameters.parameter`). En `contained` y en R5
   `Bundle.issues` un recurso sin envoltorio es un elemento desconocido.
2. **Ubicación de un recurso sin envoltorio:** `/Bundle/entry[0]/Basic[0]` (gramática v1).
3. **`Type` de `UnknownResource` inválido y además distinto de la raíz:** se revisa primero la
   validez; el mensaje dice `invalid`.
4. **E5 dentro de un desconocido saltado y de un `UnknownResource`:** es error (plan, D: el
   consumo con chequeo revisa E1, E2, E3 y E5; C: el contenido de un `UnknownResource` cumple E5).
5. **`<?xml?>` dentro de un elemento:** nunca se informa como PI (plan, E4).
6. **PI dentro de un primitivo:** se informa con la ruta del primitivo.
7. **Envoltorio singleton repetido** (`resource` dos veces en una `entry`): `DuplicateElement`,
   gana el último; no es E6.
8. **Marca de E1 en la narrativa:** un `div` en `F` da el error del 001 («must be in the … XHTML
   namespace»), no la marca `FHIR namespace`.
9. **Mensaje de E5 en un primitivo:** conserva además la frase `value attribute` que ya fija
   `strictness_test.go`.
10. **Tamaño de los metamórficos:** paso 5 de muestreo del corpus, unas 10 900 mutaciones y
    22 000 lecturas (medido: 1,6–2,0 ms por mutación del oráculo, ~1 ms por lectura); las 36 000
    del plan no caben en 60 s. La medición está en un comentario del test.
11. **Medición de vacíos (plan, «Fuera del alcance»):** 0 elementos FHIR vacíos y 0 `value=""`
    fuera de los envoltorios en los tres corpus. No hace falta un issue aparte.

Mutaciones del oráculo (paso 5, en una copia): las seis del §6 mueren (sin lo heredado, sin
`contentReference`, rangos distintos por variante, `div` como primitivo, índice de ruta corrido,
`Offset` corrido).

## 9. Revisión adversarial de los tests

### Ronda 1 (Codex, 18-12-2026): REQUEST_CHANGES

Ocho hallazgos, todos aceptados (1, 2, 6 y 8 verificados en el código; el resto, ausencias que se
ven en los archivos):

| # | Sev. | Hallazgo | Resolución |
|---|---|---|---|
| 1 | alta | El gemelo positivo `<zz> </zz>` espera cero hallazgos y el mismo XML espera `UnknownElement` en otro caso; el helper exige la cuenta exacta | Los gemelos llevan sus hallazgos esperados; se quita el caso redundante |
| 2 | alta | Sin `json` esperado no se verifica el recurso; los metamórficos y el fuzz solo miran hallazgos | JSON a mano en todo positivo con hallazgos; los metamórficos comparan el recurso; el fuzz compara el JSON de las dos funciones |
| 3 | media | `xml.Unmarshal` directo solo se prueba con E1 | Pares para E2, E3 dentro de un elemento, E5 y E6, también sobre un tipo de dato y un backbone |
| 4 | media | E4 sin CDATA vacío ni de solo espacio, ni NBSP fuera de la raíz | Casos de lectura y de `RawXML` |
| 5 | media | E2 solo con el prefijo `xsi` | Prefijos arbitrarios, también en desconocidos y en `UnknownResource` |
| 6 | media | `contained` y R5 `Bundle.issues` sin casos de recurso sin envoltorio (§8.1) | Casos a mano: `UnknownElement`, solo y junto a uno envuelto |
| 7 | media | `RawXML` sin caracteres inválidos | Las clases de Char y UTF-8 inválido en atributos y texto crudos, por los tres caminos de escritura |
| 8 | media | La medición de vacíos excluye envoltorios por nombre local (`ClaimResponse.outcome` es `code`) | Se resuelve por contexto con el oráculo, con un self-test de la colisión, y se repite la medición |

Después de la ronda 1, el subagente dejó una duda: `encoding/xml` entrega `<![CDATA[ ]]>` como el
mismo `CharData` que un espacio, y `<![CDATA[]]>` como `CharData` vacío (sonda del 18-12-2026).
Fuera de la raíz son XML mal formado (XML 1.0 §2.1, `Misc` no admite CDATA), y se agregan a las
pérdidas conocidas de `encoding/xml` (golang/go#68293, decisión del usuario del 17-12-2026): el CDATA
vacío o de solo espacio, fuera de la raíz y dentro de un elemento, se acepta, con un test que fija
el comportamiento. El CDATA con otro contenido sigue siendo E4 o E5.

### Ronda 2 (Codex, 18-12-2026): APPROVE

Los ocho arreglos están y bastan; no hay hallazgos nuevos de severidad media o mayor. Codex corrió
los tests sin etiqueta (pasan) y revisó los etiquetados de forma estática. La revisión de los tests
queda cerrada.
