package generator

// FHIR type names the generator compares against. They are the codes of the base
// types in the StructureDefinitions, not element names, so they are the same in
// R4, R4B and R5.
const (
	fhirTypeElement  = "Element"
	fhirTypeResource = "Resource"
	fhirTypeXHTML    = "xhtml"
)
