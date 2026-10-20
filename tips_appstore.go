//go:build darwin && appstore

package main

// The App Store tip jar, on StoreKit (version 1, which unlike StoreKit 2 is
// callable from Objective-C — deprecated since macOS 15 but still supported, hence
// the silenced warnings). Each call blocks its own goroutine until StoreKit
// answers on the main thread, so the bound methods read as plain request/response.

/*
#cgo CFLAGS: -x objective-c -fobjc-arc -Wno-deprecated-declarations
#cgo LDFLAGS: -framework StoreKit -framework Foundation
#import <Foundation/Foundation.h>
#import <StoreKit/StoreKit.h>
#include <stdlib.h>
#include <string.h>

@interface AWTipStore : NSObject <SKProductsRequestDelegate, SKPaymentTransactionObserver>
@property(strong) NSMutableDictionary<NSString *, SKProduct *> *products;
@property(strong) SKProductsRequest *request;
@property(strong) dispatch_semaphore_t loaded;
@property(copy) NSString *loadedJSON;
@property(strong) dispatch_semaphore_t bought;
@property(copy) NSString *buyingID;
@property int boughtState;
@property(copy) NSString *boughtMessage;
@end

@implementation AWTipStore

- (void)productsRequest:(SKProductsRequest *)request didReceiveResponse:(SKProductsResponse *)response {
	NSNumberFormatter *fmt = [NSNumberFormatter new];
	fmt.numberStyle = NSNumberFormatterCurrencyStyle;
	NSMutableArray *out = [NSMutableArray array];
	for (SKProduct *p in response.products) {
		self.products[p.productIdentifier] = p;
		fmt.locale = p.priceLocale;
		[out addObject:@{
			@"id" : p.productIdentifier,
			@"title" : p.localizedTitle ?: @"",
			@"price" : [fmt stringFromNumber:p.price] ?: @"",
			@"amount" : p.price ?: @0,
		}];
	}
	NSData *data = [NSJSONSerialization dataWithJSONObject:out options:0 error:nil];
	self.loadedJSON = data ? [[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding] : @"[]";
	dispatch_semaphore_signal(self.loaded);
}

- (void)request:(SKRequest *)request didFailWithError:(NSError *)error {
	self.loadedJSON = @"[]";
	dispatch_semaphore_signal(self.loaded);
}

// Every transaction is finished, including ones left over from an interrupted
// earlier session — a tip unlocks nothing, so there's nothing else to deliver.
- (void)paymentQueue:(SKPaymentQueue *)queue updatedTransactions:(NSArray<SKPaymentTransaction *> *)transactions {
	for (SKPaymentTransaction *t in transactions) {
		int state;
		switch (t.transactionState) {
		case SKPaymentTransactionStatePurchased:
		case SKPaymentTransactionStateRestored:
			state = 0;
			break;
		case SKPaymentTransactionStateFailed:
			state = t.error.code == SKErrorPaymentCancelled ? 1 : 2;
			break;
		default:
			continue; // purchasing or deferred (e.g. Ask to Buy): wait for the outcome
		}
		[queue finishTransaction:t];
		if (self.bought != nil && [t.payment.productIdentifier isEqualToString:self.buyingID]) {
			self.boughtState = state;
			self.boughtMessage = t.error.localizedDescription ?: @"";
			dispatch_semaphore_signal(self.bought);
		}
	}
}

@end

static AWTipStore *tipStore;

// tipInit registers the transaction observer as early as possible, so a tip
// interrupted last session is finished now.
static void tipInit(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		tipStore = [AWTipStore new];
		tipStore.products = [NSMutableDictionary dictionary];
		[[SKPaymentQueue defaultQueue] addTransactionObserver:tipStore];
	});
}

// tipLoad fetches the products for comma-separated ids, returning malloc'd JSON
// (caller frees). An empty list means the store couldn't be reached.
static char *tipLoad(const char *ids) {
	if (tipStore == nil || ![SKPaymentQueue canMakePayments]) {
		return strdup("[]");
	}
	NSSet *set = [NSSet setWithArray:[[NSString stringWithUTF8String:ids] componentsSeparatedByString:@","]];
	dispatch_semaphore_t done = dispatch_semaphore_create(0);
	dispatch_async(dispatch_get_main_queue(), ^{
		tipStore.loaded = done;
		tipStore.loadedJSON = @"[]";
		tipStore.request = [[SKProductsRequest alloc] initWithProductIdentifiers:set];
		tipStore.request.delegate = tipStore;
		[tipStore.request start];
	});
	if (dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 20 * NSEC_PER_SEC)) != 0) {
		return strdup("[]");
	}
	return strdup(tipStore.loadedJSON.UTF8String);
}

// tipBuy starts a purchase and waits for it: 0 bought, 1 cancelled, 2 failed
// (with *message malloc'd for the caller to free), -1 product not loaded.
static int tipBuy(const char *pid, char **message) {
	NSString *productID = [NSString stringWithUTF8String:pid];
	__block BOOL started = NO;
	dispatch_semaphore_t done = dispatch_semaphore_create(0);
	dispatch_sync(dispatch_get_main_queue(), ^{
		SKProduct *product = tipStore.products[productID];
		if (product == nil) {
			return;
		}
		tipStore.bought = done;
		tipStore.buyingID = productID;
		[[SKPaymentQueue defaultQueue] addPayment:[SKPayment paymentWithProduct:product]];
		started = YES;
	});
	if (!started) {
		return -1;
	}
	dispatch_semaphore_wait(done, DISPATCH_TIME_FOREVER);
	__block int state;
	__block NSString *msg;
	dispatch_sync(dispatch_get_main_queue(), ^{
		state = tipStore.boughtState;
		msg = tipStore.boughtMessage ?: @"";
		tipStore.bought = nil;
		tipStore.buyingID = nil;
	});
	*message = strdup(msg.UTF8String);
	return state;
}
*/
import "C"

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"unsafe"
)

