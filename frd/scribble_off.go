//go:build !frdscribble && (darwin || linux || windows)

package frd

func scribble(_ *Lister, name string) string { return name }
