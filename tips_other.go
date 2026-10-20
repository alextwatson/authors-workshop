//go:build !(darwin && appstore)

package main

import "fmt"

// Outside the App Store build there's no in-app purchase: no tips to list.

func startTips() {}

func (a *App) HasTips() bool { return false }

func (a *App) TipProducts() ([]TipProduct, error) { return []TipProduct{}, nil }

func (a *App) Tip(productID string) (bool, error) {
	return false, fmt.Errorf("tips are only available in the App Store version")
}
