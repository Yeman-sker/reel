#import <Foundation/Foundation.h>
#import <AVFoundation/AVFoundation.h>
#import <CoreMedia/CoreMedia.h>
#import <CoreVideo/CoreVideo.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <math.h>

static void reelAVSetErr(char *buf, int len, NSString *msg) {
    if (!buf || len <= 0) return;
    const char *utf8 = msg ? [msg UTF8String] : "unknown AVAssetReader error";
    if (!utf8) utf8 = "unknown AVAssetReader error";
    strncpy(buf, utf8, (size_t)(len - 1));
    buf[len - 1] = '\0';
}

@interface ReelAVDecoder : NSObject
@property (nonatomic, strong) AVURLAsset *asset;
@property (nonatomic, strong) AVAssetTrack *videoTrack;
@property (nonatomic, strong) AVAssetReader *reader;
@property (nonatomic, strong) AVAssetReaderTrackOutput *output;
@property (nonatomic, assign) int width;
@property (nonatomic, assign) int height;
@property (nonatomic, assign) int64_t durationMs;
@property (nonatomic, assign) int fpsNum;
@property (nonatomic, assign) int fpsDen;
@property (nonatomic, assign) int64_t lastPTSMs;
@property (nonatomic, assign) BOOL hasLastFrame;
@property (nonatomic, assign) uint8_t *lastRGBA;
@property (nonatomic, assign) size_t lastRGBACap;
@end

@implementation ReelAVDecoder

- (void)dealloc {
    [self cancelReader];
    if (_lastRGBA) {
        free(_lastRGBA);
        _lastRGBA = NULL;
        _lastRGBACap = 0;
    }
}

- (void)cancelReader {
    if (self.reader) {
        if (self.reader.status == AVAssetReaderStatusReading) {
            [self.reader cancelReading];
        }
        self.reader = nil;
        self.output = nil;
    }
}

- (BOOL)ensureBufferForWidth:(int)w height:(int)h {
    size_t need = (size_t)w * (size_t)h * 4;
    if (need == 0) return NO;
    if (self.lastRGBACap < need) {
        uint8_t *p = (uint8_t *)realloc(self.lastRGBA, need);
        if (!p) return NO;
        self.lastRGBA = p;
        self.lastRGBACap = need;
    }
    self.width = w;
    self.height = h;
    return YES;
}

- (BOOL)startReaderAtMs:(int64_t)startMs error:(NSError **)outErr {
    [self cancelReader];
    if (startMs < 0) startMs = 0;

    NSError *err = nil;
    AVAssetReader *reader = [[AVAssetReader alloc] initWithAsset:self.asset error:&err];
    if (!reader || err) {
        if (outErr) *outErr = err;
        return NO;
    }

    if (startMs > 0) {
        CMTime start = CMTimeMake(startMs, 1000);
        reader.timeRange = CMTimeRangeMake(start, kCMTimePositiveInfinity);
    }

    NSDictionary *outputSettings = @{
        (NSString *)kCVPixelBufferPixelFormatTypeKey: @(kCVPixelFormatType_32BGRA),
    };
    AVAssetReaderTrackOutput *output =
        [[AVAssetReaderTrackOutput alloc] initWithTrack:self.videoTrack outputSettings:outputSettings];
    output.alwaysCopiesSampleData = NO;

    if (![reader canAddOutput:output]) {
        if (outErr) {
            *outErr = [NSError errorWithDomain:@"ReelAV" code:2 userInfo:@{NSLocalizedDescriptionKey: @"AVAssetReader cannot add track output"}];
        }
        return NO;
    }
    [reader addOutput:output];

    if (![reader startReading]) {
        if (outErr) {
            *outErr = reader.error ?: [NSError errorWithDomain:@"ReelAV" code:3 userInfo:@{NSLocalizedDescriptionKey: @"AVAssetReader failed to start reading"}];
        }
        return NO;
    }

    self.reader = reader;
    self.output = output;
    self.lastPTSMs = -1;
    return YES;
}

