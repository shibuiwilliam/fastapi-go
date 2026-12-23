//go:build !unix

package staticfiles_test

import "errors"

func makeFIFO(string) error { return errors.New("no FIFOs on this platform") }
