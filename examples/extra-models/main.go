// Command extra-models ports the FastAPI tutorial page "Extra Models"
// (docs/en/docs/tutorial/extra-models.md, docs_src/extra_models/tutorial00x.py).
//
// Every Python tutorial file is one app constructor here; tutorials maps the
// tutorial number to it. The golden files compare each app with the real FastAPI
// (compat/cases/extra-models/NNN, see main_test.go).
//
// EmailStr has no Go counterpart: the email fields are strings with
// format:"email" (the OpenAPI schema is the same) and are not validated, so the
// requests with an invalid email are marked as known differences in the
// scenarios. Tutorial 003 (response_model=PlaneItem | CarItem) needs a union
// response model, which is not available yet, so it is blocked. A Go map has no
// insertion order, so the keys of tutorial 005's dict[str, float] come out
// sorted.
//
//	go run ./examples/extra-models
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// UserIn, UserOut and UserInDB are the three models of tutorial 001.
type UserIn struct {
	Username string  `json:"username"`
	Password string  `json:"password"`
	Email    string  `json:"email" format:"email"`
	FullName *string `json:"full_name"`
}

// UserOut is UserIn without the password.
type UserOut struct {
	Username string  `json:"username"`
	Email    string  `json:"email" format:"email"`
	FullName *string `json:"full_name"`
}

// UserInDB stores the hashed password instead of the password.
type UserInDB struct {
	Username       string  `json:"username"`
	HashedPassword string  `json:"hashed_password"`
	Email          string  `json:"email" format:"email"`
	FullName       *string `json:"full_name"`
}

func fakePasswordHasher(rawPassword string) string { return "supersecret" + rawPassword }

// fakeSaveUser is
//
//	user_in_db = UserInDB(**user_in.model_dump(), hashed_password=hashed_password)
func fakeSaveUser(userIn UserIn) UserInDB {
	return UserInDB{
		Username:       userIn.Username,
		HashedPassword: fakePasswordHasher(userIn.Password),
		Email:          userIn.Email,
		FullName:       userIn.FullName,
	}
}

// tutorial001: response_model=UserOut while the handler returns a UserInDB.
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/user/", func(ctx context.Context, in struct {
		UserIn UserIn `body:""`
	}) (any, error) {
		return fakeSaveUser(in.UserIn), nil
	}, fastapi.Name("create_user"), fastapi.ResponseModel[UserOut]())
	return app
}

// tutorial002: the same models by inheritance: UserBase is embedded, so its
// members come first (as in a pydantic subclass).
func tutorial002() *fastapi.App {
	type UserBase struct {
		Username string  `json:"username"`
		Email    string  `json:"email" format:"email"`
		FullName *string `json:"full_name"`
	}
	type UserIn struct {
		UserBase
		Password string `json:"password"`
	}
	type UserOut struct {
		UserBase
	}
	type UserInDB struct {
		UserBase
		HashedPassword string `json:"hashed_password"`
	}
	app := fastapi.New()
	fastapi.Post(app, "/user/", func(ctx context.Context, in struct {
		UserIn UserIn `body:""`
	}) (any, error) {
		return UserInDB{in.UserIn.UserBase, fakePasswordHasher(in.UserIn.Password)}, nil
	}, fastapi.Name("create_user"), fastapi.ResponseModel[UserOut]())
	return app
}

// tutorial004: response_model=list[Item].
func tutorial004() *fastapi.App {
	type Item struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	items := []Item{
		{"Foo", "There comes my hero"},
		{"Red", "It's my aeroplane"},
	}
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, _ struct{}) ([]Item, error) {
		return items, nil
	}, fastapi.Name("read_items"))
	return app
}

// tutorial005: response_model=dict[str, float].
func tutorial005() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/keyword-weights/", func(ctx context.Context, _ struct{}) (map[string]float64, error) {
		// A *schema.Object keeps the order but is a response model "Object" in the
		// OpenAPI schema, and ResponseModel[map[string]float64] converts it to a
		// map again: a dict[str, float] response model cannot keep insertion order.
		return map[string]float64{"foo": 2.3, "bar": 3.4}, nil
	}, fastapi.Name("read_keyword_weights"))
	return app
}

var tutorials = map[string]func() *fastapi.App{
	"001": tutorial001, "002": tutorial002, "004": tutorial004, "005": tutorial005,
}

// blocked lists the golden cases that cannot be ported yet, with the reason.
var blocked = map[string]string{
	"003": "response_model=PlaneItem | CarItem needs a union response model (schema.UnionN has no decoder yet, P1-19)",
}

func main() {
	uvicorn.Main(tutorial002())
}
