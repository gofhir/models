# 002 — Rigor del lector XML (frente C más #92)

**Issues:** #92, #93, #98, #99, #100, #101, #103 · **Rama:** `fix/xml-reader-rigor` · **Inicio:** 17-12-2026

**Origen:** gofhir/server #588. El XML Patch del server se va a aplicar sobre el XML del recurso,
y para eso necesita un lector que no pierda datos sin avisar.

## Revisión previa (paso 1, 17-12-2026)

### Estado actual medido

La sonda está en el scratchpad de la sesión (`probe002`). Lee cada entrada con
`UnmarshalResourceXML` y la vuelve a escribir en JSON, en R4, R4B y R5 sobre main 7fdb180. Las tres
versiones dan lo mismo en todos los casos.

| Caso | Issue | Resultado hoy |
|---|---|---|
| Elemento desconocido, también dentro de un tipo de datos y como hijo de un primitivo | #92 | Se descarta sin error |
| Atributo desconocido; `xmlns:xsi` y `xsi:schemaLocation` en la raíz | #92 | Se descarta sin error |
| Singleton repetido (`gender` dos veces) | #92 | Gana el último, sin error |
| Elementos fuera de orden | #92 | Se aceptan y se reordenan |
| Raíz en `urn:other`, sin namespace, hijo en otro namespace, prefijo sin declarar | #93 | Se acepta: solo se compara el nombre local |
| Dos recursos en un `contained` o en un `entry.resource` | #98 | Se queda el primero, sin error |
| Elemento basura antes del recurso en un `contained`; `contained` vacío | #98 | Se salta; el `contained` vacío desaparece |
| Segunda raíz; texto después de la raíz | #99 | Se ignora |
| Texto dentro de un recurso o de un tipo complejo | #99 | Se ignora. Dentro de un primitivo ya es error |
| `<!DOCTYPE …>`, PI antes de la raíz, PI dentro del recurso | #103 | Se acepta. No se resuelve nada |
| JSON con U+0001 o U+FFFE → XML | #100 | Se escribe U+FFFD sin error. El TAB sale como `&#x9;` |
| `&#1;` en un atributo leído desde XML | #100 | Ya es error de `encoding/xml` |
| 10 001 niveles de anidamiento | #101 | `ErrJSONTooNested`: «JSON nesting is too deep to scan» |
| `encoding="ISO-8859-1"` declarado | — | Error de `encoding/xml` sin `CharsetReader`. Es correcto, porque la especificación exige UTF-8, pero el mensaje no lo dice |

**Corpus oficial** (1138 R4, 1156 R4B, 1359 R5): ningún ejemplo tiene DOCTYPE, PI,
`XMLSchema-instance` ni declaración de una codificación distinta de UTF-8. Los 112 `xsi:type`
aparecen dentro de valores de texto. Rechazarlos no rompe ningún ejemplo.

### Especificación

Fuentes: https://hl7.org/fhir/R4/xml.html §2.6.1 y §2.6.1.1, la misma sección de R4B y R5
§2.1.6.3 (consultadas el 17-12-2026). El texto es igual en las tres versiones; solo cambia la
numeración.

- Orden: «Elements must always appear in the order documented».
- Desconocidos: «Applications MAY choose to ignore unknown elements to foster forwards
  compatibility».
- Namespace: «FHIR elements are always in the namespace http://hl7.org/fhir»; «The only other
  namespace that occurs in FHIR resources is the XHTML namespace».
- xsi: «Exchanged content SHALL NOT specify the schema or even contain the schema instance
  namespace in the resource itself».
- DTD y PI: «There SHALL be no DTD references in FHIR resources»; «Other processing instructions
  SHOULD not be included»; «Applications MAY preserve processing instructions … but are not
  required to do so».
- Codificación: «XML resources SHALL be exchanged using UTF-8 encoding».
- Elementos y atributos vacíos: «FHIR elements are never empty»; «Attributes cannot be empty».
- Comentarios: «XML comments, processing instructions and formatting are not part of the contents
  of a resource».
- La página no dice cómo se representan `contained` y `Bundle.entry.resource`. Los ejemplos
  oficiales usan siempre un recurso por elemento envoltorio, y en JSON ese campo es un solo
  objeto.
- Cadenas (datatypes.html, string): «Strings SHOULD not contain Unicode character points below
  32, except for» TAB, CR y LF. Además, XML 1.0 §2.2 (Char) no puede representar U+0001–U+0008,
  U+000B, U+000C, U+000E–U+001F, U+FFFE ni U+FFFF, ni siquiera como referencia.

### Otras implementaciones

- **HAPI FHIR** (`IParserErrorHandler`): tiene diez callbacks, entre ellos `unknownElement`,
  `unknownAttribute`, `unexpectedRepeatingElement` e `invalidValue`. El manejador por defecto es
  `LenientErrorHandler`, que registra un aviso y sigue. `StrictErrorHandler` lanza una excepción.
  - No informa la ruta: el `IParseLocation` es una interfaz vacía y casi siempre llega `null`.
  - No detecta elementos fuera de orden ni namespaces ajenos.
  - Ignora en silencio las PI y el texto dentro de un elemento complejo.
