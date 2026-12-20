# Punto de reanudación — gofhir/models

**Actualizado:** 18-12-2026

## Incremento activo

**002 — Rigor del lector XML (frente C más #92).** Rama `fix/xml-reader-rigor`, desde main 7fdb180. Paso 9, cierre ([plan](002-rigor-lector-xml.md), [contrato de los tests](002-tests.md)). El usuario aprobó el plan v4 el 18-12-2026.

El 001 se unió a main el 17-12-2026 como 7fdb180 (PR #105) y cerró #94, #95, #96, #97 y #102.

## Próximo paso concreto

1. Hecho (18-12-2026): contrato (002-tests.md, §8 con las precisiones) y tests en `conformance/xml_*_test.go`. El oráculo corre y pasa; los archivos con la etiqueta `xmlrigor` solo fallan por la API planificada.
2. Hecho (18-12-2026): revisión de los tests con Codex, ronda 1 REQUEST_CHANGES (8 hallazgos, todos aceptados), ronda 2 APPROVE. Mutaciones del oráculo: las seis mueren.
3. Hecho (18-12-2026): implementación (paso 6). Generador, plantillas y r4/r4b/r5 regenerados; tests de `conformance` en verde (206 s, 727 MB); `-race` de los tres módulos en verde; lint 2.11.4 limpio; fuzz 60 s sin fallas. Dos tests corregidos por Opus: E8 usa objetos JSON (el escaneo no cuenta arreglos, frente D) y la captura de `UnknownResource` usa un atributo en vez de texto (E5).
4. Hecho (19-12-2026), paso 7: benchmark en presupuesto, 25/25 mutaciones muertas, comparación con HL7 sin diferencias inesperadas (registro del plan).
5. Hecho (19-12-2026), paso 8: code review de Codex en tres rondas (11, 5 y 3 hallazgos). La ronda 3 no convergió: sus tres hallazgos (etiqueta de inicio de `EncodeElement`) ya estaban en main; el usuario decidió cerrar y llevarlos a un issue aparte.
6. Hecho (19-12-2026), paso 9: verificación final en verde; commit 14425d6, PR #107 (cierra #92, #93, #98, #99, #100, #101, #103); issue de seguimiento #108 (etiqueta de inicio de EncodeElement); golang/go#84231. El primer CI falló en Conformance: el job no descargaba `specs/` y el oráculo XML la necesita (falla en vez de saltarse, a propósito); se agregó el paso de specs al job. Falta: CI en verde y merge con el OK del usuario.

**Pendientes fuera del incremento:**
- En `internal/codegen/analyzer`, golangci-lint 2.15 da 6 `goconst`. El CI usa la 2.11.4.
- Con Go 1.27.2, `fhirpath_model.go` se reordena al regenerar y fallan los tests de alias. Con Go 1.26, la versión del CI, no pasa ninguna de las dos cosas.

## Proceso (decisión del usuario, 17-11-2026)

Cada incremento pasa por tres revisiones adversariales, cada una iterada hasta 3 rondas: del plan,
de los tests (antes de implementar) y del PR final. Se hacen con Codex y, si no está disponible,
con un agente Opus autónomo.

## Cola de frentes (issues abiertos, acordado el 17-11-2026)

1. **B — Narrativa XHTML:** #94, #95, #96, #97, #102 → incremento 001.
2. **A — Modelo FHIRPath:** #87, #88, #90.
3. **C — Rigor del lector XML:** #92 (decisión del 16-12-2026), #93, #98, #99, #100, #101, #103. Va después de cerrar el 001.
4. **D — Rigor del lector JSON:** #91, #104 y, de #89, el rango de los decimales y el UTF-8
   inválido.
5. **E — Modo estricto (el resto de #89):** queda fuera de `models`. Se cierra remitiendo a
   `fhirpkg` y `validator`. **#92 pasó al frente C** (decisión del 16-12-2026).

Las correcciones que rechazan entradas que hoy se aceptan salen en una versión menor y se avisan
en el CHANGELOG.

## Decisión del usuario (16-12-2026)

Origen: gofhir/server #588 (XML Patch). En el server, el XML Patch se va a aplicar sobre el XML del recurso, y para eso necesita un lector XML que no pierda datos sin avisar.

Orden acordado:
1. Cerrar el incremento 001.
2. Hacer el frente C (rigor del lector XML) **junto con #92**. Esto reabre la decisión del 17-11: #92 entra a `models` como una opción de lectura que reporta los elementos y atributos desconocidos, los singletons duplicados y los elementos fuera de orden, con su ruta.
3. Volver al server para implementar el XML Patch.

El punto E queda solo con lo que resta de #89 (JSON).

## Decisiones pendientes del usuario

Ninguna.
