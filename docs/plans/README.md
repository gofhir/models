# Punto de reanudación — gofhir/models

**Actualizado:** 16-12-2026

## Incremento activo

Ninguno. **001 — Narrativa XHTML fiel** ([plan](001-narrativa-xhtml.md)) quedó cerrado el 16-12-2026 en la rama `fix/narrative-xhtml`: la verificación final está en verde y el ADR, aceptado. Todavía no tiene commit.

## Próximo paso concreto

1. Hacer el commit del 001 cuando el usuario lo pida. Debe ser `feat:` y su cuerpo enumera los nuevos rechazos. El CHANGELOG lo genera release-please.
2. Empezar el incremento 002, frente C más #92: rigor del lector XML y una opción de lectura que reporte lo que hoy se pierde sin aviso. Arranca con la revisión previa (paso 1). Su origen es gofhir/server #588.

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
