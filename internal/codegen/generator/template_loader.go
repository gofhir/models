package generator

import (
	"bytes"
	"embed"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"text/template"
	"unicode"

	"github.com/gofhir/models/internal/codegen/analyzer"
)

// Kind constants for type categorization.
const (
	kindResource = "resource"
)

//go:embed templates/*.tmpl
var templatesFS embed.FS

// TemplateData holds common data for templates.
type TemplateData struct {
	PackageName string
	Version     string
	FileType    string
}

// RegistryTemplateData holds data for registry template.
type RegistryTemplateData struct {
	TemplateData
	ResourceNames []string
}

// CodeSystemsTemplateData holds data for codesystems template.
type CodeSystemsTemplateData struct {
	TemplateData
	ValueSets []ValueSetData
}

// ValueSetData holds processed value set data for templates.
type ValueSetData struct {
	Name     string
	TypeName string
	Title    string
	Codes    []CodeData
}

// CodeData holds processed code data for templates.
type CodeData struct {
	Code      string
	Display   string
	ConstName string
	// System is the CodeSystem URL. A code is not a coding without it: "male"
	// says nothing until you say which vocabulary it comes from.
	System string
}

// ResourceBuilderData holds data for a single resource builder.
type ResourceBuilderData struct {
	// IsResource is false for datatypes, which have no resourceType marker.
	IsResource bool
	Name       string
	LowerName  string
	// FHIRName is the resource type as it appears on the wire, which the
	// constructors use to populate ResourceType.
	FHIRName   string
	Properties []PropertyBuilderData
}

// PropertyBuilderData holds processed property data for builder templates.
type PropertyBuilderData struct {
	Name        string
	GoType      string
	IsArray     bool
	IsPointer   bool
	IsChoice    bool
	ElementType string // For arrays: the element type (e.g., "HumanName" from "[]HumanName")
	BaseType    string // For pointers: the base type (e.g., "string" from "*string")

	// ChoiceBase is the element name a choice belongs to — "Value" for every
	// variant of value[x]. Empty for anything that is not a choice.
	ChoiceBase string
	// ChoiceSiblings lists the field names of the other variants in the same
	// choice, so a setter can clear them. Only one variant of a choice may be
	// present, and nothing else enforces that.
	ChoiceSiblings []string
	// ChoiceLead marks the first variant of each group, which is where the shared
	// clear method is emitted. One per group rather than one per variant: with 54
	// variants on ElementDefinition.defaultValue[x], clearing inline in every
	// setter would be quadratic in generated lines.
	ChoiceLead bool
	// HasExtension marks a primitive that carries a _field companion. The
	// companion is emitted by the struct template from this flag rather than
	// existing as a property, so without it the builder could not see it and a
	// caller had to leave the chain to set one.
	HasExtension bool
	// JSONName is the wire name, used to describe the companion in its doc.
	JSONName string
}

// ResourceConsolidatedData holds data for the consolidated resource template
// (struct + backbones + JSON + XML + builder + options in a single file).
type ResourceConsolidatedData struct {
	TemplateData
	Resource  *analyzer.AnalyzedType
	Backbones []*analyzer.AnalyzedType
	Builder   ResourceBuilderData
	// BackboneBuilders mirrors Backbones. A backbone is where most of a resource's
	// data actually lives — Patient.contact, Bundle.entry, Observation.component —
	// so without these the fluent chain stopped one level in.
	BackboneBuilders []ResourceBuilderData
}

// DatatypesConsolidatedData holds data for the consolidated datatypes template
// (all datatype structs + backbone structs + XML marshal/unmarshal in a single file).
type DatatypesConsolidatedData struct {
	TemplateData
	Types     []*analyzer.AnalyzedType
	Backbones []*analyzer.AnalyzedType
	// Builders covers Types, BackboneBuilders the backbones defined inside them.
	// Every type a caller can hold gets one: an API that stops partway through
	// forces a struct literal for the rest, which is what the pointer-heavy field
	// types make awkward in the first place.
	Builders         []ResourceBuilderData
	BackboneBuilders []ResourceBuilderData
}

// sharedTemplates are parsed alongside every template, so a block used by more
// than one generated file lives in one place. The builder is the only one: it is
// emitted for resources and for datatypes, and used to be 120 lines duplicated
// between the two templates.
var sharedTemplates = []string{"builder.go.tmpl", "xml_decode.go.tmpl"}