- **Validador de HL7** (`org.hl7.fhir.r5.elementmodel.XmlParser`):
  - Rechaza el DOCTYPE desde el parser (`disallow-doctype-decl`).
  - Da error, cada uno con su código, por namespace equivocado (`WRONG_NAMESPACE`), texto en un
    elemento complejo (`TEXT_SHOULD_NOT_BE_PRESENT`), elemento desconocido (`UNDEFINED_ELEMENT`),
    atributo desconocido (`UNDEFINED_ATTRIBUTE`), PI (`NO_PROCESSING_INSTRUCTIONS_ALLOWED`) y
    elemento vacío.
  - En el código que se leyó no se encontró un chequeo de orden.
- **gofhir/server** (congelado) no tiene un lector XML propio: usa `models`. No hay nada que tomar.

### Tomar, mejorar, descartar

- **Tomar** del validador de HL7 las clases de error: namespace, texto, desconocido y PI.
- **Mejorar** respecto de HAPI: informar cada hallazgo con su ruta y detectar también el orden.
  Ninguna de las dos referencias lo hace.
- **Descartar** el modelo de callbacks de HAPI: una lista de hallazgos que se devuelve es más
  simple en Go y se puede comparar en los tests.

## Decisiones del usuario (17-12-2026)

1. **Lo que la especificación o XML prohíben es error siempre**, también en `UnmarshalResourceXML`:
   DOCTYPE, un namespace distinto del de FHIR, `xmlns:xsi`, una segunda raíz o texto después de
   ella, texto dentro de un elemento complejo y dos recursos en un `contained` o un
   `entry.resource`. Lo que la especificación tolera (elementos y atributos desconocidos que MAY
   ignorarse, singletons duplicados, orden, PI) **solo se informa**.
2. **API de #92:** una función nueva que devuelve la lista de hallazgos, cada uno con su clase y su
   ruta. `UnmarshalResourceXML` no cambia de firma.

## Alcance (v4, después de las tres rondas adversariales)

Hay dos niveles de garantía, porque `UnmarshalXML` (la interfaz pública de `encoding/xml`) solo ve
un elemento y no el documento completo:
- **Documento:** E3 antes de la raíz, E4 y E7. Solo en `UnmarshalResourceXML` y
  `UnmarshalResourceXMLReport`.
- **Elemento:** el resto. Se aplica en todo camino de lectura, también en `xml.Unmarshal` sobre un
  tipo.

### A. Errores nuevos

