#import <AppKit/AppKit.h>
#include <string.h>

void reelBundleIDForPID(int pid, char *out, int outSize) {
    if (!out || outSize <= 0) return;
    out[0] = '\0';
    @autoreleasepool {
        NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:(pid_t)pid];
        if (app && app.bundleIdentifier) {
            const char *utf8 = [app.bundleIdentifier UTF8String];
            if (utf8) {
                strncpy(out, utf8, (size_t)(outSize - 1));
                out[outSize - 1] = '\0';
            }
        }
    }
}
