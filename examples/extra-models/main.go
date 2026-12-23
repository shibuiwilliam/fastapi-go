// Command extra-models ports the FastAPI tutorial page "Extra Models"
// (docs/en/docs/tutorial/extra-models.md, docs_src/extra_models/tutorial00x.py).
//
// Every Python tutorial file is one app constructor here; tutorials maps the
// tutorial number to it. The golden files compare each app with the real FastAPI
// (compat/cases/extra-models/NNN, see main_test.go).
//
// EmailStr is fastapi.Email. Tutorial 003 (response_model=PlaneItem | CarItem) is
// ResponseModel[Union2[PlaneItem, CarItem]]: the dict the handler returns is
// validated against the union (smart mode picks the member that fits). A Go map
// has no insertion order, so the keys of tutorial 005's dict[str, float] come out
// sorted.
//
//	go run ./examples/extra-models
package main

import (
	"context"
	"fmt"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// UserIn, UserOut and UserInDB are the three models of tutorial 001.
//
//docs:start models
type UserIn struct {
	Username string        `json:"username"`
	Password string        `json:"password"`
	Email    fastapi.Email `json:"email"`
	FullName *string       `json:"full_name"`
}

// UserOut is UserIn without the password.
type UserOut struct {
	Username string        `json:"username"`
	Email    fastapi.Email `json:"email"`
	FullName *string       `json:"full_name"`
}

// UserInDB stores the hashed password instead of the password.
type UserInDB struct {
	Username       string        `json:"username"`
	HashedPassword string        `json:"hashed_password"`
	Email          fastapi.Email `json:"email"`
	FullName       *string       `json:"full_name"`
}

//docs:end models

//docs:start hasher
func fakePasswordHasher(rawPassword string) string { return "supersecret" + rawPassword }

//docs:end hasher

// fakeSaveUser is
//
//	user_in_db = UserInDB(**user_in.model_dump(), hashed_password=hashed_password)
//
//docs:start save-user
func fakeSaveUser(userIn UserIn) UserInDB {
	return UserInDB{
		Username:       userIn.Username,
		HashedPassword: fakePasswordHasher(userIn.Password),
		Email:          userIn.Email,
		FullName:       userIn.FullName,
	}
}

//docs:end save-user

// tutorial001: response_model=UserOut while the handler returns a UserInDB.
func tutorial001() *fastapi.App {
	app := fastapi.New()
	//docs:start route
	fastapi.Post(app, "/user/", func(ctx context.Context, in struct {
		UserIn UserIn `body:""`
	}) (any, error) {
		return fakeSaveUser(in.UserIn), nil
	}, fastapi.Name("create_user"), fastapi.ResponseModel[UserOut]())
	//docs:end route
	return app
}

// tutorial002: the same models by inheritance: UserBase is embedded, so its
// members come first (as in a pydantic subclass).
func tutorial002() *fastapi.App {
	//docs:start embedded
	type UserBase struct {
		Username string        `json:"username"`
		Email    fastapi.Email `json:"email"`
		FullName *string       `json:"full_name"`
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
	//docs:end embedded
	return app
}

// tutorial003: response_model=PlaneItem | CarItem. The handler returns the dict
// items[item_id] (a KeyError, a 500, for an unknown id); the response model is a
// union, so the dict is validated against both models and the one that fits is
// written.
//
//	class BaseItem(BaseModel):
//	    description: str
//	    type: str
//
//	class CarItem(BaseItem):
//	    type: str = "car"
//
//	class PlaneItem(BaseItem):
//	    type: str = "plane"
//	    size: int
func tutorial003() *fastapi.App {
	//docs:start union-models
	type CarItem struct {
		Description string `json:"description"`
		Type        string `json:"type" default:"car"`
	}
	type PlaneItem struct {
		Description string `json:"description"`
		Type        string `json:"type" default:"plane"`
		Size        int    `json:"size"`
	}
	//docs:end union-models
	items := map[string]map[string]any{
		"item1": {"description": "All my friends drive a low rider", "type": "car"},
		"item2": {"description": "Music is my aeroplane, it's my aeroplane", "type": "plane", "size": 5},
	}
	app := fastapi.New()
	//docs:start union-route
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID string `path:"item_id"`
	}) (any, error) {
		item, ok := items[in.ItemID]
		if !ok {
			return nil, fmt.Errorf("KeyError: %q", in.ItemID)
		}
		return item, nil
	}, fastapi.Name("read_item"), fastapi.ResponseModel[fastapi.Union2[PlaneItem, CarItem]]())
	//docs:end union-route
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
	//docs:start list
	fastapi.Get(app, "/items/", func(ctx context.Context, _ struct{}) ([]Item, error) {
		return items, nil
	}, fastapi.Name("read_items"))
	//docs:end list
	return app
}

// tutorial005: response_model=dict[str, float].
func tutorial005() *fastapi.App {
	app := fastapi.New()
	//docs:start map
	fastapi.Get(app, "/keyword-weights/", func(ctx context.Context, _ struct{}) (map[string]float64, error) {
		// A *schema.Object keeps the order but is a response model "Object" in the
		// OpenAPI schema, and ResponseModel[map[string]float64] converts it to a
		// map again: a dict[str, float] response model cannot keep insertion order.
		return map[string]float64{"foo": 2.3, "bar": 3.4}, nil
	}, fastapi.Name("read_keyword_weights"))
	//docs:end map
	return app
}

var tutorials = map[string]func() *fastapi.App{
	"001": tutorial001, "002": tutorial002, "003": tutorial003, "004": tutorial004, "005": tutorial005,
}

func main() {
	uvicorn.Main(tutorial002())
}
