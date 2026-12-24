package graphql

import "testing"

// Description and TypeName return named types (DocOption, NameOption) that still
// satisfy the option interfaces they are accepted as.
func TestDescriptionAndTypeNameReturnNamedOptions(t *testing.T) {
	asDoc := func(o DocOption) DocOption { return o }
	asName := func(o NameOption) NameOption { return o }

	doc := asDoc(Description("d"))
	var _ FieldOption = doc
	var _ TypeOption = doc
	var _ AbstractOption = doc
	var _ SchemaOption = doc

	name := asName(TypeName("N"))
	var _ TypeOption = name
	var _ AbstractOption = name
}