| Regla | Issue | Fuente | Nivel |
|---|---|---|---|
| E1. Todo elemento fuera de un subárbol XHTML está en `http://hl7.org/fhir`: raíz, hijos conocidos y **desconocidos**, descendientes de un desconocido que se salta, recurso dentro de un envoltorio, hijos de un primitivo y el contenido capturado de un `UnknownResource`. El subárbol XHTML nace en un elemento cuyo tipo es el primitivo `xhtml` (`Narrative.div`): se resuelve por el tipo, porque la marca `representation: xhtml` está en `xhtml.value` y no en el `div` y, dentro de un `UnknownResource`, un `div` en el namespace XHTML. Un prefijo de elemento sin declarar también es error | #93 | xml.html §2.6.1 | elemento |
| E2. Ni una declaración del namespace XSI ni un atributo en él, en ningún elemento fuera del XHTML | #92 | §2.6.1.1 | elemento |
| E3. Una `xml.Directive` (DOCTYPE, en cualquier lugar, también dentro de un subárbol saltado o capturado) | #103 | §2.6.1 | los dos |
| E4. Fuera de la raíz, antes y después, solo espacio en blanco XML, comentarios, PI (informadas) y declaraciones `<?xml?>`. Dónde va la declaración y cómo se escribe no se revisa: es pérdida conocida (golang/go#65691 y #68460), y su test pasa por las dos funciones de lectura. Una declaración nunca se informa como PI. Otro elemento, texto o CDATA es error. Es el contrato de documento de `UnmarshalResourceXML`, que decide dónde termina el recurso: el decoder de Go es un flujo de tokens y no promete un documento | #99 | XML 1.0 §2.1 | documento |
| E5. Texto que no es espacio en blanco XML (producción S: espacio, TAB, CR, LF; NBSP no lo es) dentro de un recurso, un complejo, un backbone o un primitivo. Esto reemplaza el `bytes.TrimSpace` de `xmlDecodePrimitiveString`, que acepta NBSP. CDATA cuenta como texto | #99 | §2.6.1 | elemento |
| E6. Todo elemento cuyo tipo en la definición es `Resource` (sale de las StructureDefinitions: `contained`, `entry.resource`, `entry.response.outcome`, `Parameters.parameter.resource`, en R5 `Bundle.issues`…) envuelve exactamente un recurso. Uno segundo es error, y también un envoltorio sin recurso. La forma sin envoltorio que el lector acepta por compatibilidad se sigue leyendo en todo campo de tipo `Resource` donde hoy se acepta (el generador la emite para todos: `Bundle.entry`, `entry.response`, `Parameters.parameter`…). Si se combina con otro recurso para el mismo campo, en cualquier orden, es error | #98 | §2.6.1, cardinalidad 1..1 | elemento |
| E7. Una codificación declarada distinta de UTF-8 da un error que lo dice | — | §2.6.1 | documento |
| E8. `ErrXMLTooNested`, con un mensaje que nombra XML. Ya no se cumple `errors.Is(err, ErrJSONTooNested)` en una lectura XML: va en el CHANGELOG con un test que fija la nueva identidad | #101 | — | documento |

**Pérdidas conocidas por defectos de `encoding/xml` (principio 10, decisión del usuario del
17-12-2026).** `models` no las revisa ni las rodea. Cada una tiene un test que fija el
comportamiento actual y enlaza su issue, para que se note cuando Go lo corrija:
- atributos duplicados (golang/go#68295);
- una declaración `<?xml?>` que no va al inicio (#65691) o que está mal formada (#68460);
- una PI con destino reservado (#68499);
- ligaduras reservadas, como `xmlns:xml` a otra URI, y demás restricciones de namespace (#68296);
- otros casos de XML mal formado (#68293; propuesta #68299).

Lo que sigue siendo de `models`, porque es su propia lógica de decodificación y no un parche sobre
Go:
- reconocer atributos por nombre expandido: un `q:value` con prefijo sin declarar llega con
  `Name.Space == "q"` y se informa como desconocido;
- exigir el namespace FHIR (E1): un prefijo de elemento sin declarar no coincide con la URI y es
  error;
- el contrato de documento (E4).

La narrativa mantiene los rechazos del 001.

### B. Escritura (#100)

`MarshalResourceXML` devuelve error si un valor que escribe tiene un carácter fuera de Char (XML
1.0 §2.2) o UTF-8 inválido, en vez del U+FFFD de hoy. Cubre los atributos de todos los tipos:
`value` en primitivos simples y en arreglos, `id` en primitivos, complejos y backbones, y `url` de
`Extension`. También cubre el contenido de `UnknownResource.RawXML`, que un llamador puede armar a
mano: se valida el documento completo (Char, E1–E5) antes de escribirlo, consumiéndolo hasta EOF. Así una segunda raíz o texto antes o después de la raíz son error, en vez de perderse como hoy (`xmlSplitRoot` termina en la primera raíz). Tests de escritura: dos raíces, y texto o CDATA antes y después de la raíz. Además, `Type` tiene que ser un nombre XML válido e igual al nombre local de la raíz capturada. La raíz se escribe en el namespace FHIR por defecto, aunque el origen use un prefijo (`<f:Foo xmlns:f=…>` sale `<Foo xmlns="http://hl7.org/fhir">`). Tests: raíz con prefijo, `Type` distinto de la raíz y `Type` con caracteres inválidos. La narrativa
ya está validada desde el 001. Hay tests con salida indentada y con `MarshalXML` directo.

### C. Informe (#92)

```go
type XMLIssueKind int
const (
    XMLUnknownElement XMLIssueKind = iota + 1
    XMLUnknownAttribute
    XMLDuplicateElement      // máximo 1 y aparece de nuevo, también otra variante de la misma elección
    XMLOutOfOrderElement
    XMLProcessingInstruction
    XMLUnwrappedResource     // la forma sin envoltorio que se acepta por compatibilidad
)
type XMLIssue struct {
    Kind     XMLIssueKind
    Location string // gramática «ubicación XML», abajo; no es FHIRPath
    Offset   int64  // byte siguiente al final de la etiqueta de inicio del elemento (InputOffset)
    Line, Column int // la misma posición (InputPos)
    Detail   string
}
func UnmarshalResourceXMLReport(data []byte) (Resource, []XMLIssue, error)
```

- **Resultado:** igual al de hoy en todo caso que hoy no es error. Lo desconocido se descarta, y en
  un singleton repetido gana el último. **Las variantes de una elección se conservan todas, como
  hoy** (`deceasedBoolean` y `deceasedDateTime` siguen en el recurso), con un
  `XMLDuplicateElement`. Un test fija ese comportamiento, junto con la metadata de los primitivos
  de cada variante.
- **Excepciones a «el resultado es igual al de hoy»:** solo los casos que pasan a ser error (E1–E8).
- **Con error,** `UnmarshalResourceXMLReport` devuelve el recurso `nil`, los hallazgos anteriores
  al error y el error.
- **Ubicación XML** (versión 1, documentada en el godoc):
  - Segmentos separados por `/`, desde la raíz: `/Patient/name[1]/family[0]`.
  - Cada elemento lleva su índice de aparición entre los hermanos con el mismo nombre expandido,
    desde 0, también los singleton y los desconocidos: dos `<foo/>` son `foo[0]` y `foo[1]`.
  - Un elemento fuera del namespace FHIR se escribe `{uri}local`. El recurso dentro de un
    envoltorio es un segmento más: `/Bundle/entry[1]/resource[0]/Patient[0]`.
  - Un atributo es el último segmento: `@local`, o `@{uri}local` si tiene namespace.
  - Una PI fuera de la raíz se ubica en `/`; dentro, en el elemento que la contiene. Su posición
    es el final del token de la PI, no la de una etiqueta de inicio.
- **Orden:** se guarda el rango máximo visto entre los hermanos (marca de agua). Se informa todo
  elemento conocido con rango menor que esa marca, así `3,1,2` informa el 1 y el 2. El rango es la
  posición en la definición del tipo (snapshot, con lo heredado). Las variantes de una elección
  comparten rango. Los atributos no tienen rango.
- **Duplicado:** estado por elemento singleton (visto o no), separado del orden. Detecta `a,b,a`.
- **Atributos conocidos:** salen de la definición, de los elementos marcados
  `representation: xmlAttr` (`id`, `value` y `url` en las tres versiones, medido). Se reconocen por
  nombre expandido **sin namespace**. `xml:id` o `p:value` se informan como desconocidos y no
  llenan `id` ni `value`. Las declaraciones `xmlns` no son atributos.
- **Recurso desconocido:** no genera ningún hallazgo, ni siquiera por sus PI. Su contenido cumple
  E1, E2, E3 y E5.

### D. Implementación

- **Parser y analizador:** `ElementDefinition` incorpora `Representation []string`. El analizador
  marca cada propiedad como atributo XML, XHTML o elemento, y calcula su rango. El generador emite
  las tablas, y las plantillas no deciden por nombre. Esto también saca del código el `"id"`,
  `"value"` y `"url"` que hoy están escritos a mano (regla 5).
- **Decodificación:** cada tipo generado tiene
  `decodeXML(d *xml.Decoder, start xml.StartElement, rd *xmlReader) error`. `UnmarshalXML` lo
  llama con un `xmlReader` liviano: sin lista, con la pila de nombres para la ruta de los
  errores. El informe solo se arma en `UnmarshalResourceXMLReport`.
- **Consumo de tokens con chequeo:** un único helper reemplaza `d.Skip()` y alimenta la captura de
  `UnknownResource`. Revisa E1, E2, E3 y E5, e informa las PI salvo dentro de un
  `UnknownResource`. La PI `<?xml?>` dentro de un elemento queda en la pérdida conocida
  (golang/go#68499), salvo en la narrativa, que ya la rechaza desde el 001.
- **Compatibilidad:** un fragmento sin namespace leído con `xml.Unmarshal` sobre un tipo deja de
  aceptarse en sus hijos (E1). Se cubre con un test de `xml.Unmarshal` directo y va en el
  CHANGELOG. Los cuatro usos de `xml.Unmarshal` en los tests actuales se revisan.

## Regla 5 y ADR

No se escribe ningún nombre FHIR nuevo:
- los atributos, el XHTML, el orden, la cardinalidad y los campos de tipo `Resource` salen de las
  StructureDefinitions;
- las constantes nuevas son URIs de las especificaciones XML (XSI, XML) y las reglas léxicas de
  XML 1.0;
- el `"id"`, `"value"` y `"url"` que hoy están escritos a mano pasan a salir de la definición.

El **ADR 002 «Rigor del lector XML»** registra:
- la política de qué es error y qué se informa, con las secciones citadas por versión (R4 y R4B
  §2.6.1 y §2.6.1.1, R5 §2.1.6.3 y §2.1.6.3.4);
- las excepciones que salen de la prosa y no de la definición: el namespace, la regla de
  envoltorio único y la lectura sin envoltorio por compatibilidad;
- los tests que lo verifican.

**Dependencias nuevas:** ninguna en los módulos. La comparación con el validador de HL7 usa
`validator_cli.jar`, descargado por un script con el SHA-256 fijado, fuera de CI.

## Fuera del alcance

- El rigor del lector JSON (#89, #91, #104): frente D.
- Los elementos FHIR vacíos (`<gender/>`) y los atributos vacíos (`value=""`) fuera de los
  envoltorios. La especificación también los prohíbe (§2.6.1), pero no son parte de estos issues.
  Se miden en el corpus durante los tests y, si el usuario quiere, van a un issue propio.
- Validar el contenido XHTML y el contenido de un recurso desconocido.
- Conservar las PI. La especificación permite descartarlas («MAY preserve»).

## Criterio de salida

1. Cada fila de A, B y C tiene tests escritos a mano en R4, R4B y R5, con la sección citada y el
   valor esperado sacado de la especificación.
2. Corpus oficial (1138 R4, 1156 R4B, 1359 R5): `UnmarshalResourceXMLReport` no da error ni
   hallazgos. Si da alguno, se clasifica con evidencia como defecto propio o de los datos. El JSON
   resultante es idéntico al de hoy en todo el corpus.
3. Metamórficos sobre el corpus: cada mutación de §7 produce exactamente el error o el hallazgo
   esperado, con la ubicación que calcula el mutador (no el decoder).
4. Las mutaciones de producción de §7 son detectadas, salvo las equivalentes, que se justifican.
5. Rendimiento: un benchmark nuevo, solo de decodificación (sin escribir JSON), corre en R4, R4B
   y R5 sobre todo el corpus y sobre casos sintéticos (un recurso chico, arreglos largos,
   backbones y anidamiento). Se intercala con main. `UnmarshalResourceXML` puede costar a lo más
   un 10 % más de tiempo y de asignaciones por versión. El informe y el tamaño del código y del
   binario generados se miden y se registran. El benchmark del 001 se mantiene.
6. La suite del CI en verde con Go 1.26 (tests `-race`, conformidad, código generado al día, lint).

## Tests y datos (paso 7)

- **A mano**, en `conformance/xml_reader_rigor_test.go`, para las tres versiones:
  - E1–E8 con un caso positivo y uno negativo cada uno.
  - Un test por pérdida conocida de `encoding/xml`, con el comportamiento actual y el enlace a su
    issue. Prefijo FHIR explícito (`f:Patient`)
    aceptado.
  - Casos de la ronda 1: `xml:id`, `xml:lang` y `p:value` informados y sin llenar campos;
    atributo con y sin namespace a la vez; `a,b,a`; rangos `3,1,2`; dos variantes de una
    elección; envoltorio vacío; forma sin envoltorio sola y junto a una envuelta; DOCTYPE y PI
    dentro de un desconocido saltado y de un `UnknownResource`; NBSP y CDATA dentro de un
    primitivo; `xml.Unmarshal` directo sobre un tipo con y sin
    namespace.
  - C: cada clase, también dentro de tipos de datos, backbones, primitivos (`extension` es el
    único hijo conocido), `contained` y `Bundle.entry`.
  - B: cada clase de carácter inválido (C0 salvo TAB/LF/CR, U+FFFE, U+FFFF, UTF-8 inválido)
    da error. TAB, LF y CR vuelven iguales.
- **Corpus oficial**: el criterio 2.
- **Metamórficos con oráculo independiente.** Un mutador en el test lee el XML como árbol genérico
  y las StructureDefinitions crudas de `specs/`, y no usa el código generado. El resolvedor del
  oráculo:
  - toma los hijos de un tipo de su snapshot, con lo heredado;
  - resuelve `contentReference` al elemento referido;
  - expande `[x]` a un nombre por tipo, con el mismo rango;
  - trata un elemento de tipo `xhtml` como subárbol XHTML, antes de la regla de los primitivos:
    adentro valen las reglas del 001, no las de FHIR. Las mutaciones dentro de la narrativa
    esperan el resultado XHTML. Hay un test independiente con XHTML anidado y texto mezclado;
  - da a cualquier otro elemento de tipo primitivo solo `extension` como hijo, y sus atributos
    según `representation: xmlAttr`;
  - trata como envoltorio todo elemento de tipo `Resource`. Por cada ejemplo, con semilla fija, aplica una mutación de cada clase:
  - insertar un elemento desconocido;
  - insertar un atributo desconocido;
  - repetir un hijo de cardinalidad 1;
  - intercambiar dos hermanos adyacentes con distinto índice;
  - cambiar el namespace de un elemento;
  - insertar texto en un elemento complejo;
  - agregar un segundo recurso a un envoltorio;
  - insertar una PI;
  - agregar un DOCTYPE;
  - agregar una segunda raíz;
  - agregar una segunda variante de una elección;
  - vaciar un envoltorio;
  - insertar un DOCTYPE dentro de un desconocido;
  - poner texto o CDATA antes de la raíz;
  - agregar un recurso sin envoltorio junto a uno envuelto, en los dos órdenes, también en
    `entry.response.outcome`;
  - poner un namespace en un atributo conocido.
  Calcula el resultado esperado (error, o hallazgo con su clase y su ruta) y lo compara. Son unas
  36 000 lecturas; se mide el tiempo antes de adoptar el tamaño.
- **Fuzzing** (`FuzzUnmarshalResourceXMLReport`, tres versiones): sin pánicos;
  `UnmarshalResourceXML` y `UnmarshalResourceXMLReport` coinciden en el error y en el recurso; sin
  error ni hallazgos, XML → JSON → XML → JSON es estable.
- **Comparación con el validador de HL7** (`scripts/compare-hl7-xml.sh`, fuera de CI). Se corre
  `validator_cli.jar` (versión y SHA-256 fijados) sobre los casos a mano y una muestra de los
  metamórficos. Para cada caso se compara la clase (error o hallazgo) con la que da HL7.
  - Diferencias que se esperan y se documentan con su sección: el orden, que HL7 no revisa y
    §2.6.1 exige; y los desconocidos, que HL7 da como error y la especificación permite ignorar.
  - Cada diferencia se clasifica con la salida de HL7 guardada como evidencia.
- **Mutaciones de producción**, en una copia, antes del review. Cada una tiene que ser detectada:
  - quitar el chequeo del namespace;
  - aceptar el namespace xsi;
  - no ver la Directive;
  - aceptar texto después de la raíz;
  - aceptar texto en un complejo;
  - quedarse con el primer recurso de un envoltorio;
  - no informar los desconocidos;
  - correr en uno el índice de la ruta;
  - comparar el orden con `<=`;
  - tratar un arreglo como singleton;
  - escribir sin el chequeo de Char;
  - volver a `ErrJSONTooNested`;
  - agrupar mal las variantes de una elección (rangos distintos);
  - perder el rango heredado (`extension` después de los propios);
  - aceptar un envoltorio vacío;
  - usar `d.Skip()` en vez del consumo con chequeo;
  - resolver el XHTML por `representation` del elemento en vez de por su tipo;
  - no comparar `Type` con la raíz al escribir un `UnknownResource`;
  - reconocer un atributo por nombre local;
  - volver a `bytes.TrimSpace`.

## Registro

- 17-12-2026, paso 1: revisión previa con sondas en las tres versiones, la especificación, HAPI y
  el validador de HL7. Decisiones del usuario 1 y 2.
- 17-12-2026, paso 2: plan escrito.
- 18-12-2026, paso 4: el usuario aprueba el plan v4.
- 17-12-2026, paso 3, ronda 1 de Codex: 11 hallazgos (5 altos, 6 medios), todos verificados y
  aceptados (tabla abajo). El plan pasa a v2.

### Ronda adversarial 1 (Codex)

| # | Sev. | Hallazgo | Verificación | Resolución |
|---|---|---|---|---|
| 1 | Alta | `encoding/xml` no revisa la declaración tardía, los atributos duplicados ni el CDATA fuera de la raíz | Sonda: `  <?xml?>`, `<!-- --><?xml?>`, `value="male" value="female"` y `<![CDATA[ ]]>` antes de la raíz se aceptan | **Aceptado:** E0, más el principio 10 para golang/go. En v3, por decisión del usuario, queda como pérdida conocida salvo el CDATA y el texto fuera de la raíz, que pasan a E4 |
| 2 | Alta | Los subárboles desconocidos (`d.Skip()`) y la captura de `UnknownResource` se saltan E1–E3 y las PI | Lectura de `xml_helpers.go.tmpl` (captura y `Skip`) | **Aceptado:** consumo de tokens con chequeo, compartido |
| 3 | Alta | Los atributos se reconocen por nombre local: `xml:id` y `p:value` llenan `id` y `value` | Sonda: `<name xml:id="x">` da `"id":"x"`; `p:value` y `q:value` sin declarar dan `gender` | **Aceptado:** nombre expandido sin namespace, prefijo sin declarar es error |
| 4 | Alta | Regla 5: los atributos se pueden sacar de `representation: xmlAttr`, que el parser descarta | Medido en `specs/`: `id` (536/560/700), `value` (19/19/20) y `url` (1) marcados `xmlAttr` en R4/R4B/R5; el `div` va marcado `xhtml` | **Aceptado:** `Representation` llega al generador |
| 5 | Alta | «Mismo resultado» choca con las elecciones (hoy sobreviven las dos variantes) y la forma sin envoltorio | Sonda: `deceasedBoolean` y `deceasedDateTime` quedan los dos; `resource_bundle.go:459` lee sin envoltorio | **Aceptado:** se conservan las dos variantes con un hallazgo; se agrega `XMLUnwrappedResource` y E6 lo cubre |
| 6 | Media | El orden contra el último hermano no ve `3,1,2`; un entero no detecta `a,b,a` | Razonamiento verificado | **Aceptado:** marca de agua más estado por singleton |
| 7 | Media | `UnmarshalXML` no puede dar las garantías del documento, y con `rd=nil` se pierden las rutas de los errores | Lectura | **Aceptado:** dos niveles de garantía; lector liviano con la pila de nombres; test de `xml.Unmarshal` |
| 8 | Media | `UnknownResource.RawXML` escapa a la validación del writer | `xml_helpers.go.tmpl` (MarshalXML de `UnknownResource`, `innerxml`) | **Aceptado:** se valida el documento completo |
| 9 | Media | `InputPos` no da la posición de un atributo; la ruta de dos desconocidos iguales es ambigua | Godoc de `encoding/xml` | **Aceptado:** gramática de ubicación XML versionada, índice en todo elemento, posición al final de la etiqueta de inicio, hallazgos parciales con error |
| 10 | Media | El oráculo no define el resolvedor (`contentReference`, elecciones, primitivos); `outcome` y `Bundle.issues` son de tipo `Resource`; `TrimSpace` acepta NBSP | Sonda: dos `OperationOutcome` en `outcome` quedan en uno; NBSP en un primitivo se acepta | **Aceptado:** resolvedor especificado, E6 desde la definición, E5 con la producción S |
| 11 | Media | El benchmark del 001 elige solo R4 con narrativa e incluye escribir JSON | Lectura de `narrative_corpus_test.go` | **Aceptado:** benchmark nuevo, solo de decodificación, en las tres versiones y con casos sintéticos |

- 17-12-2026, paso 3, ronda 2 de Codex: 7 hallazgos (3 altos, 4 medios), todos verificados.
  Decisión del usuario sobre el hallazgo 7: los defectos de `encoding/xml` quedan como pérdida
  conocida. El plan pasa a v3.

### Ronda adversarial 2 (Codex)

| # | Sev. | Hallazgo | Verificación | Resolución |
|---|---|---|---|---|
| 1 | Alta | La marca `representation: xhtml` está en `xhtml.value`, no en `Narrative.div` | Medido en `specs/r4`: `Narrative.div` es de tipo `xhtml` y no tiene marca | **Aceptado:** el XHTML se resuelve por el tipo |
| 2 | Alta | Validar `RawXML` no valida la raíz que se escribe: se usa `u.Type` y se pierde el prefijo | `xml_helpers.go.tmpl` (MarshalXML de `UnknownResource`) escribe `xml.Name{Local: u.Type}` | **Aceptado:** `Type` válido e igual a la raíz; raíz en el namespace FHIR por defecto |
| 3 | Alta | E0 no cubre la gramática de la declaración ni las ligaduras reservadas | Ya reportado en golang/go#68460 y #68296 | **Resuelto por la decisión del usuario:** pérdida conocida con test |
| 4 | Media | Una `<?xml?>` dentro de un elemento queda ambigua entre los dos niveles | Lectura | **Resuelto:** pérdida conocida (golang/go#68499), salvo en la narrativa |
| 5 | Media | La forma sin envoltorio también existe en `entry.response.outcome` | `resource_bundle.go` (Outcome, rama `default`) | **Aceptado:** se deriva de todos los campos de tipo `Resource`, con test de los dos órdenes |
| 6 | Media | Contradicciones: PI dentro de un `UnknownResource`, posición de las PI fuera de la raíz, errores nuevos frente a «mismo resultado» | Lectura del plan | **Aceptado:** excepciones explícitas |
| 7 | Media | El chequeo propio de la buena forma pospone el conflicto con el principio 10 | NUCLEO.md principio 10; issues abiertos en golang/go | **Decisión del usuario:** pérdida conocida. E1 y E4 y los atributos por nombre expandido quedan como lógica propia |

- 17-12-2026, paso 3, ronda 3 de Codex (la última): 3 hallazgos medios de coherencia, verificados
  contra el plan y la plantilla. Se incorporan en v4. La ronda no convergió formalmente y no se abre
  una cuarta: se informa al usuario.

### Ronda adversarial 3 (Codex)

| # | Sev. | Hallazgo | Verificación | Resolución |
|---|---|---|---|---|
| 1 | Media | E4 («declaración solo como primer token») contradice la pérdida conocida de la declaración tardía | Lectura del plan v3 | **Aceptado:** E4 no revisa la declaración; su test pasa por las dos funciones de lectura |
| 2 | Media | La validación del `RawXML` al escribir omite E4: `xmlSplitRoot` termina en la primera raíz y descartaría una segunda raíz o texto final | `xml_helpers.go.tmpl` (`xmlSplitRoot`) | **Aceptado:** se valida hasta EOF con E1–E5, con tests de escritura |
| 3 | Media | El oráculo trata `xhtml` (que es `primitive-type`) como un primitivo común | Lectura del plan v3; `xhtml` es `primitive-type` en las tres versiones | **Aceptado:** la excepción XHTML va antes que la regla de los primitivos, con test independiente |
- 18-12-2026, paso 5: contrato de los tests (002-tests.md) y tests; revisión de Codex, ronda 1
  REQUEST_CHANGES (8 hallazgos aceptados), ronda 2 APPROVE.
- 18-12-2026, paso 6: implementación en el generador y las plantillas; tres versiones regeneradas.
- 19-12-2026, paso 7: benchmark intercalado con main ([evidencia](evidencia/002-bench.txt)): sin
  diferencia significativa de tiempo; asignaciones +0,01 % en el corpus, a lo más +1,3 % en un
  recurso chico. Código generado +6,6 %, binario mínimo +15–17 %. Mutaciones de producción
  ([evidencia](evidencia/002-mutaciones-produccion.txt)): 25 de 25 muertas, después de agregar
  los casos de DOCTYPE fuera de la raíz al escribir. Validador de HL7 7.0.10
  ([evidencia](evidencia/002-hl7.txt), `scripts/compare-hl7-xml.sh`): coincide en E1, E3, E4, E5
  y segunda raíz. **Corrección al plan:** HL7 sí revisa el orden («Element 'x' is out of order»),
  así que no es una diferencia. Diferencias esperadas: HL7 da error por lo desconocido, los
  duplicados, las PI y la forma sin envoltorio (aquí son hallazgos, la especificación permite
  ignorarlos); no rechaza las declaraciones xsi sin uso ni un segundo recurso en un envoltorio;
  detecta las pérdidas conocidas de `encoding/xml`; rechaza un espacio antes de la raíz, que XML
  1.0 permite (rareza de HL7).

### Code review, ronda 1 (Codex, 19-12-2026): REQUEST_CHANGES

Once hallazgos. Los cuatro primeros se verificaron con una sonda; el resto, con lo que Codex corrió
y la lectura del código.

| # | Sev. | Hallazgo | Resolución |
|---|---|---|---|
| 1 | alta | `RawXML` con `&#xD800;` se escribe como U+FFFD sin error | **Pérdida conocida**: `encoding/xml` no aplica la WFC Legal Character (XML 1.0 §4.1) a las referencias de carácter (`string(rune(n))` convierte un sustituto en U+FFFD sin error; las demás referencias fuera de Char sí se rechazan); afecta también la lectura. Test que fija el comportamiento; issue para golang/go redactado, se publica con el OK del usuario |
| 2 | alta | `xml.Unmarshal` directo sobre `UnknownResource` devuelve nil y lo pierde | Aceptado: `UnmarshalXML` propio con la captura con chequeo |
| 3 | alta | Un BOM UTF-8 al inicio se rechaza como texto fuera de la raíz (main lo aceptaba) | Aceptado: la firma (XML 1.0 §4.3.3) se acepta solo en el byte 0 |
| 4 | media | `xml.Marshal` de un tipo de dato o backbone sale sin namespace y nuestro lector lo rechaza | Aceptado: la raíz independiente declara el namespace FHIR |
| 5 | media | Un atributo en la raíz de un `UnknownResource` se informa | Aceptado: sin hallazgos en un recurso desconocido |
| 6 | media | Un recurso sin envoltorio no entra en el orden | Aceptado: ocupa el rango del campo `resource` |
| 7 | media | El error de profundidad borra los hallazgos anteriores | Aceptado |
| 8 | media | La captura de `UnknownResource` rechaza `<?xml?>` fuera de la narrativa | Aceptado: pérdida conocida golang/go#68499, como dice el plan |
| 9 | media | `Extension` de los primitivos sigue escrito a mano en el escritor (regla 5) | Aceptado: selector y nombre desde la definición |
| 10 | media | El test del corpus no compara contra main | Aceptado: digests del JSON de main fijados por archivo |
| 11 | baja | Falta el ADR 002 | Aceptado: se escribe en el cierre (paso 9) |

### Code review, ronda 2 (Codex, 19-12-2026): REQUEST_CHANGES

Verificó las correcciones de la ronda 1 y los 3653 digests contra main. Cinco hallazgos; 1–4
verificados con una sonda. 3 y 4 son regresiones de las correcciones de la ronda 1.

| # | Sev. | Hallazgo | Resolución |
|---|---|---|---|
| 1 | alta | Reusar un `UnknownResource` conserva el recurso anterior (JSON y luego XML, o al revés) | Aceptado: se reemplaza el receptor completo |
| 2 | alta | El despacho privado `marshalXML` se promueve por embedding y se salta el `MarshalXML` propio de un tipo del llamador (main propagaba su error) | Aceptado: despacho privado solo para los tipos generados exactos |
| 3 | media | `&#xFEFF;` o CDATA con U+FEFF antes de la raíz pasan como BOM | Aceptado: solo los bytes EF BB BF al inicio |
| 4 | media | `EncodeElement` con un `xmlns` del llamador escribe `xmlns` dos veces | Aceptado: una sola ligadura por defecto |
| 5 | media | Se informan hallazgos dentro de un recurso que ya está en conflicto (sin envoltorio + envuelto) | Aceptado: el conflicto se detecta al entrar al envoltorio |

Correcciones de la ronda 2 (19-12-2026): tests en `conformance/xml_review2_test.go`, cada uno visto
fallar antes del arreglo. Un `xmlns` por defecto distinto de FHIR en la etiqueta de inicio de un
`MarshalXML` público da error (no se reemplaza en silencio); va en el CHANGELOG.

### Code review, ronda 3 (Codex, 19-12-2026): REQUEST_CHANGES, no converge

Codex no encontró regresiones de las correcciones 1, 2, 3 y 5 de la ronda 2 (probó todo tipo
registrado y `UnknownResource` dentro de `contained`, `Bundle.entry.resource` y
`Parameters.parameter.resource`, y los offsets con BOM y declaración). Dejó tres hallazgos medios,
todos sobre la etiqueta de inicio que el llamador pasa a `Encoder.EncodeElement`. Sonda del
19-12-2026 contra main 7fdb180 y contra la rama:

| # | Hallazgo | main | rama |
|---|---|---|---|
| 1 | `xmlns=""` del llamador; dos `xmlns` (FHIR y `urn:other`) | `<Patient xmlns="">`; dos `xmlns` (mal formado) | se reemplaza por FHIR; dos `xmlns` (mal formado) |
| 2 | Etiqueta decodificada de `<f:Patient xmlns:f="F"/>` | `xmlns:_xmlns="xmlns" _xmlns:f=…` | igual (defecto de `encoding/xml`, golang/go#7535) |
| 3 | `UnknownResource` con `Name.Space="urn:other"` | se escribe en FHIR sin error | igual |

Ninguno es una regresión respecto de main: los tres ya estaban. Por la regla de las tres rondas no
hay una cuarta; se informa al usuario.

## Cierre (paso 9, 19-12-2026)

- **Decisión del usuario (19-12-2026)** sobre los tres hallazgos pendientes de la ronda 3: cerrar el
  incremento y llevarlos a un issue aparte de `models` (redactado; se publica con su OK).
- **Defecto de otra librería:** golang/go#84231 (una referencia de carácter a un sustituto llega
  como U+FFFD), publicado con el OK del usuario. Queda como pérdida conocida con su test.
- **ADR 002** escrito y aceptado: [docs/adr/002-rigor-lector-xml.md](../adr/002-rigor-lector-xml.md).
- **CHANGELOG** de r4, r4b y r5 con los cambios de comportamiento y las pérdidas conocidas.
- **Medición de vacíos** («Fuera del alcance»): 0 elementos FHIR vacíos y 0 `value=""` en los tres
  corpus; no hace falta un issue.
- **Pendiente para el frente D (JSON):** el escaneo de profundidad JSON no cuenta los arreglos
  (10 001 arreglos anidados dan el error de `encoding/json`, no `ErrJSONTooNested`).
