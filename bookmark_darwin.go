package main

// Security-scoped bookmarks: the App Store sandbox only lets the app into a
// folder the writer picked in a dialog, and forgets that permission when the app
// quits. A bookmark made while access is granted can be resolved in a later
// session to get it back. Outside the sandbox they resolve too, just without
// anything to unlock.

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation
#import <Foundation/Foundation.h>
#include <stdlib.h>
#include <string.h>

// bmCreate returns a malloc'd bookmark for path (caller frees), or NULL.
static void *bmCreate(const char *path, int *len) {
	@autoreleasepool {
		NSURL *url = [NSURL fileURLWithPath:[NSString stringWithUTF8String:path] isDirectory:YES];
		NSData *data = [url bookmarkDataWithOptions:NSURLBookmarkCreationWithSecurityScope
			includingResourceValuesForKeys:nil relativeToURL:nil error:nil];
		if (data == nil || data.length == 0) {
			return NULL;
		}
		void *buf = malloc(data.length);
		memcpy(buf, data.bytes, data.length);
		*len = (int)data.length;
		return buf;
	}
}

// bmOpen resolves a bookmark and starts security-scoped access to it. Returns
// the folder's current path, malloc'd (caller frees), or NULL if it can't be
// resolved; *stale is set when the bookmark should be made again.
static char *bmOpen(const void *bytes, int len, int *stale) {
	@autoreleasepool {
		NSData *data = [NSData dataWithBytes:bytes length:len];
		BOOL isStale = NO;
		NSURL *url = [NSURL URLByResolvingBookmarkData:data
			options:NSURLBookmarkResolutionWithSecurityScope relativeToURL:nil
			bookmarkDataIsStale:&isStale error:nil];
		if (url == nil) {
			return NULL;
		}
		[url startAccessingSecurityScopedResource];
		*stale = isStale ? 1 : 0;
		return strdup(url.path.UTF8String);
	}
}
*/
import "C"

import "unsafe"

// createBookmark returns a security-scoped bookmark for a folder the app can
// currently reach, or nil.
func createBookmark(path string) []byte {
	p := C.CString(path)
	defer C.free(unsafe.Pointer(p))
	var n C.int
	buf := C.bmCreate(p, &n)
	if buf == nil {
		return nil
	}
	defer C.free(buf)
	return C.GoBytes(buf, n)
}

// openBookmark resolves a bookmark and unlocks the folder for this session,
// returning its current path. ok is false if the folder is gone.
func openBookmark(data []byte) (path string, stale, ok bool) {
	if len(data) == 0 {
		return "", false, false
	}
	buf := C.CBytes(data)
	defer C.free(buf)
	var s C.int
	p := C.bmOpen(buf, C.int(len(data)), &s)
	if p == nil {
		return "", false, false
	}
	defer C.free(unsafe.Pointer(p))
	return C.GoString(p), s != 0, true
}
