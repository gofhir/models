# ADR 002: Rigor del lector XML

**Estado:** Aceptado (19-12-2026) · **Fecha:** 17-12-2026 · **Plan:** [docs/plans/002-rigor-lector-xml.md](../plans/002-rigor-lector-xml.md)
· **Contrato de los tests:** [docs/plans/002-tests.md](../plans/002-tests.md) · **Issues:** #92, #93, #98, #99, #100, #101, #103

## Contexto

El lector XML descartaba sin aviso lo que no conocía y aceptaba documentos que la especificación
prohíbe: elementos fuera del namespace FHIR, `xsi`, DOCTYPE, texto suelto, segundas raíces y
envoltorios con más de un recurso. Para el XML Patch del server (gofhir/server #588) hace falta un
lector que no pierda datos en silencio.

Fuentes, con la misma redacción en las tres versiones:

| Versión | Formato XML | Reglas |
| --- | --- | --- |
| R4 (4.0.1) | xml.html §2.6.1 y §2.6.1.1 | orden, namespace, sin XSI, sin DTD, UTF-8, sin texto, elementos nunca vacíos |
| R4B (4.3.0) | xml.html §2.6.1 y §2.6.1.1 | ídem |
| R5 (5.0.0) | xml.html §2.1.6.3 y §2.1.6.3.4 | ídem |

Además: XML 1.0 (§2.1 documento, §2.2 Char, §4.1 referencias, §4.3.3 firma UTF-8) y Namespaces in
XML 1.0.

## Lo que sale de las StructureDefinitions (regla 5)

No se escribe ningún nombre de elemento FHIR en las plantillas. El analizador lee de cada tipo:
- qué propiedad es atributo XML (`representation: xmlAttr`: `id`, `value`, `url`);
- qué elemento es XHTML (su tipo es el primitivo `xhtml`, no una marca del elemento);
- el rango de cada hijo en el snapshot, con lo heredado; las variantes de una elección comparten
  rango;
- la cardinalidad (singleton o arreglo);
- los campos de tipo `Resource` (envoltorios);
- el campo, el tipo y el nombre del hijo `extension` de los primitivos, desde la definición de
  `Element`.

El generador solo compara contra los códigos de los tipos base (`Element`, `Resource`, `xhtml`),
en `internal/codegen/generator/fhir_names.go`.

## Decisiones

### D1. Qué es error (en todo camino de lectura, también `xml.Unmarshal` sobre un tipo)

- **E1.** Todo elemento fuera de un subárbol XHTML está en `http://hl7.org/fhir`, también los
  desconocidos, sus descendientes y el contenido de un `UnknownResource`. La regla está en la prosa
  (§2.6.1), no en una definición: es una excepción a la regla 5, verificada por
  `TestXMLRuleE1Namespace`.
- **E2.** Ni declaración ni atributo del namespace XSI (§2.6.1.1). `TestXMLRuleE2XSI`.
- **E3.** Ninguna directiva (DTD), en ningún lugar. `TestXMLRuleE3Directive`.
- **E5.** Texto que no es espacio en blanco XML dentro de un elemento FHIR. NBSP no es espacio.
  `TestXMLRuleE5Text`.
- **E6.** Un envoltorio de tipo `Resource` lleva exactamente un recurso. La cardinalidad 1..1 sale
  de la definición; que el recurso vaya envuelto en un elemento con su nombre sale de la prosa
  (§2.6.1). `TestXMLRuleE6OneResourcePerWrapper`.

### D2. Qué es error solo en el documento (`UnmarshalResourceXML` y `UnmarshalResourceXMLReport`)

- **E4.** Fuera de la raíz solo hay espacio en blanco, comentarios, PI y la declaración `<?xml?>`.
  Una firma UTF-8 (bytes EF BB BF) se acepta solo en el byte 0. `TestXMLRuleE4OutsideTheRoot`,
  `TestXMLReview2OnlyTheBytesAreASignature`.
- **E7.** Una codificación declarada distinta de UTF-8 da un error que lo dice. `TestXMLRuleE7Encoding`.
- **E8.** `ErrXMLTooNested` reemplaza a `ErrJSONTooNested` en las lecturas XML.
  `TestXMLRuleE8Nesting`.

### D3. Qué se informa y no es error (#92)

La especificación permite ignorar lo desconocido («MAY choose to ignore»), así que el resultado es
igual al de antes y `UnmarshalResourceXMLReport` informa: elemento o atributo desconocido, singleton
repetido (también dos variantes de una elección), elemento fuera de orden, PI y recurso sin
envoltorio. Cada hallazgo lleva su ubicación (gramática v1 del godoc), el byte, la línea y la
columna. Un `UnknownResource` no genera hallazgos. `TestXMLFindings`, `TestXMLMetamorphic`.

### D4. Compatibilidad: la forma sin envoltorio

El lector sigue aceptando un recurso sin envoltorio donde ya lo aceptaba (`Bundle.entry`,
`entry.response`, `Parameters.parameter`), con el hallazgo `XMLUnwrappedResource`. Combinado con
uno envuelto en el mismo campo, es error. Es una excepción de compatibilidad, no de la
especificación. `TestXMLRuleE6OneResourcePerWrapper`, `TestXMLReview2WrapperConflictStopsTheFindings`.

### D5. Escritura (#100)

- Un carácter fuera de Char o UTF-8 inválido en un atributo es error, en vez de U+FFFD.
  `TestXMLWriteRejectsCharactersOutsideChar`.
- `UnknownResource.RawXML` se valida completo antes de escribirlo; `Type` tiene que ser un nombre
  XML válido e igual a la raíz. `TestXMLWriteUnknownResourceRawXML`,
  `TestXMLWriteUnknownResourceCharacters`.
- El `MarshalXML` público de recursos, tipos de dato y backbones escribe el namespace FHIR en su
  raíz, y da error si la etiqueta de inicio liga otro namespace por defecto.
  `TestXMLReview1StandaloneDatatypeAndBackbone`, `TestXMLReview2OneDefaultNamespaceBinding`.

## Pérdidas conocidas de `encoding/xml` (principio 10)

No se revisan ni se rodean. Cada una tiene un test que fija el comportamiento (`TestXMLKnownLoss`,
`TestXMLReview1Reader`) y enlaza su issue:
- atributos duplicados (golang/go#68295);
- declaración `<?xml?>` tardía o mal formada (#65691, #68460);
- PI con destino reservado (#68499);
- ligaduras reservadas de namespace (#68296);
- CDATA vacío o de solo espacio, que llega igual que el espacio en blanco (#68293);
- referencias de carácter a sustitutos, que llegan como U+FFFD (#84231, reportado el 19-12-2026).

## Consecuencias

- Rechaza documentos que antes se aceptaban (ver el CHANGELOG de cada módulo).
- Costo medido ([evidencia/002-bench.txt](../plans/evidencia/002-bench.txt)): sin diferencia
  significativa de tiempo en la lectura; asignaciones +0,01 % en el corpus. Código generado +6,6 %.
- Comparado con el validador de HL7 7.0.10 ([evidencia/002-hl7.txt](../plans/evidencia/002-hl7.txt)):
  coincide en E1, E3, E4, E5 y la segunda raíz; HL7 da error donde aquí se informa (lo desconocido,
  duplicados, orden, PI).
- Queda abierta la validación de la etiqueta de inicio que el llamador pasa a
  `Encoder.EncodeElement` (ronda 3 del code review; ya estaba en main).