// invokesTemplate matches a {{template "name"}} action, allowing the whitespace
// and trim markers text/template accepts. Matching a fixed string missed
// {{- template and {{ template, which would parse fine and then fail at execution
// with "no such template".
var invokesTemplate = regexp.MustCompile(`\{\{-?\s*template\s`)

func parseSharedTemplates(tmpl *template.Template, content string) (*template.Template, error) {
	// Only for templates that invoke one. The shared blocks use functions that
	// only some FuncMaps carry, so parsing them everywhere fails the templates
	// that neither need nor declare those functions.
	if !invokesTemplate.MatchString(content) {
		return tmpl, nil
	}
	for _, name := range sharedTemplates {
		content, err := templatesFS.ReadFile("templates/" + name)
		if err != nil {
			return nil, fmt.Errorf("failed to read shared template %s: %w", name, err)
		}
		if tmpl, err = tmpl.Parse(string(content)); err != nil {
			return nil, fmt.Errorf("failed to parse shared template %s: %w", name, err)
		}
	}
	return tmpl, nil
}

// loadTemplate loads a template by name from embedded files.
func loadTemplate(name string) (*template.Template, error) {
	content, err := templatesFS.ReadFile("templates/" + name)
	if err != nil {
		return nil, fmt.Errorf("failed to read template %s: %w", name, err)
	}

	tmpl, err := template.New(name).Parse(string(content))
	if err == nil {
		tmpl, err = parseSharedTemplates(tmpl, string(content))
	}
	if err != nil {
		return nil, fmt.Errorf("failed to parse template %s: %w", name, err)
	}

	return tmpl, nil
}

// executeTemplate executes a template and returns formatted Go code.
func executeTemplate(tmpl *template.Template, data interface{}) ([]byte, error) {
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return nil, fmt.Errorf("failed to execute template: %w", err)
	}

	formatted, err := format.Source(buf.Bytes())
	if err != nil {
		return buf.Bytes(), fmt.Errorf("failed to format code: %w (unformatted content available)", err)
	}

	return formatted, nil
}

// writeTemplateFile executes a template and writes to file.
func writeTemplateFile(outputPath, templateName string, data interface{}) error {
	tmpl, err := loadTemplate(templateName)
	if err != nil {
		return err
	}

	content, err := executeTemplate(tmpl, data)
	if err != nil {
		// Write unformatted content for debugging
		unformattedPath := outputPath + ".unformatted"
		if writeErr := os.WriteFile(unformattedPath, content, 0o600); writeErr != nil {
			return fmt.Errorf("%w (also failed to write debug file: %v)", err, writeErr)
		}
		return fmt.Errorf("%w (saved to %s)", err, unformattedPath)
	}

	return os.WriteFile(outputPath, content, 0o600)
}

// resourceNames is the sorted list of the generated resources.
func (c *CodeGen) resourceNames() []string {
	var names []string
	for _, t := range c.types {
		if t.Kind == kindResource {
			names = append(names, t.Name)
		}
	}
	sort.Strings(names)
	return names
}

// generateRegistryFromTemplate generates registry.go using template.
func (c *CodeGen) generateRegistryFromTemplate() error {
	resourceNames := c.resourceNames()

	data := RegistryTemplateData{
		TemplateData: TemplateData{
			PackageName: c.config.PackageName,
			Version:     strings.ToUpper(c.config.Version),
			FileType:    "registry",
		},
		ResourceNames: resourceNames,
	}

	path := filepath.Join(c.config.OutputDir, "registry.go")
	return writeTemplateFile(path, "registry.go.tmpl", data)
}

// generateInterfacesFromTemplate generates interfaces.go using template.
func (c *CodeGen) generateInterfacesFromTemplate() error {
	data := TemplateData{
		PackageName: c.config.PackageName,
		Version:     strings.ToUpper(c.config.Version),
		FileType:    "interfaces",
	}

	path := filepath.Join(c.config.OutputDir, "interfaces.go")
	return writeTemplateFile(path, "interfaces.go.tmpl", data)
}

