# gofhir/models

Go types for FHIR R4, R4B and R5, generated from the StructureDefinitions.

- The Go files under `r4/`, `r4b/` and `r5/` are generated. Edit the templates in
  `internal/codegen`, then regenerate with `go run cmd/generator/main.go <version>`.
- Resume point for ongoing work: `docs/plans/README.md`. Read it first.
- **Comments are in English** (user decision, 17-11-2026). This is an exception to the
  Spanish-comment rule of the platform charter (`NUCLEO.md` §3): the library is open source and
  has always been written in English. Plans, ADRs and `docs/plans/` stay in Spanish.
- Conformance suite: `conformance/`, a separate module. The corpus is fetched with
  `scripts/fetch-examples.sh`. There is no Makefile; the checks are the commands in
  `.github/workflows/ci.yml`.
