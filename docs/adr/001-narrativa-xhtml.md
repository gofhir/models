# ADR 001: Serialización del div XHTML de la narrativa entre XML y JSON

**Estado:** Aceptado (16-12-2026) · **Fecha:** 17-11-2026 · **Plan:** [docs/plans/001-narrativa-xhtml.md](../plans/001-narrativa-xhtml.md)
· **Issues:** #94, #95, #96, #97, #102 (y #93, diferido)

## Contexto

`Narrative.div` es el único elemento de tipo `xhtml`. Pasa entre dos formatos que lo
representan distinto, y la especificación fija la regla en prosa, no en un
StructureDefinition. La regla es de FHIR y se programa en código, así que la carta
(NUCLEO.md §2.2) exige dejarla registrada con su fuente.

Las fuentes son idénticas en R4, R4B y R5 (verificadas en las tres):

| Versión | JSON | XML | Narrativa |
| --- | --- | --- | --- |
| R4 (4.0.1) | json.html §2.6.2.4 | xml.html §2.6.1 | narrative.html |
| R4B (4.3.0) | json.html §2.6.2.4 | xml.html §2.6.1 | narrative.html |
| R5 (5.0.0) | json.html §2.6.2.4 | xml.html §2.6.1 | narrative.html |

- json.html §2.6.2.4: el `div` se representa como un string XHTML escapado; la raíz
  tiene que ser un `div` en el namespace XHTML.
- xml.html §2.6.1: el único otro namespace que aparece en un recurso FHIR es el de XHTML.
- narrative.html: el `div` solo lleva XHTML básico (sin `head`, `script`, etc.).

## Mecánica genérica de XML (no es una decisión de FHIR)

Lo que sigue sale de XML 1.0 y Namespaces in XML 1.0, y se aplica a cualquier
elemento que se capture de un documento:

- **Serialización con namespaces.** `encoding/xml` entrega los nombres con la URI y
  pierde los prefijos. Se reconstruyen con una pila de salida propia: el namespace de la
  raíz va como default y sin prefijo; un elemento en otro namespace lleva prefijo,
  nunca default; un atributo con namespace siempre lleva prefijo (§6.3), y `xml:` no
  se declara. Se conserva el prefijo que el autor declaró dentro del elemento; para
  los demás se generan `ns1`, `ns2`…, resueltos de nuevo en cada alcance para que un
  descendiente que redeclare un prefijo no cambie su significado.
- **Forma.** Un elemento autocerrado en el origen sale autocerrado, y `<x></x>` sale
  igual. `encoding/xml` entrega los dos como un inicio y un fin, pero en el
  autocerrado el offset del decoder no avanza entre ambos: es la señal. Con un decoder
  no estricto o un `TokenReader` que no lee bytes no hay señal confiable, y siempre
  sale `<x></x>` (es el mismo elemento). En el texto se escapan `&`, `<`, `>` y CR
  (un CR literal se leería como LF, XML 1.0 §2.11); en un atributo, además, la comilla,
  TAB, LF y CR (§3.3.3).
- **Errores en vez de reparaciones:** atributo repetido por nombre expandido (XML 1.0
  §3.1, Namespaces §6.3), `xmlns:p=""`, PI `xml`, `--` en un comentario, un nombre
  local con `:`.
- **Pérdida conocida, golang/go#20614.** `encoding/xml` no normaliza a espacio un LF o
  TAB literal dentro de un atributo (XML 1.0 §3.3.3) y lo entrega igual que
  `&#xA;`. No se rodea (principio 10 de la carta: la corrección va en la librería
  dueña del defecto). Un LF literal en un atributo, de XML a JSON, sale como `&#xA;`
  cuando debería ser un espacio. No es una regresión: el código anterior ya lo hacía.

## Decisiones de FHIR

### D1. La raíz es un `div` en el namespace XHTML

- **XML a JSON:** el `div` tiene que estar en el namespace XHTML. Uno sin `xmlns`
  (que hereda el namespace de FHIR) o en otro namespace es un error, no algo que se
  pasa al JSON. Un `h:div` con prefijo sale como `<div xmlns="…xhtml" xmlns:h="…xhtml">`.