- (BOOL)copyPixelBufferToLastRGBA:(CVPixelBufferRef)pb {
    CVPixelBufferLockBaseAddress(pb, kCVPixelBufferLock_ReadOnly);
    int w = (int)CVPixelBufferGetWidth(pb);
    int h = (int)CVPixelBufferGetHeight(pb);
    size_t srcStride = CVPixelBufferGetBytesPerRow(pb);
    const uint8_t *srcBase = (const uint8_t *)CVPixelBufferGetBaseAddress(pb);

    BOOL ok = NO;
    if (srcBase && [self ensureBufferForWidth:w height:h]) {
        uint8_t *dst = self.lastRGBA;
        for (int y = 0; y < h; y++) {
            const uint8_t *srow = srcBase + (size_t)y * srcStride;
            uint8_t *drow = dst + (size_t)y * (size_t)w * 4;
            for (int x = 0; x < w; x++) {
                // Convert 32BGRA -> 32RGBA
                drow[x*4 + 0] = srow[x*4 + 2];
                drow[x*4 + 1] = srow[x*4 + 1];
                drow[x*4 + 2] = srow[x*4 + 0];
                drow[x*4 + 3] = srow[x*4 + 3];
            }
        }
        self.hasLastFrame = YES;
        ok = YES;
    }

    CVPixelBufferUnlockBaseAddress(pb, kCVPixelBufferLock_ReadOnly);
    return ok;
}

- (BOOL)readFrameAtMs:(int64_t)targetMs randomAccess:(BOOL)randomAccess error:(NSError **)outErr {
    if (targetMs < 0) targetMs = 0;
    if (self.durationMs > 0 && targetMs >= self.durationMs) {
        targetMs = self.durationMs > 1 ? self.durationMs - 1 : 0;
    }

    // Reuse last decoded frame if within 6ms of target (e.g. repeated still / low-fps video)
    if (self.hasLastFrame && self.lastPTSMs >= 0 && llabs(targetMs - self.lastPTSMs) <= 6) {
        return YES;
    }

    BOOL needRestart = NO;
    if (!self.reader || !self.output || self.reader.status != AVAssetReaderStatusReading) {
        needRestart = YES;
    } else if (self.lastPTSMs >= 0 && targetMs < self.lastPTSMs - 12) {
        // Backward seek
        needRestart = YES;
    } else if (randomAccess && self.lastPTSMs >= 0 && (targetMs - self.lastPTSMs) > 1500) {
        // Far forward jump (>1.5s) in random access mode: seek directly via timeRange
        needRestart = YES;
    }

    if (needRestart) {
        int64_t seekStart = targetMs;
        if (randomAccess && seekStart > 50) {
            seekStart -= 50; // slight pre-roll for B-frame / GOP accuracy
        }
        if (![self startReaderAtMs:seekStart error:outErr]) {
            return NO;
        }
    }

    BOOL decodedAny = NO;
    while (self.reader.status == AVAssetReaderStatusReading) {
        CMSampleBufferRef sb = [self.output copyNextSampleBuffer];
        if (!sb) {
            break;
        }

        CMTime pts = CMSampleBufferGetPresentationTimeStamp(sb);
        int64_t ptsMs = CMTIME_IS_VALID(pts) ? (int64_t)llround(CMTimeGetSeconds(pts) * 1000.0) : targetMs;
        CVImageBufferRef pb = CMSampleBufferGetImageBuffer(sb);
        if (pb) {
            // Only convert pixels when we're at/near the target or have no frame yet
            if (!self.hasLastFrame || ptsMs >= targetMs - 10) {
                [self copyPixelBufferToLastRGBA:pb];
                self.lastPTSMs = ptsMs;
                decodedAny = YES;
            } else {
                // Fast-skip intermediate frames without CPU BGRA->RGBA copy, keeping track of PTS
                // Still retain last seen frame in case stream hits EOF before targetMs
                self.lastPTSMs = ptsMs;
                if (!decodedAny) {
                    [self copyPixelBufferToLastRGBA:pb];
                    decodedAny = YES;
                }
            }
        }
        CFRelease(sb);

        if (self.hasLastFrame && ptsMs >= targetMs - 8) {
            return YES;
        }
    }

    if (self.hasLastFrame) {
        return YES;
    }
    if (outErr) {
        *outErr = self.reader.error ?: [NSError errorWithDomain:@"ReelAV" code:4 userInfo:@{NSLocalizedDescriptionKey: @"AVAssetReader reached EOF without decoding a video frame"}];
    }
    return NO;
}

