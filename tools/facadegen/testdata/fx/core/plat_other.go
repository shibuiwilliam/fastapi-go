//go:build !unix

package core

// Platform names the platform family (other platforms).
func Platform() string { return "other" }
