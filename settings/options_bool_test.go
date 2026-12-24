package settings

import (
	"strings"
	"testing"
)

// CaseSensitive, IgnoreEmpty and RedactInputs take a bool: false keeps the default.
func TestBoolOptionsFalseKeepsTheDefault(t *testing.T) {
	t.Parallel()
	type S struct {
		AppName string `default:"none"`
		A       string `default:"dflt"`
	}
	s, err := Load[S](CaseSensitive(false), Environ(map[string]string{"app_name": "v"}))
	if err != nil || s.AppName != "v" {
		t.Errorf("CaseSensitive(false): got %+v, %v", s, err)
	}
	s, err = Load[S](IgnoreEmpty(false), Environ(map[string]string{"A": ""}))
	if err != nil || s.A != "" {
		t.Errorf("IgnoreEmpty(false): an empty value is a value: %+v, %v", s, err)
	}
	// the last one wins
	s, err = Load[S](CaseSensitive(true), CaseSensitive(false), Environ(map[string]string{"app_name": "v"}))
	if err != nil || s.AppName != "v" {
		t.Errorf("CaseSensitive(true), CaseSensitive(false): %+v, %v", s, err)
	}
	s, err = Load[S](CaseSensitive(false), CaseSensitive(true), Environ(map[string]string{"app_name": "v"}))
	if err != nil || s.AppName != "none" {
		t.Errorf("CaseSensitive(false), CaseSensitive(true): %+v, %v", s, err)
	}
	s, _ = Load[S](IgnoreEmpty(true), IgnoreEmpty(false), Environ(map[string]string{"A": ""}))
	if s.A != "" {
		t.Errorf("IgnoreEmpty(true), IgnoreEmpty(false): %+v", s)
	}
	s, _ = Load[S](IgnoreEmpty(false), IgnoreEmpty(true), Environ(map[string]string{"A": ""}))
	if s.A != "dflt" {
		t.Errorf("IgnoreEmpty(false), IgnoreEmpty(true): %+v", s)
	}
}

func TestRedactInputsFalseShowsPlainInputs(t *testing.T) {
	t.Parallel()
	type S struct {
		N int
	}
	_, err := Load[S](RedactInputs(false), Environ(map[string]string{"N": "hunter5"}))
	if err == nil {
		t.Fatal("want a validation error")
	}
	if !strings.Contains(err.Error(), "hunter5") {
		t.Errorf("RedactInputs(false) must show the input: %v", err)
	}
	_, err = Load[S](RedactInputs(true), RedactInputs(false), Environ(map[string]string{"N": "hunter5"}))
	if err == nil || !strings.Contains(err.Error(), "hunter5") {
		t.Errorf("the last RedactInputs wins: %v", err)
	}
	_, err = Load[S](RedactInputs(false), RedactInputs(true), Environ(map[string]string{"N": "hunter5"}))
	if err == nil || strings.Contains(err.Error(), "hunter5") {
		t.Errorf("the last RedactInputs wins: %v", err)
	}
}