- **JSON a XML:** la raíz tiene que ser un `div` **sin prefijo**. Con prefijo, con
  `xmlns=""` o con otro namespace es un error: cambiar el default de la raíz
  cambiaría el namespace de sus descendientes sin prefijo.

Tests: `TestNarrativeXMLToJSON` (X1–X15), `TestNarrativeXMLToJSONErrors` (XE1–XE3),
`TestNarrativeJSONToXMLErrors` (JE3–JE5, JE15), `TestNarrativeDecoderContract`.

### D2. El string JSON se basta solo

El string del JSON es un documento propio, y lo que se escribe en él no puede
depender de lo que haya fuera del `div`. Por eso la raíz lleva su `xmlns`, y un
prefijo declarado en un ancestro se vuelve a declarar donde se usa. En el sentido
inverso, el string se valida como **fragmento incrustable** antes de escribirlo:

- una sola raíz, y nada fuera de ella salvo espacio en blanco XML (sin declaración XML,
  `DOCTYPE`, BOM, comentarios ni texto);
- solo referencias numéricas y las cinco entidades predefinidas (el documento de
  destino no tiene DTD);
- prefijos declarados, nombres expandidos de atributo únicos, sin `xmlns:p=""`, sin
  PI `xml` y sin `--` en un comentario.

