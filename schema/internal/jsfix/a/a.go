// Package a and its sibling b hold two types with the same name, for the tests of
// the JSON Schema naming in the parent package. Nothing else uses them.
package a

// Item is a test fixture.
type Item struct {
	X int `json:"x"`
}
