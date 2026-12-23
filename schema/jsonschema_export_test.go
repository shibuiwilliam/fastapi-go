package schema

// withMutation is the test-only option that sets a schemaMutation (see jsonschema.go).
func withMutation(m schemaMutation) SchemaOption {
	return schemaOption(func(c *schemaConfig) { c.mut = m })
}
