package clean

import (
	"context"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

type Item struct {
	Name  string              `json:"name" min_length:"1" max_length:"50" pattern:"^[a-z]+$" description:"The name" title:"Name"`
	Price float64             `json:"price" gt:"0" multiple_of:"0.01" examples:"[1.5, 2]"`
	Tags  []string            `json:"tags" min_length:"0" items_min_length:"1" items_pattern:"^[a-z]+$" default:"[]"`
	Kind  string              `json:"kind" enum:"a,b,c"`
	When  time.Time           `json:"when" ge:"1700000000"`
	Level int                 `json:"level" enum:"1,2,3" default:"1"`
	Ptr   *int                `json:"ptr" ge:"0" required:""`
	Opt   fastapi.Opt[string] `json:"opt" max_length:"3"`
	Raw   []byte              `json:"raw" min_length:"1" format:"base64"`
	Dep   string              `json:"-"`
	Odd   string              `gorm:"column:odd;default:x" validate:"required,gte=1" xml:"odd,attr" yaml:"odd" protobuf:"bytes,1,opt,name=odd"`
}

type Params struct {
	_       struct{} `extra:"forbid" description:"Params" val_json_bytes:"base64" ser_json_bytes:"hex" examples:"[{\"a\":1}]"`
	ID      int      `path:"id" gt:"0"`
	Q       *string  `query:"q" max_length:"10"`
	Limit   int      `query:"limit" default:"10" ge:"1" le:"100"`
	Token   string   `header:"x-token" deprecated:"true" hidden:"false"`
	Session string   `cookie:"session"`
	Names   []string `query:"names" items_max_length:"5"`
	Body    Item     `body:"body,embed"`
	Name    string   `form:"name"`
	Avatar  *[]byte  `file:"avatar,optional"`
	Dep     string   `depends:"nocache,scope=request,max_concurrency=3"`
	Sec     string   `security:"read write,scope=lifespan"`
	Req     *fastapi.Request
}

func get(ctx context.Context, in Params) (Item, error) { return Item{}, nil }

func Register(app *fastapi.App) {
	fastapi.Get(app, "/items/{id}", get)
}