// generateMarshalFromTemplate generates marshal.go using template.
//
// This file used to be hand-written and copied into each version by hand, which
// is how r4b and r5 ended up without doc.go and helpers/ at all. Anything shared
// across versions belongs in a template, or the next version silently ships
// without it.
func (c *CodeGen) generateMarshalFromTemplate() error {
	data := TemplateData{
		PackageName: c.config.PackageName,
		Version:     strings.ToUpper(c.config.Version),
		FileType:    "marshal",
	}

	path := filepath.Join(c.config.OutputDir, "marshal.go")
	return writeTemplateFile(path, "marshal.go.tmpl", data)
}

// DocTemplateData holds data for the package documentation template.
type DocTemplateData struct {
	TemplateData
	FHIRVersion string
}

// generateDocFromTemplate generates doc.go using template.
func (c *CodeGen) generateDocFromTemplate() error {
	data := DocTemplateData{
		TemplateData: TemplateData{
			PackageName: c.config.PackageName,
			Version:     strings.ToUpper(c.config.Version),
			FileType:    "doc",
		},
		FHIRVersion: c.fhirVersion,
	}

	path := filepath.Join(c.config.OutputDir, "doc.go")
	return writeTemplateFile(path, "doc.go.tmpl", data)
}

// usesInteger64 reports whether any analyzed property is a FHIR integer64.
//
// The type was introduced in R5, so r4 and r4b must not carry it: exporting a
// primitive that does not exist in those releases would be its own kind of wrong.
func (c *CodeGen) usesInteger64() bool {
	for _, t := range c.types {
		for _, prop := range t.Properties {
			if prop.FHIRType == "integer64" {
				return true
			}
		}
		for _, bb := range t.BackboneTypes {
			for _, prop := range bb.Properties {
				if prop.FHIRType == "integer64" {
					return true
				}
			}
		}
	}
	return false
}

// generateInteger64FromTemplate generates integer64.go using template.
func (c *CodeGen) generateInteger64FromTemplate() error {
	if !c.usesInteger64() {
		return nil
	}
	data := TemplateData{
		PackageName: c.config.PackageName,
		Version:     strings.ToUpper(c.config.Version),
		FileType:    "integer64",
	}

	path := filepath.Join(c.config.OutputDir, "integer64.go")
	return writeTemplateFile(path, "integer64.go.tmpl", data)
}

// generateHelpersFromTemplate generates helpers.go using template.
func (c *CodeGen) generateHelpersFromTemplate() error {
	data := TemplateData{
		PackageName: c.config.PackageName,
		Version:     strings.ToUpper(c.config.Version),
		FileType:    "helpers",
	}

	path := filepath.Join(c.config.OutputDir, "helpers.go")
	return writeTemplateFile(path, "helpers.go.tmpl", data)
}