// tipMu allows one purchase at a time; StoreKit's sheet is modal anyway.
var tipMu sync.Mutex

func startTips() { C.tipInit() }

// HasTips is true in the App Store build, so the frontend always offers the
// tip panel there, even if the store can't be reached yet.
func (a *App) HasTips() bool { return true }

// TipProducts lists the tips with App Store names and local prices, smallest
// first. Empty if the store can't be reached or purchases are disabled.
func (a *App) TipProducts() ([]TipProduct, error) {
	ids := C.CString(strings.Join(tipProductIDs, ","))
	defer C.free(unsafe.Pointer(ids))
	out := C.tipLoad(ids)
	defer C.free(unsafe.Pointer(out))
	var raw []struct {
		TipProduct
		Amount float64 `json:"amount"`
	}
	if err := json.Unmarshal([]byte(C.GoString(out)), &raw); err != nil {
		return []TipProduct{}, nil
	}
	sort.Slice(raw, func(i, j int) bool { return raw[i].Amount < raw[j].Amount })
	tips := make([]TipProduct, len(raw))
	for i, r := range raw {
		tips[i] = r.TipProduct
	}
	return tips, nil
}

// Tip buys one tip through the App Store sheet, returning true once paid and
// false (no error) if the buyer cancelled.
func (a *App) Tip(productID string) (bool, error) {
	tipMu.Lock()
	defer tipMu.Unlock()
	pid := C.CString(productID)
	defer C.free(unsafe.Pointer(pid))
	var msg *C.char
	state := C.tipBuy(pid, &msg)
	if msg != nil {
		defer C.free(unsafe.Pointer(msg))
	}
	switch state {
	case 0:
		return true, nil
	case 1:
		return false, nil
	case -1:
		return false, fmt.Errorf("that tip isn’t available right now — please try again later")
	}
	if m := C.GoString(msg); m != "" {
		return false, fmt.Errorf("%s", m)
	}
	return false, fmt.Errorf("the App Store couldn’t complete the tip")
}
