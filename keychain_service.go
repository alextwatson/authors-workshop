//go:build !appstore

package main

// keychainService names the keychain item holding the GitHub sign-in. The App
// Store build (keychain_service_appstore.go) uses its own, since its sandbox
// can't touch an item a differently-signed build of the app created.
const keychainService = "com.authorsworkshop.github"