// generateCodeSystemsFromTemplate generates codesystems.go using template.
func (c *CodeGen) generateCodeSystemsFromTemplate() error {
	if c.analyzer == nil || len(c.analyzer.UsedBindings) == 0 {
		return nil
	}

	// Collect and sort used value sets
	valueSetURLs := make([]string, 0, len(c.analyzer.UsedBindings))
	for url := range c.analyzer.UsedBindings {
		valueSetURLs = append(valueSetURLs, url)
	}
	sort.Strings(valueSetURLs)

	// Track generated type names to avoid duplicates
	// Go type name -> the ValueSet URL that claimed it, so a collision can name
	// both sides in its error.
	generatedTypes := make(map[string]string)
	valueSets := make([]ValueSetData, 0, len(valueSetURLs))

	// A binding may reference the same ValueSet with and without a |version
	// suffix, and several elements may share one ValueSet. Deduplicate on the
	// resolved ValueSet before looking for collisions, or the same URL reports a
	// collision with itself — which is what the `continue` this replaced was
	// quietly handling alongside the real bug.
	seenValueSets := make(map[string]bool, len(valueSetURLs))

	for _, url := range valueSetURLs {
		vs := c.valueSets.Get(url)
		if vs == nil {
			continue
		}
		if seenValueSets[vs.URL] {
			continue
		}
		seenValueSets[vs.URL] = true

		typeName := c.analyzer.ValueSetTypeName(vs.URL, vs.Name)
		if previous, taken := generatedTypes[typeName]; taken {
			// Dropping the second ValueSet silently is what made Medication.status
			// resolve to MedicationStatement's codes: the analyzer had already
			// bound its fields to this type name, so the fields survived while
			// their codes did not.
			return fmt.Errorf(
				"two ValueSets map to the Go type %s:\n  %s\n  %s\n"+
					"FHIR names are not unique. Add an override for one of these URLs to "+
					"valueSetCollisionOverrides in internal/codegen/analyzer/analyzer.go",
				typeName, previous, vs.URL)
		}
		generatedTypes[typeName] = vs.URL

		vsData := ValueSetData{
			Name:     vs.Name,
			TypeName: typeName,
			Title:    vs.Title,
			Codes:    make([]CodeData, 0, len(vs.Codes)),
		}

		for _, code := range vs.Codes {
			vsData.Codes = append(vsData.Codes, CodeData{
				Code: code.Code,
				// The display goes into a // comment, and some of them span
				// several lines: iana-link-relations has "…records, documents, or
				// other\n materials of historical interest." A comment broken
				// across lines without a second // is not Go, and generation
				// failed outright the first time that ValueSet became an enum.
				Display:   strings.Join(strings.Fields(code.Display), " "),
				ConstName: toPascalCaseCode(code.Code),
				System:    code.System,
			})
		}

		valueSets = append(valueSets, vsData)
	}

	data := CodeSystemsTemplateData{
		TemplateData: TemplateData{
			PackageName: c.config.PackageName,
			Version:     strings.ToUpper(c.config.Version),
			FileType:    "codesystems",
		},
		ValueSets: valueSets,
	}

	path := filepath.Join(c.config.OutputDir, "codesystems.go")
	return writeTemplateFile(path, "codesystems.go.tmpl", data)
}

// toLowerFirstChar converts the first character to lowercase.
func toLowerFirstChar(s string) string {
	if s == "" {
		return ""
	}
	runes := []rune(s)
	runes[0] = unicode.ToLower(runes[0])
	return string(runes)
}

// SummaryTemplateData holds data for summary template.
type SummaryTemplateData struct {
	TemplateData
	Resources []ResourceSummaryData
}

// ResourceSummaryData holds summary field data for a resource.
type ResourceSummaryData struct {
	Name          string
	SummaryFields []string
}

// generateSummaryFromTemplate generates summary.go using template.
func (c *CodeGen) generateSummaryFromTemplate() error {
	resources := make([]ResourceSummaryData, 0)

	for _, t := range c.types {
		if t.Kind != kindResource {
			continue
		}

		summaryFields := make([]string, 0)
		for _, prop := range t.Properties {
			if prop.IsSummary {
				summaryFields = append(summaryFields, prop.JSONName)
			}
		}

		// Only include resources that have summary fields
		if len(summaryFields) > 0 {
			sort.Strings(summaryFields)
			resources = append(resources, ResourceSummaryData{
				Name:          t.Name,
				SummaryFields: summaryFields,
			})
		}
	}

	sort.Slice(resources, func(i, j int) bool {
		return resources[i].Name < resources[j].Name
	})

	data := SummaryTemplateData{
		TemplateData: TemplateData{
			PackageName: c.config.PackageName,
			Version:     strings.ToUpper(c.config.Version),
			FileType:    "summary",
		},
		Resources: resources,
	}

	path := filepath.Join(c.config.OutputDir, "summary.go")
	return writeTemplateFile(path, "summary.go.tmpl", data)
}

// goKeywords are the identifiers a builder's field cannot be named.
//
// Lower-casing the type name is fine for every resource, but Range is a datatype
// and "range" is reserved — the generated struct did not compile. Only Range
// collides today, in all three versions.
var goKeywords = map[string]bool{
	"break": true, "case": true, "chan": true, "const": true, "continue": true,
	"default": true, "defer": true, "else": true, "fallthrough": true, "for": true,
	"func": true, "go": true, "goto": true, "if": true, "import": true,
	"interface": true, "map": true, "package": true, "range": true, "return": true,
	"select": true, "struct": true, "switch": true, "type": true, "var": true,
}

// buildDatatypeBuilderData is buildResourceBuilderData for a datatype: the same
// data with IsResource cleared, since a datatype has no resourceType marker.
func buildDatatypeBuilderData(t *analyzer.AnalyzedType) ResourceBuilderData {
	data := buildResourceBuilderData(t)
	data.IsResource = false
	return data
}

