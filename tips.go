package main

// Tips. The App Store build sells three "tip" consumables through Apple's
// in-app purchase (tips_appstore.go); the direct download has none and links to
// Ko-fi instead (support.go). Both builds bind the same methods, so the frontend
// simply shows whichever one returns something.

// TipProduct is one tip option, priced and named by the App Store.
type TipProduct struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Price string `json:"price"` // formatted in the buyer's currency, e.g. "$2.99"
}

// tipProductIDs are the consumables set up in App Store Connect, smallest first.
var tipProductIDs = []string{
	"com.authorsworkshop.tip.small",
	"com.authorsworkshop.tip.medium",
	"com.authorsworkshop.tip.large",
}
