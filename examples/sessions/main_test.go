package main

import (
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
	"github.com/shibuiwilliam/fastapi-go/middleware"
)

const secret = "an-example-secret-of-more-than-32-bytes!"

func TestVisits(t *testing.T) {
	c := fastapitest.New(t, App(secret))
	c.Get("/me").AssertStatus(200).AssertJSON(`{}`)
	c.Get("/visit").AssertJSON(`{"visits":1}`)
	c.Get("/visit").AssertJSON(`{"visits":2}`)
	c.Get("/me").AssertJSON(`{"visits":2}`)
}

// A read does not send the cookie again; a write does.
func TestSetCookieOnlyOnChange(t *testing.T) {
	c := fastapitest.New(t, App(secret))
	if r := c.Get("/visit"); r.Header.Get("Set-Cookie") == "" || r.Header.Get("Vary") != "Cookie" {
		t.Errorf("a visit: Set-Cookie %q Vary %q", r.Header.Get("Set-Cookie"), r.Header.Get("Vary"))
	}
	if r := c.Get("/me"); r.Header.Get("Set-Cookie") != "" || r.Header.Get("Vary") != "Cookie" {
		t.Errorf("a read: Set-Cookie %q Vary %q", r.Header.Get("Set-Cookie"), r.Header.Get("Vary"))
	}
}

func TestLogoutDeletesTheCookie(t *testing.T) {
	c := fastapitest.New(t, App(secret))
	c.Get("/visit")
	r := c.Post("/logout").AssertStatus(200)
	if got := r.Header.Get("Set-Cookie"); !strings.HasPrefix(got, "session=null; path=/; expires=Thu, 01 Jan 1970") {
		t.Errorf("Set-Cookie %q", got)
	}
	c.Get("/me").AssertJSON(`{}`)
}

// Another secret means another app: the cookies of the one are not the sessions of the other.
func TestCookieOfAnotherSecret(t *testing.T) {
	a := fastapitest.New(t, App(secret))
	a.Get("/visit")
	cookie := a.Cookies()[0]
	b := fastapitest.New(t, App(secret+"-other"))
	b.Get("/me", fastapitest.Cookie(cookie.Name, cookie.Value)).AssertJSON(`{}`)
	same := fastapitest.New(t, App(secret))
	same.Get("/me", fastapitest.Cookie(cookie.Name, cookie.Value)).AssertJSON(`{"visits":1}`)
}

func TestOptions(t *testing.T) {
	c := fastapitest.New(t, App(secret, middleware.SessionCookieName("sid"), middleware.SessionHTTPSOnly(true), middleware.SessionSameSite(middleware.SameSiteStrict)),
		fastapitest.BaseURL("https://testserver"))
	got := c.Get("/visit").Header.Get("Set-Cookie")
	if !strings.HasPrefix(got, "sid=") || !strings.HasSuffix(got, "; httponly; samesite=strict; secure") {
		t.Errorf("Set-Cookie %q", got)
	}
}