// buildResourceBuilderData converts an AnalyzedType to ResourceBuilderData.
func buildResourceBuilderData(t *analyzer.AnalyzedType) ResourceBuilderData {
	lower := toLowerFirstChar(t.Name)
	if goKeywords[lower] {
		// Range lower-cases to "range". No resource name collides today, but the
		// guard belongs on the language rather than on the one type that happens
		// to hit it, and both builders come through here.
		lower += "Value"
	}
	resource := ResourceBuilderData{
		IsResource: true,
		Name:       t.Name,
		LowerName:  lower,
		FHIRName:   t.FHIRName,
		Properties: make([]PropertyBuilderData, 0, len(t.Properties)),
	}

	seenChoice := make(map[string]bool)
	for _, prop := range t.Properties {
		propData := PropertyBuilderData{
			Name:      prop.Name,
			GoType:    prop.GoType,
			IsArray:   prop.IsArray,
			IsPointer: prop.IsPointer,
			IsChoice:  prop.IsChoice,
		}
		propData.HasExtension = prop.HasExtension && !prop.IsChoice
		propData.JSONName = prop.JSONName

		if prop.IsChoice && prop.ChoiceBaseName != "" {
			propData.ChoiceBase = strings.ToUpper(prop.ChoiceBaseName[:1]) + prop.ChoiceBaseName[1:]

			// Field names present on the type, so an Ext companion is only listed
			// when one was actually generated.
			present := make(map[string]bool, len(t.Properties))
			for _, other := range t.Properties {
				present[other.Name] = true
			}
			for _, other := range t.Properties {
				if !other.IsChoice || other.ChoiceBaseName != prop.ChoiceBaseName || other.Name == prop.Name {
					continue
				}
				propData.ChoiceSiblings = append(propData.ChoiceSiblings, other.Name)
				// The _field companion of a primitive variant is a separate
				// property and is not itself marked as a choice, so it has to be
				// picked up by name. Leaving it behind would strand a _valueString
				// beside a valueBoolean.
				if ext := other.Name + "Ext"; present[ext] {
					propData.ChoiceSiblings = append(propData.ChoiceSiblings, ext)
				}
			}
			propData.ChoiceLead = !seenChoice[prop.ChoiceBaseName]
			seenChoice[prop.ChoiceBaseName] = true
		}

		if prop.IsArray {
			propData.ElementType = strings.TrimPrefix(prop.GoType, "[]")
		}
		if prop.IsPointer {
			propData.BaseType = strings.TrimPrefix(prop.GoType, "*")
		}

		resource.Properties = append(resource.Properties, propData)
	}

	return resource
}

// ============================================================================
// XML Serialization Generation
// ============================================================================

// xmlPrimitiveEncodeFunc maps a base Go type to the XML primitive encoding function name.
func xmlPrimitiveEncodeFunc(baseType string) string {
	switch baseType {
	case "Integer64":
		return "xmlEncodePrimitiveInteger64"
	case "string":
		return "xmlEncodePrimitiveString"
	case "bool":
		return "xmlEncodePrimitiveBool"
	case "int":
		return "xmlEncodePrimitiveInt"
	case "int64":
		return "xmlEncodePrimitiveInt64"
	case "uint32":
		return "xmlEncodePrimitiveUint32"
	case "Decimal":
		return "xmlEncodePrimitiveDecimal"
	default:
		// Custom code type (e.g., *AdministrativeGender, *NarrativeStatus)
		return "xmlEncodePrimitiveCode"
	}
}

// xmlPrimitiveArrayEncodeFunc maps a base element Go type to the XML array encoding function name.
func xmlPrimitiveArrayEncodeFunc(elemType string) string {
	switch elemType {
	case "Integer64":
		return "xmlEncodePrimitiveInteger64Array"
	case "string":
		return "xmlEncodePrimitiveStringArray"
	case "bool":
		return "xmlEncodePrimitiveBoolArray"
	case "int":
		return "xmlEncodePrimitiveIntArray"
	case "int64":
		return "xmlEncodePrimitiveInt64Array"
	case "uint32":
		return "xmlEncodePrimitiveUint32Array"
	case "Decimal":
		return "xmlEncodePrimitiveDecimalArray"
	default:
		// Custom code type array (e.g., []ReferenceHandlingPolicy)
		return "xmlEncodePrimitiveCodeArray"
	}
}

