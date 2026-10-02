//go:build !darwin

package main

import "fmt"

// Author's Workshop ships for macOS only; these stubs just keep other platforms
// compiling. Without a keychain there's no stored sign-in.

func keychainRead() (account, secret string, ok bool) { return "", "", false }

func keychainWrite(account, secret string) error {
	return fmt.Errorf("saving a GitHub sign-in is only supported on macOS")
}

func keychainErase() {}
