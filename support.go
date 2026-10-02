//go:build !appstore

package main

// SupportURL is where the "support" link in Project Settings goes. The direct
// download links to Ko-fi; the App Store build (support_appstore.go) has none,
// since Apple requires tips there to go through in-app purchase.
func (a *App) SupportURL() string {
	return "https://ko-fi.com/authorsworkshop11"
}