// xmlPrimitiveDecodeFunc maps a base Go type to the XML primitive decoding function name.
func xmlPrimitiveDecodeFunc(baseType string) string {
	switch baseType {
	case "Integer64":
		return "xmlDecodePrimitiveInteger64"
	case "string":
		return "xmlDecodePrimitiveString"
	case "bool":
		return "xmlDecodePrimitiveBool"
	case "int":
		return "xmlDecodePrimitiveInt"
	case "int64":
		return "xmlDecodePrimitiveInt64"
	case "uint32":
		return "xmlDecodePrimitiveUint32"
	case "Decimal":
		return "xmlDecodePrimitiveDecimal"
	default:
		// Custom code type (e.g., *AdministrativeGender)
		return "xmlDecodePrimitiveCode[" + baseType + "]"
	}
}

// xmlTemplateFuncMap returns template functions used by XML templates.
func xmlTemplateFuncMap() template.FuncMap {
	return template.FuncMap{
		// isExtField detects _field extension companion properties (e.g., "_birthDate").
		"isExtField": func(prop analyzer.AnalyzedProperty) bool {
			return strings.HasPrefix(prop.JSONName, "_")
		},

		// xmlPrimitiveFunc maps a Go type to the XML primitive encoding function name.
		"xmlPrimitiveFunc": func(goType string) string {
			return xmlPrimitiveEncodeFunc(strings.TrimPrefix(goType, "*"))
		},

		// extFieldRef returns the extension companion field reference (e.g., "r.BirthDateExt")
		// or "nil" if no extension companion exists.
		//
		// Choice variants used to return "nil" here, which dropped their extension
		// on the XML path while JSON kept it. The companion does exist for them —
		// analyzeChoiceType emits "<Name>Ext" as a property of its own rather than
		// letting the struct template derive it from HasExtension — so there was
		// never a missing field to guard against. An array choice would be the one
		// real gap, since that companion is emitted as *Element and not []*Element,
		// but no such element exists in R4, R4B or R5: the decode templates skip
		// array choices, and their site count matches the builder's exactly.
		"extFieldRef": func(receiver string, prop analyzer.AnalyzedProperty) string {
			if !prop.HasExtension || (prop.IsChoice && prop.IsArray) {
				return "nil"
			}
			return fmt.Sprintf("%s.%sExt", receiver, prop.Name)
		},

		// hasXMLAttr reports whether the definition writes any property of the type
		// as an XML attribute.
		"hasXMLAttr": func(t *analyzer.AnalyzedType) bool {
			for _, prop := range t.Properties {
				if prop.XMLAttr {
					return true
				}
			}
			return false
		},

		// xhtmlChildName is the element of the type whose type is xhtml, or "".
		"xhtmlChildName": func(t *analyzer.AnalyzedType) string {
			for _, prop := range t.Properties {
				if prop.FHIRType == fhirTypeXHTML && !prop.IsArray {
					return prop.JSONName
				}
			}
			return ""
		},

		// unwrappedResourceField is the Resource-typed element a type that is not a
		// resource also reads without its wrapper, which this library used to write,
		// or nil.
		"unwrappedResourceField": func(t *analyzer.AnalyzedType) *analyzer.AnalyzedProperty {
			if t.Kind == "resource" {
				return nil
			}
			for i := range t.Properties {
				if t.Properties[i].GoType == fhirTypeResource {
					return &t.Properties[i]
				}
			}
			return nil
		},

		// hasXHTML reports whether a type has a scalar element of FHIR type
		// xhtml, as the StructureDefinition says (element type code "xhtml").
		// Those types are written through a buffer so the xhtml goes out verbatim.
		"hasXHTML": func(t *analyzer.AnalyzedType) bool {
			for _, prop := range t.Properties {
				if prop.FHIRType == fhirTypeXHTML && !prop.IsArray {
					return true
				}
			}
			return false
		},

		// xmlPrimitiveArrayFunc maps a Go array type to the XML primitive array encoding function name.
		"xmlPrimitiveArrayFunc": func(goType string) string {
			// "[]*string" -> "string": repeating primitives are slices of
			// pointers now, so the element type needs dereferencing before the
			// helper is chosen by base type.
			elem := strings.TrimPrefix(strings.TrimPrefix(goType, "[]"), "*")
			return xmlPrimitiveArrayEncodeFunc(elem)
		},

		// xmlPrimitiveDecodeFunc maps a Go type to the XML primitive decode function name.
		"xmlPrimitiveDecodeFunc": func(goType string) string {
			return xmlPrimitiveDecodeFunc(strings.TrimPrefix(goType, "*"))
		},

		// elemType extracts the element type from a slice type: "[]Foo" -> "Foo"
		// elemType extracts the element type from a slice type, dropping the
		// pointer that repeating primitives now carry: "[]*string" -> "string".
		// Callers use it to pick a helper by base type, so the pointer is noise.
		"elemType": func(goType string) string {
			return strings.TrimPrefix(strings.TrimPrefix(goType, "[]"), "*")
		},

		// hasPrefix reports whether s starts with prefix.
		"hasPrefix": strings.HasPrefix,

		// derefType extracts the base type from a pointer type: "*Foo" -> "Foo"
		"derefType": func(goType string) string {
			return strings.TrimPrefix(goType, "*")
		},

		// hasResourceField checks whether any property of a type has GoType "Resource".
		"hasResourceField": func(t *analyzer.AnalyzedType) bool {
			for _, prop := range t.Properties {
				if prop.GoType == fhirTypeResource {
					return true
				}
			}
			return false
		},

		// resourceFieldJSONName returns the wire name of the first Resource-typed
		// property, which is the wrapper element FHIR XML expects around it.
		"resourceFieldJSONName": func(t *analyzer.AnalyzedType) string {
			for _, prop := range t.Properties {
				if prop.GoType == fhirTypeResource {
					return prop.JSONName
				}
			}
			return ""
		},

		// resourceFieldName returns the Go field name of the first Resource-typed property.
		"resourceFieldName": func(t *analyzer.AnalyzedType) string {
			for _, prop := range t.Properties {
				if prop.GoType == fhirTypeResource {
					return prop.Name
				}
			}
			return ""
		},
	}
}

