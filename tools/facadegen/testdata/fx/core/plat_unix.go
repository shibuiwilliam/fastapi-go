//go:build unix

package core

// Platform names the platform family. It is declared once per build
// constraint; the generator reads both files and keeps the first by file name (plat_other.go).
func Platform() string { return "unix" }
