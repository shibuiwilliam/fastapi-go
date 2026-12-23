package depgraph

import (
	"reflect"

	"github.com/shibuiwilliam/fastapi-go/internal/params"
)

// paramsDependantOf analyses T, as package core does for a route's input.
func paramsDependantOf[T any]() (*params.Dependant, error) {
	return params.DependantOf(reflect.TypeFor[T]())
}