// loadTemplateWithFuncs loads a template with custom functions.
func loadTemplateWithFuncs(name string, funcMap template.FuncMap) (*template.Template, error) {
	content, err := templatesFS.ReadFile("templates/" + name)
	if err != nil {
		return nil, fmt.Errorf("failed to read template %s: %w", name, err)
	}

	tmpl, err := template.New(name).Funcs(funcMap).Parse(string(content))
	if err == nil {
		tmpl, err = parseSharedTemplates(tmpl, string(content))
	}
	if err != nil {
		return nil, fmt.Errorf("failed to parse template %s: %w", name, err)
	}

	return tmpl, nil
}

// writeXMLTemplateFile executes an XML template with FuncMap and writes to file.
func writeXMLTemplateFile(outputPath, templateName string, data interface{}) error {
	tmpl, err := loadTemplateWithFuncs(templateName, xmlTemplateFuncMap())
	if err != nil {
		return err
	}

	content, err := executeTemplate(tmpl, data)
	if err != nil {
		// Write unformatted content for debugging
		unformattedPath := outputPath + ".unformatted"
		if writeErr := os.WriteFile(unformattedPath, content, 0o600); writeErr != nil {
			return fmt.Errorf("%w (also failed to write debug file: %v)", err, writeErr)
		}
		return fmt.Errorf("%w (saved to %s)", err, unformattedPath)
	}

	return os.WriteFile(outputPath, content, 0o600)
}

// XMLHelpersTemplateData holds data for the XML helpers template.
type XMLHelpersTemplateData struct {
	TemplateData
	// UsesInteger64 gates the integer64 helpers, since the type only exists in
	// releases that define the primitive.
	UsesInteger64 bool
	// ResourceNames are the generated resources, which the writer tells apart from
	// a type of the caller that embeds one.
	ResourceNames []string
	// XMLNames are what the definitions say about how elements are written; see
	// xmlNames.
	XMLNames
}