@end

void *reelAVOpen(const char *path, int *outW, int *outH, int64_t *outDurMs, int *outFPSNum, int *outFPSDen, char *errBuf, int errBufLen) {
    @autoreleasepool {
        NSString *p = [NSString stringWithUTF8String:path];
        NSURL *url = [NSURL fileURLWithPath:p];
        AVURLAsset *asset = [AVURLAsset URLAssetWithURL:url options:@{AVURLAssetPreferPreciseDurationAndTimingKey: @YES}];
        if (!asset) {
            reelAVSetErr(errBuf, errBufLen, @"failed to create AVURLAsset");
            return NULL;
        }

        NSArray<AVAssetTrack *> *tracks = [asset tracksWithMediaType:AVMediaTypeVideo];
        if (tracks.count == 0) {
            reelAVSetErr(errBuf, errBufLen, @"no video track in asset");
            return NULL;
        }
        AVAssetTrack *track = tracks.firstObject;

        CGSize nat = track.naturalSize;
        CGAffineTransform xf = track.preferredTransform;
        CGSize disp = CGSizeApplyAffineTransform(nat, xf);
        int w = (int)llround(fabs(disp.width));
        int h = (int)llround(fabs(disp.height));
        if (w <= 0 || h <= 0) {
            w = (int)llround(fabs(nat.width));
            h = (int)llround(fabs(nat.height));
        }

        double durSec = CMTimeGetSeconds(asset.duration);
        if (isnan(durSec) || isinf(durSec) || durSec < 0) {
            durSec = 0;
        }
        int64_t durMs = (int64_t)llround(durSec * 1000.0);

        float nomFPS = track.nominalFrameRate;
        int fpsNum = 60, fpsDen = 1;
        if (nomFPS > 0.5f) {
            fpsNum = (int)lroundf(nomFPS * 100.0f);
            fpsDen = 100;
        }

        ReelAVDecoder *dec = [[ReelAVDecoder alloc] init];
        dec.asset = asset;
        dec.videoTrack = track;
        dec.width = w;
        dec.height = h;
        dec.durationMs = durMs;
        dec.fpsNum = fpsNum;
        dec.fpsDen = fpsDen;
        dec.lastPTSMs = -1;

        if (outW) *outW = w;
        if (outH) *outH = h;
        if (outDurMs) *outDurMs = durMs;
        if (outFPSNum) *outFPSNum = fpsNum;
        if (outFPSDen) *outFPSDen = fpsDen;

        return (void *)CFBridgingRetain(dec);
    }
}

int reelAVReadFrame(void *handle, int64_t targetMs, int randomAccess, uint8_t *dstRGBA, int dstSize, int *outW, int *outH, char *errBuf, int errBufLen) {
    if (!handle) {
        reelAVSetErr(errBuf, errBufLen, @"nil AVAssetReader handle");
        return 1;
    }
    @autoreleasepool {
        ReelAVDecoder *dec = (__bridge ReelAVDecoder *)handle;
        NSError *err = nil;
        if (![dec readFrameAtMs:targetMs randomAccess:(randomAccess != 0) error:&err]) {
            reelAVSetErr(errBuf, errBufLen, err.localizedDescription ?: @"readFrame failed");
            return 2;
        }
        size_t need = (size_t)dec.width * (size_t)dec.height * 4;
        if (need == 0 || (size_t)dstSize < need) {
            reelAVSetErr(errBuf, errBufLen, [NSString stringWithFormat:@"destination buffer too small (%d < %zu)", dstSize, need]);
            return 3;
        }
        memcpy(dstRGBA, dec.lastRGBA, need);
        if (outW) *outW = dec.width;
        if (outH) *outH = dec.height;
        return 0;
    }
}

void reelAVClose(void *handle) {
    if (!handle) return;
    @autoreleasepool {
        ReelAVDecoder *dec = (__bridge_transfer ReelAVDecoder *)handle;
        [dec cancelReader];
    }
}
