//go:build !darwin

package main

// Only macOS sandboxes folder access; elsewhere there's nothing to remember.

func createBookmark(path string) []byte { return nil }

func openBookmark(data []byte) (path string, stale, ok bool) { return "", false, false }
