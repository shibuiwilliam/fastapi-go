package openapi

// SecurityScheme is a security scheme of components.securitySchemes
// (FastAPI: openapi.models.SecurityScheme, the union of APIKey, HTTPBase,
// HTTPBearer, OAuth2 and OpenIdConnect, plus Reference). The implementations
// are *[APIKey], *[HTTPBase], *[HTTPBearer], *[OAuth2], *[OpenIdConnect] and
// *[Reference]; the interface cannot be implemented elsewhere.
type SecurityScheme interface {
	appender
	securityScheme()
}

// APIKeyIn is the location of an API key (FastAPI: openapi.models.APIKeyIn).
type APIKeyIn string

// API key locations.
const (
	APIKeyInQuery  APIKeyIn = "query"
	APIKeyInHeader APIKeyIn = "header"
	APIKeyInCookie APIKeyIn = "cookie"
)

// APIKey is an apiKey scheme (FastAPI: openapi.models.APIKey). The output
// members are type, description, in, name.
type APIKey struct {
	Description string
	In          APIKeyIn
	Name        string
	Extra       *Map[any]
}

// HTTPBase is an http scheme such as "basic" or "digest" (FastAPI:
// openapi.models.HTTPBase). The output members are type, description, scheme.
type HTTPBase struct {
	Description string
	Scheme      string
	Extra       *Map[any]
}

// HTTPBearer is the http "bearer" scheme (FastAPI: openapi.models.HTTPBearer).
// The scheme is always "bearer". The output members are type, description,
// scheme, bearerFormat.
type HTTPBearer struct {
	Description  string
	BearerFormat string
	Extra        *Map[any]
}

// OAuthFlow is one OAuth2 flow. FastAPI has one class per flow
// (OAuthFlowImplicit, OAuthFlowPassword, OAuthFlowClientCredentials,
// OAuthFlowAuthorizationCode); here one struct serves all of them and the flow
// it is stored in selects the members that are written:
//
//	implicit:          refreshUrl, scopes, authorizationUrl
//	password:          refreshUrl, scopes, tokenUrl
//	clientCredentials: refreshUrl, scopes, tokenUrl
//	authorizationCode: refreshUrl, scopes, authorizationUrl, tokenUrl
//
// The other URL field is ignored when marshalling. Scopes is always written
// (pydantic: scopes: dict[str, str] = {}).
type OAuthFlow struct {
	RefreshURL       string
	Scopes           *Map[string]
	AuthorizationURL string
	TokenURL         string
	Extra            *Map[any]
}

// OAuthFlows holds the flows of an OAuth2 scheme (FastAPI: openapi.models.OAuthFlows).
type OAuthFlows struct {
	Implicit          *OAuthFlow
	Password          *OAuthFlow
	ClientCredentials *OAuthFlow
	AuthorizationCode *OAuthFlow
	Extra             *Map[any]
}

// OAuth2 is an oauth2 scheme (FastAPI: openapi.models.OAuth2). The output
// members are type, description, flows.
type OAuth2 struct {
	Description string
	Flows       *OAuthFlows
	Extra       *Map[any]
}

// OpenIdConnect is an openIdConnect scheme (FastAPI: openapi.models.OpenIdConnect).
// The output members are type, description, openIdConnectUrl.
type OpenIdConnect struct {
	Description      string
	OpenIDConnectURL string
	Extra            *Map[any]
}

// Reference is a "$ref" to another object. As a [SecurityScheme] it refers to
// a reusable scheme (pydantic: SecurityScheme | Reference).
type Reference struct {
	Ref string
}

func (*APIKey) securityScheme()        {}
func (*HTTPBase) securityScheme()      {}
func (*HTTPBearer) securityScheme()    {}
func (*OAuth2) securityScheme()        {}
func (*OpenIdConnect) securityScheme() {}
func (*Reference) securityScheme()     {}
