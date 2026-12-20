# Changelog

## Unreleased

### Features

* `UnmarshalResourceXMLReport` reads like `UnmarshalResourceXML` and also returns the findings the reader tolerates (`XMLIssue`, `XMLIssueKind`: unknown element, unknown attribute, duplicate element, out-of-order element, processing instruction, unwrapped resource), each with its location and offset.

### Behavior changes (the XML reader is stricter)

* New errors: an element outside the FHIR namespace (E1), XMLSchema-instance in the document (E2), a DTD or other directive (E3), text or a second element outside the root (E4), text where a FHIR element has none (E5), a wrapper (`contained`, `resource`, ...) that does not hold exactly one resource (E6) and a declared encoding other than UTF-8 (E7).
* `ErrXMLTooNested` replaces `ErrJSONTooNested` for XML reads: code that tested `errors.Is(err, ErrJSONTooNested)` on an XML error must test `ErrXMLTooNested`. JSON reads keep `ErrJSONTooNested`.
* A namespace-free fragment given to `xml.Unmarshal` is rejected (E1); the document must declare `http://hl7.org/fhir`. `xml.Marshal` of a resource now writes that namespace on the root.
* The XML writer returns an error for a character XML 1.0 cannot carry in an attribute (`value`, `id`, `url`), and for an `UnknownResource` whose `Type` is not a valid XML name or does not match its `RawXML` root.
* The public `MarshalXML` of resources, datatypes and backbones writes the FHIR namespace on its root (so `xml.Marshal` output reads back with `xml.Unmarshal`), and returns an error if the start element binds another default namespace.
* `UnknownResource.RawXML` is validated before it is written: the whole document (characters, E1–E5, a single root) and a leading UTF-8 byte-order mark only at byte zero.
* `xml.Unmarshal` into an `UnknownResource` captures the element with the same checks; a decode replaces the whole receiver.
* Known losses of `encoding/xml`, not checked by this package: duplicate attributes, a misplaced or malformed `<?xml?>` declaration, reserved processing-instruction targets and namespace bindings, empty or whitespace-only CDATA, and character references to surrogates, which arrive as U+FFFD (golang/go#68295, #65691, #68460, #68499, #68296, #68293, #84231).

## [2.11.0](https://github.com/gofhir/models/compare/r5/v2.10.0...r5/v2.11.0) (2026-12-20)


### Features

* the XML narrative keeps the author's XHTML and rejects ill-formed div content ([#105](https://github.com/gofhir/models/issues/105)) ([7fdb180](https://github.com/gofhir/models/commit/7fdb18014a39fea572e9ade65114eec16e7c6c36)), closes [#94](https://github.com/gofhir/models/issues/94) [#95](https://github.com/gofhir/models/issues/95) [#96](https://github.com/gofhir/models/issues/96) [#97](https://github.com/gofhir/models/issues/97) [#102](https://github.com/gofhir/models/issues/102)
* the XML reader rejects what FHIR forbids and reports what it tolerates ([#107](https://github.com/gofhir/models/issues/107)) ([4bb3b18](https://github.com/gofhir/models/commit/4bb3b18de37bd5c41c71d69ff4587fc5500ba975)), closes [#92](https://github.com/gofhir/models/issues/92) [#93](https://github.com/gofhir/models/issues/93) [#98](https://github.com/gofhir/models/issues/98) [#99](https://github.com/gofhir/models/issues/99) [#100](https://github.com/gofhir/models/issues/100) [#101](https://github.com/gofhir/models/issues/101) [#103](https://github.com/gofhir/models/issues/103)

## [2.10.0](https://github.com/gofhir/models/compare/r5/v2.9.0...r5/v2.10.0) (2026-10-14)


### Features

* the FHIRPath model names the FHIR type of System-typed elements ([#85](https://github.com/gofhir/models/issues/85)) ([8295551](https://github.com/gofhir/models/commit/82955517de7fdaf07e02f91aea1faf3fc97a375d)), closes [#84](https://github.com/gofhir/models/issues/84)

## [2.9.0](https://github.com/gofhir/models/compare/r5/v2.8.1...r5/v2.9.0) (2026-10-06)


### Features

* the FHIRPath model lists children in the definition's order ([#82](https://github.com/gofhir/models/issues/82)) ([0bfddec](https://github.com/gofhir/models/commit/0bfddec8fd59ac2f1c1c7b83d27d1dacb825f907))

## [2.8.1](https://github.com/gofhir/models/compare/r5/v2.8.0...r5/v2.8.1) (2026-09-11)


### Bug Fixes

* **docs:** make the doc.go example compile ([#78](https://github.com/gofhir/models/issues/78)) ([6781db2](https://github.com/gofhir/models/commit/6781db2f633b24d8c82965a82e1f23f99798455f))

## [2.8.0](https://github.com/gofhir/models/compare/r5/v2.7.1...r5/v2.8.0) (2026-09-09)


### Features

* **analyzer:** resolve composed ValueSets and type every required binding ([#76](https://github.com/gofhir/models/issues/76)) ([e8bea18](https://github.com/gofhir/models/commit/e8bea18f065b98532268db0860724af88d9e0f04))


### Bug Fixes

* **analyzer:** carry isSummary onto every property, not one kind of them ([#75](https://github.com/gofhir/models/issues/75)) ([25f3348](https://github.com/gofhir/models/commit/25f33488c089128967762d174622222de491eb8b))
* **xml:** stop dropping the extension of choice-type primitives ([#74](https://github.com/gofhir/models/issues/74)) ([ccb0fcb](https://github.com/gofhir/models/commit/ccb0fcbca77dbe8533055491ed7d7a1a4a4d2b0b))

## [2.7.1](https://github.com/gofhir/models/compare/r5/v2.7.0...r5/v2.7.1) (2026-09-08)


### Bug Fixes

* **xml:** keep the _field array the same length as its value array ([#73](https://github.com/gofhir/models/issues/73)) ([f395fbc](https://github.com/gofhir/models/commit/f395fbc0f61c37012c46be409a2f3d3822ed7e8a))
* **xml:** stop inventing extension slots for plain repeated primitives ([#71](https://github.com/gofhir/models/issues/71)) ([34803b0](https://github.com/gofhir/models/commit/34803b070f6c98518f56f8fb21d48d8818a9ad0b))

## [2.7.0](https://github.com/gofhir/models/compare/r5/v2.6.0...r5/v2.7.0) (2026-09-06)


### Features

* **codesystems:** drop IsValid from the enums ([0005d19](https://github.com/gofhir/models/commit/0005d192c25e359519a295aed8d96cae087c6c6c))

## [2.6.0](https://github.com/gofhir/models/compare/r5/v2.5.0...r5/v2.6.0) (2026-09-06)


### Features

* **xml:** keep resources of unknown types, as the JSON path does ([be75d74](https://github.com/gofhir/models/commit/be75d7421db4bffb3e57523352d2ec9c1600454e))

## [2.5.0](https://github.com/gofhir/models/compare/r5/v2.4.0...r5/v2.5.0) (2026-09-06)


### Features

* **codesystems:** give every enum its display, system and Coding ([036d0fa](https://github.com/gofhir/models/commit/036d0fac3343b96b26f0275c9cc69f79060d91f3))


### Bug Fixes

* stop leaking the recursion guard's type name into decode errors ([d0e5fec](https://github.com/gofhir/models/commit/d0e5fec841695bea92794f47f7156d6b6b58d3ef))

## [2.4.0](https://github.com/gofhir/models/compare/r5/v2.3.0...r5/v2.4.0) (2026-09-06)


### Features

* find extensions by URL ([18d00eb](https://github.com/gofhir/models/commit/18d00eb0927be1e804dc9ee376c6143278e98d7a))

## [2.3.0](https://github.com/gofhir/models/compare/r5/v2.2.0...r5/v2.3.0) (2026-09-06)


### Features

* **builder:** complete the builder surface — backbones and _field companions ([a6bacf9](https://github.com/gofhir/models/commit/a6bacf90932c6bad7c0dfcee64d561d3440d7bac))


### Bug Fixes

* **builder:** align an extension slot with the value it was added after ([a6bacf9](https://github.com/gofhir/models/commit/a6bacf90932c6bad7c0dfcee64d561d3440d7bac))

## [2.2.0](https://github.com/gofhir/models/compare/r5/v2.1.0...r5/v2.2.0) (2026-09-06)


### Features

* **builder:** extend the fluent builders to datatypes ([60c4550](https://github.com/gofhir/models/commit/60c4550e7f02890aeeaeb6e4fa5cfbe197f61f85))
* **builder:** make choice setters exclusive ([ac7d8ee](https://github.com/gofhir/models/commit/ac7d8ee1d04b23d4c4d3e9e89f3fdc2faa059b0c))
* **json:** keep resources of unknown types instead of failing the document ([9682c45](https://github.com/gofhir/models/commit/9682c453a0c6b68f803de3296ba008e786c35a54))


### Bug Fixes

* **builder:** drop nil resources in AddContained, and settle two hygiene items ([4c3bf61](https://github.com/gofhir/models/commit/4c3bf61912f35f04b0792e842c2026975dd2775b))
* **codegen:** apply the keyword guard to every builder, not just datatypes ([60c4550](https://github.com/gofhir/models/commit/60c4550e7f02890aeeaeb6e4fa5cfbe197f61f85))
* **json:** close three holes the review found in UnknownResource ([9682c45](https://github.com/gofhir/models/commit/9682c453a0c6b68f803de3296ba008e786c35a54))


### Code Refactoring

* **builder:** return a value from a datatype's Build, not a pointer ([60c4550](https://github.com/gofhir/models/commit/60c4550e7f02890aeeaeb6e4fa5cfbe197f61f85))

## [2.1.0](https://github.com/gofhir/models/compare/r5/v2.0.0...r5/v2.1.0) (2026-09-04)


### Features

* require Go 1.26 ([2a120cd](https://github.com/gofhir/models/commit/2a120cd46b4e08a0f78b7c069b8f96da867982b7))

## [2.0.0](https://github.com/gofhir/models/compare/r5/v1.7.0...r5/v2.0.0) (2026-09-04)


### ⚠ BREAKING CHANGES

* reject documents that were being accepted and silently misread
* **codec:** carry extensions on primitives nested in backbone elements
* **codesystems:** name enums after the binding, not the ValueSet title
* remove the functional options, as v1.6.0 said it would ([#44](https://github.com/gofhir/models/issues/44))
* **json:** close a depth-guard bypass, and stop parsing twice to dispatch ([#40](https://github.com/gofhir/models/issues/40))
* **json:** dispatch contained from one type, not 437 methods ([#39](https://github.com/gofhir/models/issues/39))
* **json:** make required complex fields pointers ([#37](https://github.com/gofhir/models/issues/37))
* **json:** emit resourceType from a zero-size marker ([#36](https://github.com/gofhir/models/issues/36))
* **json:** represent the positional null in repeating primitives ([#27](https://github.com/gofhir/models/issues/27))
* **json:** represent R5 integer64 as a string, per the specification ([#26](https://github.com/gofhir/models/issues/26))

### Features

* add Ptr/Val/First helpers and resolve the ValueSet name collision ([#20](https://github.com/gofhir/models/issues/20)) ([7135046](https://github.com/gofhir/models/commit/7135046b0c391a84011bc518083a9064d3fc6c5a))
* **codesystems:** name enums after the binding, not the ValueSet title ([f155454](https://github.com/gofhir/models/commit/f155454d3943bfe15704836d5948c0f697a57b5d))
* expose FHIR version from the generated FHIRPath model ([#11](https://github.com/gofhir/models/issues/11)) ([6930c5f](https://github.com/gofhir/models/commit/6930c5f406a011f40933f01c6af840a1f3888b1f)), closes [#10](https://github.com/gofhir/models/issues/10)
* expose whether a name resolves to a type in the FHIRPath model ([#15](https://github.com/gofhir/models/issues/15)) ([d98450a](https://github.com/gofhir/models/commit/d98450ae1ede486c92bc3b61f9416b978c546661)), closes [#14](https://github.com/gofhir/models/issues/14)
* generate FHIRPath model metadata for version-aware expression evaluation ([b280322](https://github.com/gofhir/models/commit/b280322d3c8fe45e76989ed569a1478125986bdb)), closes [#8](https://github.com/gofhir/models/issues/8)
* remove the functional options, as v1.6.0 said it would ([#44](https://github.com/gofhir/models/issues/44)) ([319c6c5](https://github.com/gofhir/models/commit/319c6c5edb7b799fb8f2625986b18d2d70f2c195))
* replace *float64 with custom Decimal type for FHIR decimal precision preservation ([1a53aee](https://github.com/gofhir/models/commit/1a53aeecdecba440ea488984fb8c067f70732f41)), closes [#6](https://github.com/gofhir/models/issues/6)
* **xml:** carry the narrative through instead of dropping it ([#34](https://github.com/gofhir/models/issues/34)) ([cd5f841](https://github.com/gofhir/models/commit/cd5f841a8c2baca861e7145778e5e762ef5cbfd7))


### Bug Fixes

* **codec:** carry extensions on primitives nested in backbone elements ([868b6f1](https://github.com/gofhir/models/commit/868b6f11617623f37e2c0125f62ed8c915d1bcd7))
* **json:** bound resource nesting depth to stop a remote DoS ([#19](https://github.com/gofhir/models/issues/19)) ([42b4003](https://github.com/gofhir/models/commit/42b4003a066be00a0434a998d123eed3b7dcfc18))
* **json:** close a depth-guard bypass, and stop parsing twice to dispatch ([#40](https://github.com/gofhir/models/issues/40)) ([3b3e6c3](https://github.com/gofhir/models/commit/3b3e6c382441229226752b0aba131d4b6a5e2cf9))
* **json:** make R5 Bundle.issues round-trip, and accept explicit null ([#25](https://github.com/gofhir/models/issues/25)) ([42c5fc8](https://github.com/gofhir/models/commit/42c5fc8ff52578b797819515bd5e84257d2ef7dd))
* **json:** make required complex fields pointers ([#37](https://github.com/gofhir/models/issues/37)) ([359aa66](https://github.com/gofhir/models/commit/359aa66540069df3fad65e58c08df87c3c298708))
* **json:** represent R5 integer64 as a string, per the specification ([#26](https://github.com/gofhir/models/issues/26)) ([b922274](https://github.com/gofhir/models/commit/b922274c9d36dae7643a1732c5feb82b128e3710))
* **json:** represent the positional null in repeating primitives ([#27](https://github.com/gofhir/models/issues/27)) ([db8d311](https://github.com/gofhir/models/commit/db8d311e58b6e87c1c077befd70c4353c7e667be))
* prevent HTML escaping in FHIR narrative text.div fields ([b543156](https://github.com/gofhir/models/commit/b543156e327ce11d92dc398f779911ba75169b41)), closes [#2](https://github.com/gofhir/models/issues/2)
* reject documents that were being accepted and silently misread ([dcd92b7](https://github.com/gofhir/models/commit/dcd92b7e0aa24b66ead42f792483b1d2bdbfc5f1))
* update all import paths to github.com/gofhir/fhir ([f97bfb1](https://github.com/gofhir/models/commit/f97bfb100ceaf780ad28202e7d87d13d25037a44))
* update all import paths to github.com/gofhir/models ([eda97a2](https://github.com/gofhir/models/commit/eda97a26f1d9db154e5488c8c00671b14d9f5395))
* **xml:** wrap resource-valued elements and keep the decoder in sync ([#21](https://github.com/gofhir/models/issues/21)) ([2ca0868](https://github.com/gofhir/models/commit/2ca0868c54f8a6ebd466794e058eac8ca43555bd))


### Performance Improvements

* build the FHIRPath model on first use ([#43](https://github.com/gofhir/models/issues/43)) ([bff2d98](https://github.com/gofhir/models/commit/bff2d98c9f54417b625c2efb8b82eb2672cfb27f))
* **json:** dispatch contained from one type, not 437 methods ([#39](https://github.com/gofhir/models/issues/39)) ([2f59314](https://github.com/gofhir/models/commit/2f593143bd2bf9f42704eed739c14509f4db21f7))
* **json:** emit resourceType from a zero-size marker ([#36](https://github.com/gofhir/models/issues/36)) ([ed5836c](https://github.com/gofhir/models/commit/ed5836c87edfe7a4338c9683f85506aad4424c39))


### Code Refactoring

* consolidate generated files and add XML deserialization ([b0b217e](https://github.com/gofhir/models/commit/b0b217e9e3990b2f075ed6df98a2f1a578ce2e29))

## [1.5.1](https://github.com/gofhir/models/compare/r5/v1.5.0...r5/v1.5.1) (2026-08-27)


### Bug Fixes

* **json:** make R5 Bundle.issues round-trip, and accept explicit null ([#25](https://github.com/gofhir/models/issues/25)) ([42c5fc8](https://github.com/gofhir/models/commit/42c5fc8ff52578b797819515bd5e84257d2ef7dd))

## [1.5.0](https://github.com/gofhir/models/compare/r5/v1.4.0...r5/v1.5.0) (2026-08-21)


### Features

* add Ptr/Val/First helpers and resolve the ValueSet name collision ([#20](https://github.com/gofhir/models/issues/20)) ([7135046](https://github.com/gofhir/models/commit/7135046b0c391a84011bc518083a9064d3fc6c5a))


### Bug Fixes

* **json:** bound resource nesting depth to stop a remote DoS ([#19](https://github.com/gofhir/models/issues/19)) ([42b4003](https://github.com/gofhir/models/commit/42b4003a066be00a0434a998d123eed3b7dcfc18))
* **xml:** wrap resource-valued elements and keep the decoder in sync ([#21](https://github.com/gofhir/models/issues/21)) ([2ca0868](https://github.com/gofhir/models/commit/2ca0868c54f8a6ebd466794e058eac8ca43555bd))

## [1.4.0](https://github.com/gofhir/models/compare/r5/v1.3.0...r5/v1.4.0) (2026-08-02)


### Features

* expose whether a name resolves to a type in the FHIRPath model ([#15](https://github.com/gofhir/models/issues/15)) ([d98450a](https://github.com/gofhir/models/commit/d98450ae1ede486c92bc3b61f9416b978c546661)), closes [#14](https://github.com/gofhir/models/issues/14)

## [1.3.0](https://github.com/gofhir/models/compare/r5/v1.2.0...r5/v1.3.0) (2026-08-01)


### Features

* expose FHIR version from the generated FHIRPath model ([#11](https://github.com/gofhir/models/issues/11)) ([6930c5f](https://github.com/gofhir/models/commit/6930c5f406a011f40933f01c6af840a1f3888b1f)), closes [#10](https://github.com/gofhir/models/issues/10)

## [1.2.0](https://github.com/gofhir/models/compare/r5/v1.1.0...r5/v1.2.0) (2026-03-01)


### Features

* generate FHIRPath model metadata for version-aware expression evaluation ([b280322](https://github.com/gofhir/models/commit/b280322d3c8fe45e76989ed569a1478125986bdb)), closes [#8](https://github.com/gofhir/models/issues/8)

## [1.1.0](https://github.com/gofhir/models/compare/r5/v1.0.3...r5/v1.1.0) (2026-02-17)


### Features

* replace *float64 with custom Decimal type for FHIR decimal precision preservation ([1a53aee](https://github.com/gofhir/models/commit/1a53aeecdecba440ea488984fb8c067f70732f41)), closes [#6](https://github.com/gofhir/models/issues/6)

## [1.0.3](https://github.com/gofhir/models/compare/r5/v1.0.2...r5/v1.0.3) (2026-02-16)


### Code Refactoring

* consolidate generated files and add XML deserialization ([b0b217e](https://github.com/gofhir/models/commit/b0b217e9e3990b2f075ed6df98a2f1a578ce2e29))

## [1.0.2](https://github.com/gofhir/models/compare/r5/v1.0.1...r5/v1.0.2) (2026-02-14)


### Bug Fixes

* prevent HTML escaping in FHIR narrative text.div fields ([b543156](https://github.com/gofhir/models/commit/b543156e327ce11d92dc398f779911ba75169b41)), closes [#2](https://github.com/gofhir/models/issues/2)
* update all import paths to github.com/gofhir/models ([eda97a2](https://github.com/gofhir/models/commit/eda97a26f1d9db154e5488c8c00671b14d9f5395))

## [1.0.1](https://github.com/gofhir/models/compare/r5/v1.0.0...r5/v1.0.1) (2026-01-24)


### Bug Fixes

* update all import paths to github.com/gofhir/models ([f97bfb1](https://github.com/gofhir/models/commit/f97bfb100ceaf780ad28202e7d87d13d25037a44))

## [0.2.0](https://github.com/robertoAraneda/gofhir/compare/r5/v0.1.0...r5/v0.2.0) (2026-01-17)


### ⚠ BREAKING CHANGES

* Package import paths have changed.

### Features

* initial release ([82ec28c](https://github.com/robertoAraneda/gofhir/commit/82ec28c30a38afb26bbf7b2503945573606da517))


### Code Refactoring

* migrate to multi-module monorepo architecture ([42ae0de](https://github.com/robertoAraneda/gofhir/commit/42ae0de8aa2f98cbe6e94fcef4736a6a0184bfb7))
