package main

import (
	"net/http"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
	"github.com/shibuiwilliam/fastapi-go/middleware"
)

// The proxy talks to the app from 127.0.0.1; the test client of Starlette is "testclient".
func proxy(t *testing.T, opts ...middleware.ProxyHeadersOption) *fastapitest.Client {
	t.Helper()
	return fastapitest.New(t, App(opts...), fastapitest.BaseURL("http://mysuperapp.com"),
		fastapitest.ClientAddr("127.0.0.1", 40000), fastapitest.FollowRedirects(false))
}

// "Redirects with HTTPS": /items goes to /items/ on the scheme the client used.
//
//docs:start redirect
func TestRedirectKeepsTheClientScheme(t *testing.T) {
	c := proxy(t)
	c.Get("/items").AssertStatus(http.StatusTemporaryRedirect).AssertHeader("Location", "http://mysuperapp.com/items/")
	c.Get("/items", fastapitest.Header("X-Forwarded-Proto", "https")).
		AssertStatus(http.StatusTemporaryRedirect).AssertHeader("Location", "https://mysuperapp.com/items/")
}

//docs:end redirect

//docs:start client-address
func TestClientAddress(t *testing.T) {
	c := proxy(t)
	c.Get("/who", fastapitest.Header("X-Forwarded-For", "203.0.113.9, 127.0.0.1"), fastapitest.Header("X-Forwarded-Proto", "https")).
		AssertStatus(200).
		AssertJSON(`{"scheme":"https","client":"203.0.113.9","port":0,"url":"https://mysuperapp.com/who"}`)
}

//docs:end client-address

// A peer that is not trusted cannot say who it is.
//
//docs:start untrusted
func TestUntrustedPeer(t *testing.T) {
	c := fastapitest.New(t, App(), fastapitest.BaseURL("http://mysuperapp.com"), fastapitest.ClientAddr("198.51.100.4", 5))
	c.Get("/who", fastapitest.Header("X-Forwarded-For", "203.0.113.9"), fastapitest.Header("X-Forwarded-Proto", "https")).
		AssertStatus(200).
		AssertJSON(`{"scheme":"http","client":"198.51.100.4","port":5,"url":"http://mysuperapp.com/who"}`)
}

//docs:end untrusted

//docs:start allow-ips
func TestForwardedAllowIPs(t *testing.T) {
	c := proxy(t, middleware.ProxyHeadersForwardedAllowIPs("*"))
	c.Get("/items", fastapitest.Header("X-Forwarded-Proto", "https")).
		AssertStatus(http.StatusTemporaryRedirect).AssertHeader("Location", "https://mysuperapp.com/items/")
}

//docs:end allow-ips
