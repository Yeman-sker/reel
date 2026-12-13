//go:build darwin

#import <ApplicationServices/ApplicationServices.h>
#import <CoreFoundation/CoreFoundation.h>
#import <Foundation/Foundation.h>
#include <math.h>
#include <stdbool.h>
#include <string.h>

typedef struct {
    char role[64];
    char title[128];
    char desc[128];
    char identifier[128];
    double x, y, w, h;
} ReelAXElement;

static void reelCopyCFString(CFTypeRef val, char *dst, size_t dstSize) {
    if (!val || !dst || dstSize == 0) return;
    if (CFGetTypeID(val) == CFStringGetTypeID()) {
        CFStringGetCString((CFStringRef)val, dst, (CFIndex)dstSize, kCFStringEncodingUTF8);
    }
}

static bool reelGetAXFrame(AXUIElementRef el, double *x, double *y, double *w, double *h) {
    CFTypeRef posRef = NULL;
    CFTypeRef sizeRef = NULL;
    if (AXUIElementCopyAttributeValue(el, kAXPositionAttribute, &posRef) != kAXErrorSuccess || !posRef) {
        return false;
    }
    if (AXUIElementCopyAttributeValue(el, kAXSizeAttribute, &sizeRef) != kAXErrorSuccess || !sizeRef) {
        CFRelease(posRef);
        return false;
    }
    CGPoint pt = CGPointZero;
    CGSize sz = CGSizeZero;
    bool okPos = (CFGetTypeID(posRef) == AXValueGetTypeID()) && AXValueGetValue((AXValueRef)posRef, kAXValueCGPointType, &pt);
    bool okSize = (CFGetTypeID(sizeRef) == AXValueGetTypeID()) && AXValueGetValue((AXValueRef)sizeRef, kAXValueCGSizeType, &sz);
    CFRelease(posRef);
    CFRelease(sizeRef);
    if (!okPos || !okSize) return false;
    *x = pt.x;
    *y = pt.y;
    *w = sz.width;
    *h = sz.height;
    return true;
}

static void reelWalkAX(AXUIElementRef el, int depth, int maxDepth, ReelAXElement *out, int *count, int maxNodes) {
    if (!el || depth > maxDepth || *count >= maxNodes) return;

    double x = 0, y = 0, w = 0, h = 0;
    if (reelGetAXFrame(el, &x, &y, &w, &h) && w > 1.0 && h > 1.0) {
        ReelAXElement item;
        memset(&item, 0, sizeof(item));
        item.x = x;
        item.y = y;
        item.w = w;
        item.h = h;

        CFTypeRef ref = NULL;
        if (AXUIElementCopyAttributeValue(el, kAXRoleAttribute, &ref) == kAXErrorSuccess && ref) {
            reelCopyCFString(ref, item.role, sizeof(item.role));
            CFRelease(ref);
            ref = NULL;
        }
        if (AXUIElementCopyAttributeValue(el, kAXTitleAttribute, &ref) == kAXErrorSuccess && ref) {
            reelCopyCFString(ref, item.title, sizeof(item.title));
            CFRelease(ref);
            ref = NULL;
        }
        if (AXUIElementCopyAttributeValue(el, kAXDescriptionAttribute, &ref) == kAXErrorSuccess && ref) {
            reelCopyCFString(ref, item.desc, sizeof(item.desc));
            CFRelease(ref);
            ref = NULL;
        }
        if (AXUIElementCopyAttributeValue(el, CFSTR("AXIdentifier"), &ref) == kAXErrorSuccess && ref) {
            reelCopyCFString(ref, item.identifier, sizeof(item.identifier));
            CFRelease(ref);
            ref = NULL;
        }

        if (item.role[0] != '\0') {
            out[(*count)++] = item;
        }
    }

    if (depth >= maxDepth || *count >= maxNodes) return;

    CFTypeRef childrenRef = NULL;
    if (AXUIElementCopyAttributeValue(el, kAXChildrenAttribute, &childrenRef) == kAXErrorSuccess && childrenRef) {
        if (CFGetTypeID(childrenRef) == CFArrayGetTypeID()) {
            CFArrayRef arr = (CFArrayRef)childrenRef;
            CFIndex n = CFArrayGetCount(arr);
            for (CFIndex i = 0; i < n && *count < maxNodes; i++) {
                AXUIElementRef child = (AXUIElementRef)CFArrayGetValueAtIndex(arr, i);
                if (child) {
                    reelWalkAX(child, depth + 1, maxDepth, out, count, maxNodes);
                }
            }
        }
        CFRelease(childrenRef);
    }
}

bool reelAXIsTrusted(void) {
    return AXIsProcessTrusted();
}

// Returns >= 0 element count on success, or -1 when Accessibility permission is not granted.
int reelAXCaptureWindowElements(int pid, double winX, double winY, double winW, double winH, ReelAXElement *out, int maxNodes, int maxDepth) {
    if (!AXIsProcessTrusted()) {
        return -1;
    }
    if (pid <= 0 || !out || maxNodes <= 0) {
        return 0;
    }
    if (maxDepth <= 0) maxDepth = 10;

    @autoreleasepool {
        AXUIElementRef app = AXUIElementCreateApplication((pid_t)pid);
        if (!app) return 0;

        AXUIElementRef targetWin = NULL;
        CFTypeRef winsRef = NULL;
        if (AXUIElementCopyAttributeValue(app, kAXWindowsAttribute, &winsRef) == kAXErrorSuccess && winsRef) {
            if (CFGetTypeID(winsRef) == CFArrayGetTypeID()) {
                CFArrayRef arr = (CFArrayRef)winsRef;
                CFIndex n = CFArrayGetCount(arr);
                double bestScore = 1e18;
                for (CFIndex i = 0; i < n; i++) {
                    AXUIElementRef wRef = (AXUIElementRef)CFArrayGetValueAtIndex(arr, i);
                    double x = 0, y = 0, w = 0, h = 0;
                    if (reelGetAXFrame(wRef, &x, &y, &w, &h)) {
                        double score = fabs(x - winX) + fabs(y - winY) + fabs(w - winW) + fabs(h - winH);
                        if (score < bestScore) {
                            bestScore = score;
                            if (targetWin) CFRelease(targetWin);
                            targetWin = (AXUIElementRef)CFRetain(wRef);
                        }
                    } else if (!targetWin) {
                        targetWin = (AXUIElementRef)CFRetain(wRef);
                    }
                }
            }
            CFRelease(winsRef);
        }

        if (!targetWin) {
            CFTypeRef focused = NULL;
            if (AXUIElementCopyAttributeValue(app, kAXFocusedWindowAttribute, &focused) == kAXErrorSuccess && focused) {
                targetWin = (AXUIElementRef)focused;
            }
        }

        int count = 0;
        if (targetWin) {
            reelWalkAX(targetWin, 0, maxDepth, out, &count, maxNodes);
            CFRelease(targetWin);
        }
        CFRelease(app);
        return count;
    }
}