// generateXMLHelpers generates xml_helpers.go from template.
func (c *CodeGen) generateXMLHelpers() error {
	names, err := c.xmlNames()
	if err != nil {
		return err
	}
	data := XMLHelpersTemplateData{
		TemplateData: TemplateData{
			PackageName: c.config.PackageName,
			Version:     strings.ToUpper(c.config.Version),
			FileType:    "xml_helpers",
		},
		UsesInteger64: c.usesInteger64(),
		XMLNames:      names,
		ResourceNames: c.resourceNames(),
	}

	path := filepath.Join(c.config.OutputDir, "xml_helpers.go")
	return writeTemplateFile(path, "xml_helpers.go.tmpl", data)
}

// generateDecimalType generates decimal.go from template.
func (c *CodeGen) generateDecimalType() error {
	data := TemplateData{
		PackageName: c.config.PackageName,
		Version:     strings.ToUpper(c.config.Version),
		FileType:    "decimal",
	}

	path := filepath.Join(c.config.OutputDir, "decimal.go")
	return writeTemplateFile(path, "decimal.go.tmpl", data)
}

// ============================================================================
// Consolidated File Generation
// ============================================================================

// generateResourcesConsolidated generates one file per resource containing:
// struct + backbones + JSON marshal/unmarshal + XML marshal/unmarshal.
func (c *CodeGen) generateResourcesConsolidated() error {
	for _, t := range c.types {
		if t.Kind != kindResource {
			continue
		}

		var backbones []*analyzer.AnalyzedType
		if len(t.BackboneTypes) > 0 {
			backbones = make([]*analyzer.AnalyzedType, len(t.BackboneTypes))
			copy(backbones, t.BackboneTypes)
			sort.Slice(backbones, func(i, j int) bool {
				return backbones[i].Name < backbones[j].Name
			})
		}

		data := ResourceConsolidatedData{
			TemplateData: TemplateData{
				PackageName: c.config.PackageName,
				Version:     strings.ToUpper(c.config.Version),
				FileType:    "resource_consolidated",
			},
			Resource:  t,
			Backbones: backbones,
			Builder:   buildResourceBuilderData(t),
		}
		for _, bb := range backbones {
			data.BackboneBuilders = append(data.BackboneBuilders, buildDatatypeBuilderData(bb))
		}

		filename := fmt.Sprintf("resource_%s.go", strings.ToLower(t.Name))
		path := filepath.Join(c.config.OutputDir, filename)

		if err := writeXMLTemplateFile(path, "resource_consolidated.go.tmpl", data); err != nil {
			return fmt.Errorf("failed to generate %s: %w", filename, err)
		}
	}

	return nil
}

// generateDatatypesConsolidated generates a single file with all datatypes,
// their backbone elements, and all XML marshal/unmarshal methods.
func (c *CodeGen) generateDatatypesConsolidated() error {
	allTypes := make([]*analyzer.AnalyzedType, 0, len(c.types))
	var allBackbones []*analyzer.AnalyzedType

	// Collect base types first (Element, BackboneElement)
	for _, t := range c.types {
		if t.Name == fhirTypeElement || t.Name == "BackboneElement" {
			allTypes = append(allTypes, t)
		}
	}

	// Collect all other datatypes and their backbones
	for _, t := range c.types {
		if t.Kind != "datatype" && t.Kind != "primitive" && t.Kind != "backbone" {
			continue
		}
		if t.Name == fhirTypeElement || t.Name == "BackboneElement" {
			continue
		}

		allTypes = append(allTypes, t)

		if len(t.BackboneTypes) > 0 {
			allBackbones = append(allBackbones, t.BackboneTypes...)
		}
	}

	sort.Slice(allBackbones, func(i, j int) bool {
		return allBackbones[i].Name < allBackbones[j].Name
	})

	data := DatatypesConsolidatedData{
		TemplateData: TemplateData{
			PackageName: c.config.PackageName,
			Version:     strings.ToUpper(c.config.Version),
			FileType:    "datatypes_consolidated",
		},
		Types:     allTypes,
		Backbones: allBackbones,
	}
	for _, t := range allTypes {
		data.Builders = append(data.Builders, buildDatatypeBuilderData(t))
	}
	for _, t := range allBackbones {
		data.BackboneBuilders = append(data.BackboneBuilders, buildDatatypeBuilderData(t))
	}

	path := filepath.Join(c.config.OutputDir, "datatypes.go")
	return writeXMLTemplateFile(path, "datatypes_consolidated.go.tmpl", data)
}