Después se escribe **tal cual, sin reserializar**: un LF o TAB literal dentro de un
atributo llega intacto a un lector conforme, y no se renombra ni repite ningún
atributo (#95). Lo que viene después de `</div>` ya no se pierde en silencio (#97).

**Cómo se escribe con `encoding/xml`.** El encoder no puede escribir la etiqueta de
apertura del `div` como se la dan: escapa lo que escribe (un `>` en un atributo pasa a
`&gt;`, un LF literal a `&#xA;` y cambia de valor), pone el espacio y las comillas a su
manera, y toma la etiqueta de inicio y la de fin como un par. Lo único que escribe
literal es el contenido `,innerxml` de un struct. Por eso el `MarshalXML` generado de
un elemento que lleva `xhtml` (hoy `Narrative`) no manda sus hijos al encoder: los
codifica en orden en un buffer con un sub-encoder, agrega los bytes del `div`
validados en su lugar (con el `xmlns` solo si falta) y escribe el padre una vez con
`EncodeElement` sobre un struct `{Attr, Inner []byte ",innerxml"}`, conservando los
atributos del padre (`id`). Qué tipos lo hacen sale del código de tipo `xhtml` en el
StructureDefinition (`hasXHTML` en el generador), no de un nombre escrito en código.
Funciona con cualquier encoder: `MarshalResourceXML`, `xml.Marshal` o uno propio. No
hay estado global. Costo aceptado, solo estético: con `MarshalResourceXMLIndent` el
contenido de ese padre (`text`) no se indenta.

Tests: `TestNarrativeJSONToXML` (J1–J8, compacto e indentado),
`TestNarrativeJSONToXMLErrors` (JE1–JE17), `TestNarrativeJSONToXMLAcceptsXMLEntities`,
`TestNarrativeJSONToXMLAcceptsCDataLookalikes`, `TestNarrativeAnyEncoder`,
`TestNarrativeXMLToJSONNested`, `TestNarrativeMetamorphicPrefixedEqualsUnprefixed`,
`TestNarrativeMetamorphicAttributeOrder`, `TestNarrativeMetamorphicSameAcrossVersions`,
`TestNarrativeCorpus` (C1 a C5), `FuzzNarrativeDivJSON`, `FuzzNarrativeDivXML`,
`FuzzNarrativeDivGenerated`.

### D3. Regla de compatibilidad: un `div` sin `xmlns` en el JSON

Las versiones anteriores escribían `<div xmlns="…xhtml">` aunque el string no lo
trajera. Se mantiene: un `div` sin `xmlns` recibe el de XHTML al escribirse a XML
(`<div>x</div>` sale `<div xmlns="…xhtml">x</div>`). Es la única modificación del
string, y no es una validación de FHIR: acepta lo que json.html §2.6.2.4 pide que no
exista. Se registra aquí para poder retirarla en un cambio mayor.

Test: `TestNarrativeJSONToXML` (J2).

### D4. Pérdida conocida y diferimiento

- LF/TAB literal en un atributo, de XML a JSON: golang/go#20614 (arriba).
  Test: `TestNarrativeXMLToJSON` (X7).
- Un prefijo sin declarar en el documento XML completo no se puede distinguir de una URI
  desde el callback del decoder, que no ve los ancestros. Se escribe como la URI que
  parece, con un prefijo generado. Detectarlo es rigor del lector XML y pasa a la
  issue #93. Modelo a XML no tiene el problema: ahí se tienen todos los bytes y se rechaza
  (`JE13`).
- **Sustitutos, golang/go#69503.** `encoding/xml` no revisa la producción Char en
  comentarios ni PI, y convierte una referencia de carácter a un sustituto
  (U+D800 a U+DFFF) en U+FFFD sin error. Modelo a XML, donde se tienen los bytes: se
  rechazan los caracteres que no son Char en comentarios y PI, y las referencias a
  sustitutos (hex y decimal), mirando el texto de origen (JE19–JE22). XML a JSON: se
  rechazan los caracteres no Char en comentarios y PI, pero una referencia a un
  sustituto es una pérdida conocida, porque el decoder ya la reemplazó
  (`TestNarrativeXMLSurrogateReferenceIsAKnownLoss`).
- Un prefijo ligado a la URI `xmlns` se rechaza (JE23, XE7): `encoding/xml` informa el
  prefijo `xmlns` en `Name.Space` y los dos no se distinguen.
- **Límites de costo.** Las búsquedas de prefijo y de prefijo generado son O(1)
  amortizado (mapas con deshacer por alcance), y la detección de atributos
  repetidos usa un mapa por encima de 16 atributos. 4000 prefijos declarados fuera
  del `div` y usados dentro, y 80000 atributos, tardaban 17 s y 12 s;
  `TestNarrativeScaling` exige menos de 1 s.
- Un `]]>` literal en el texto se rechaza (XML 1.0 §2.4, JE16). Se detecta mirando los bytes
  de origen del token, porque el texto decodificado no distingue `]]>` de `]]&gt;`; este
  último y un CDATA con `]]` se aceptan.
- Un string `div` vacío es un error (JE17), no se omite en silencio.

### D5. El `collapseEmptyElements` no toca la narrativa

El `div` se delimita con un lexer propio, sin asignaciones por token (`xmlNarrativeSpans`),
y no buscando `<div` y `</div>` en los bytes: un comentario, un CDATA o un atributo
(`title=">"`) los contienen. Reconoce etiquetas con valores entrecomillados, autocierres,
comentarios, CDATA y PI, y el `div` por su nombre expandido `{XHTML}div` (también con
prefijo) bajo un `text` de FHIR. Un lector con `encoding/xml` hacía lo mismo pero volvía a
tokenizar todo el documento al escribir, con un costo de asignaciones mayor; ahora ese
lector es la referencia de una prueba diferencial en r4, r4b y r5 (corpus, casos y fuzzing).

Tests: `TestNarrativeJSONToXML` (J5–J8), `TestNarrativeXHTMLIsNotRewritten`.

## Qué no cambia

- JSON a JSON no toca el string.
- No se valida el contenido XHTML contra narrative.html (elementos permitidos): es
  trabajo de `validator`.
- Un `div` dentro de un recurso desconocido se captura con el mismo serializador, con
  FHIR como namespace raíz; el `div` XHTML de adentro lleva un prefijo generado
  (`TestNarrativeUnknownResourceXML`).

## Consecuencias

- Una entrada que antes se aceptaba y producía XML mal formado, o perdía contenido, ahora
  es un error (JE1–JE17).
- Un XML cuyo `div` no declara el namespace XHTML pasa a ser un error en lugar de
  convertirse (XE1).
- Costo: un benchmark de XML a JSON sobre el corpus, en
  [docs/plans/evidencia](../plans/evidencia), sin regresión mayor al 10 %.
