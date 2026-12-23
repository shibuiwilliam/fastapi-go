package main

import (
	"net/http"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

func TestHomepage(t *testing.T) {
	c := fastapitest.New(t, App())
	c.Get("/").AssertStatus(200).AssertText("Hello, you")
	c.Get("/", fastapitest.BasicAuth("alice", "wonderland")).AssertStatus(200).AssertText("Hello, alice")
}

func TestDashboardNeedsTheScope(t *testing.T) {
	c := fastapitest.New(t, App())
	c.Get("/dashboard/").AssertStatus(403).AssertJSON(`{"detail":"Forbidden"}`)
	c.Get("/dashboard/", fastapitest.BasicAuth("bob", "builder")).AssertStatus(200).AssertJSON(`{"user":"bob","scopes":["authenticated"]}`)
}

func TestBadCredentials(t *testing.T) {
	c := fastapitest.New(t, App())
	for _, auth := range []string{"Basic foobar", "Basic", "Basic a b"} {
		c.Get("/", fastapitest.Header("Authorization", auth)).AssertStatus(400).AssertText("Invalid basic auth credentials")
	}
	// A wrong password is the same answer as an unknown user: the client learns nothing about which.
	c.Get("/", fastapitest.BasicAuth("alice", "wrong")).AssertStatus(400).AssertText("Invalid basic auth credentials")
	c.Get("/", fastapitest.BasicAuth("mallory", "wonderland")).AssertStatus(400).AssertText("Invalid basic auth credentials")
	// Another scheme is not this backend's business: anonymous.
	c.Get("/", fastapitest.Header("Authorization", "Bearer abc")).AssertStatus(200).AssertText("Hello, you")
}

func TestAdminRedirects(t *testing.T) {
	c := fastapitest.New(t, App(), fastapitest.BaseURL("http://testserver"), fastapitest.FollowRedirects(false))
	c.Get("/admin/").AssertStatus(http.StatusSeeOther).
		AssertHeader("Location", "http://testserver/?next=http%3A%2F%2Ftestserver%2Fadmin%2F")
	c.Get("/admin/", fastapitest.BasicAuth("alice", "wonderland")).AssertStatus(200).AssertJSON(`"admin"`)
}
