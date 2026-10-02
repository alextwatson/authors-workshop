package main

// The GitHub token lives in one generic-password item in the login keychain,
// owned by this app. It's reached through the Security framework directly — not
// git's credential helper or the `security` tool — because the App Store sandbox
// can't run either, but lets an app keep its own keychain items.

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <Security/Security.h>
#include <stdlib.h>
#include <string.h>

static CFMutableDictionaryRef kcQuery(const char *service) {
	CFMutableDictionaryRef q = CFDictionaryCreateMutable(NULL, 0,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFStringRef svc = CFStringCreateWithCString(NULL, service, kCFStringEncodingUTF8);
	CFDictionarySetValue(q, kSecClass, kSecClassGenericPassword);
	CFDictionarySetValue(q, kSecAttrService, svc);
	CFRelease(svc);
	return q;
}

// kcDelete removes every item for the service. The legacy macOS keychain may
// delete one match per call, so repeat until none is left.
static void kcDelete(const char *service) {
	CFMutableDictionaryRef q = kcQuery(service);
	for (int i = 0; i < 16 && SecItemDelete(q) == errSecSuccess; i++) {
	}
	CFRelease(q);
}

// kcWrite replaces the service's item with one holding account + data.
static OSStatus kcWrite(const char *service, const char *label, const char *account,
		const void *data, int len) {
	kcDelete(service);
	CFMutableDictionaryRef q = kcQuery(service);
	CFStringRef lbl = CFStringCreateWithCString(NULL, label, kCFStringEncodingUTF8);
	CFStringRef acct = CFStringCreateWithCString(NULL, account, kCFStringEncodingUTF8);
	CFDataRef d = CFDataCreate(NULL, data, len);
	CFDictionarySetValue(q, kSecAttrLabel, lbl);
	CFDictionarySetValue(q, kSecAttrAccount, acct);
	CFDictionarySetValue(q, kSecValueData, d);
	OSStatus st = SecItemAdd(q, NULL);
	if (st == errSecDuplicateItem) {
		// An item survived the delete, e.g. one another build of the app
		// made. Overwrite it in place instead.
		CFMutableDictionaryRef match = kcQuery(service);
		CFMutableDictionaryRef attrs = CFDictionaryCreateMutable(NULL, 0,
			&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
		CFDictionarySetValue(attrs, kSecAttrLabel, lbl);
		CFDictionarySetValue(attrs, kSecAttrAccount, acct);
		CFDictionarySetValue(attrs, kSecValueData, d);
		st = SecItemUpdate(match, attrs);
		CFRelease(attrs);
		CFRelease(match);
	}
	CFRelease(lbl);
	CFRelease(acct);
	CFRelease(d);
	CFRelease(q);
	return st;
}

// kcRead copies out the item's account and data into malloc'd buffers the
// caller frees.
static OSStatus kcRead(const char *service, char **account, void **data, int *len) {
	CFMutableDictionaryRef q = kcQuery(service);
	CFDictionarySetValue(q, kSecMatchLimit, kSecMatchLimitOne);
	CFDictionarySetValue(q, kSecReturnAttributes, kCFBooleanTrue);
	CFDictionarySetValue(q, kSecReturnData, kCFBooleanTrue);
	CFTypeRef result = NULL;
	OSStatus st = SecItemCopyMatching(q, &result);
	CFRelease(q);
	if (st != errSecSuccess) {
		return st;
	}
	CFDictionaryRef item = (CFDictionaryRef)result;
	CFStringRef acct = CFDictionaryGetValue(item, kSecAttrAccount);
	CFDataRef d = CFDictionaryGetValue(item, kSecValueData);
	*account = NULL;
	if (acct != NULL) {
		CFIndex max = CFStringGetMaximumSizeForEncoding(CFStringGetLength(acct),
			kCFStringEncodingUTF8) + 1;
		*account = malloc(max);
		if (!CFStringGetCString(acct, *account, max, kCFStringEncodingUTF8)) {
			(*account)[0] = 0;
		}
	}
	*data = NULL;
	*len = 0;
	if (d != NULL && CFDataGetLength(d) > 0) {
		*len = (int)CFDataGetLength(d);
		*data = malloc(*len);
		memcpy(*data, CFDataGetBytePtr(d), *len);
	}
	CFRelease(result);
	return errSecSuccess;
}
*/
import "C"

import (
	"fmt"
	"unsafe"
)

const keychainLabel = "Author's Workshop — GitHub sign-in"

// keychainRead returns the stored account and secret; ok is false if there's none.
func keychainRead() (account, secret string, ok bool) {
	svc := C.CString(keychainService)
	defer C.free(unsafe.Pointer(svc))
	var acct *C.char
	var data unsafe.Pointer
	var n C.int
	if C.kcRead(svc, &acct, &data, &n) != C.errSecSuccess {
		return "", "", false
	}
	if acct != nil {
		account = C.GoString(acct)
		C.free(unsafe.Pointer(acct))
	}
	if data != nil {
		secret = C.GoStringN((*C.char)(data), n)
		C.free(data)
	}
	return account, secret, secret != ""
}

// keychainWrite saves account + secret, replacing any earlier item.
func keychainWrite(account, secret string) error {
	svc, lbl, acct := C.CString(keychainService), C.CString(keychainLabel), C.CString(account)
	defer C.free(unsafe.Pointer(svc))
	defer C.free(unsafe.Pointer(lbl))
	defer C.free(unsafe.Pointer(acct))
	data := C.CBytes([]byte(secret))
	defer C.free(data)
	if st := C.kcWrite(svc, lbl, acct, data, C.int(len(secret))); st != C.errSecSuccess {
		return fmt.Errorf("keychain error %d", int(st))
	}
	return nil
}

// keychainErase removes the stored item, if any.
func keychainErase() {
	svc := C.CString(keychainService)
	defer C.free(unsafe.Pointer(svc))
	C.kcDelete(svc)
}
