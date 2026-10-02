//go:build appstore

package main

// SupportURL is empty in the App Store build: Apple doesn't allow an outside
// payment link there, so the Ko-fi link is hidden. See support.go.
func (a *App) SupportURL() string {
	return ""
}
