package schema_test

import (
	"reflect"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

type (
	facadeCat struct {
		PetType string `json:"pet_type" enum:"cat"`
	}
	facadeDog struct {
		PetType string `json:"pet_type" enum:"dog"`
	}
	// ItemOut is how an application names a union through the facade.
	facadeItemOut = fastapi.Union2[facadeCat, facadeDog]
	facadeIn      struct {
		Pet   facadeItemOut                            `json:"pet" discriminator:"pet_type"`
		Many  []fastapi.Union3[int, string, bool]      `json:"many"`
		Maybe *fastapi.Union2[int, string]             `json:"maybe"`
		Opt   fastapi.Opt[fastapi.Union2[int, string]] `json:"opt"`
	}
)

// TestFacadeUnionAliases checks that fastapi.UnionN are aliases of schema.UnionN:
// the same reflect type, so that Compile, the sealed interfaces and the tags work
// through the facade (docs/design/union.md §3.1).
func TestFacadeUnionAliases(t *testing.T) {
	t.Parallel()
	if reflect.TypeFor[fastapi.Union2[int, string]]() != reflect.TypeFor[schema.Union2[int, string]]() {
		t.Fatal("fastapi.Union2 is not an alias of schema.Union2")
	}
	var u facadeItemOut
	u.Set1(facadeCat{PetType: "cat"})
	if c, ok := u.Get1(); !ok || c.PetType != "cat" {
		t.Errorf("Get1 = %v, %v", c, ok)
	}
	ct, err := schema.Compile(reflect.TypeFor[facadeIn]())
	if err != nil {
		t.Fatal(err)
	}
	pet := ct.FieldByName("pet").Type
	if pet.Kind != schema.KindUnion || pet.Discriminator == nil || pet.Discriminator.Name != "pet_type" {
		t.Errorf("pet = %v / %+v", pet.Kind, pet.Discriminator)
	}
	if m := ct.FieldByName("many").Type; m.Kind != schema.KindSlice || m.Elem.Kind != schema.KindUnion || len(m.Elem.Members) != 3 {
		t.Errorf("many = %+v", m)
	}
	if p := ct.FieldByName("maybe").Type; p.Kind != schema.KindPtr || p.Elem.Kind != schema.KindUnion {
		t.Errorf("maybe = %+v", p)
	}
	if o := ct.FieldByName("opt").Type; o.Kind != schema.KindOpt || o.Elem.Kind != schema.KindUnion {
		t.Errorf("opt = %+v", o)
	}
	// All seven sizes exist.
	_ = []any{
		fastapi.Union2[int, string]{}, fastapi.Union3[int, string, bool]{}, fastapi.Union4[int, string, bool, float64]{},
		fastapi.Union5[int, string, bool, float64, []int]{}, fastapi.Union6[int, string, bool, float64, []int, map[string]int]{},
		fastapi.Union7[int, string, bool, float64, []int, map[string]int, uint8]{},
		fastapi.Union8[int, string, bool, float64, []int, map[string]int, uint8, int8]{},
	}
}
