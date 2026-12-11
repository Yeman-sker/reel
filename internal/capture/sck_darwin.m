#import <Foundation/Foundation.h>
#import <AppKit/AppKit.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>
#import <AVFoundation/AVFoundation.h>
#import <CoreMedia/CoreMedia.h>
#import <CoreVideo/CoreVideo.h>
#include <string.h>
#include <math.h>

static void reelSetErr(char *buf, int len, NSString *msg) {
    if (!buf || len <= 0) return;
    const char *utf8 = msg ? [msg UTF8String] : "unknown ScreenCaptureKit error";
    if (!utf8) utf8 = "unknown ScreenCaptureKit error";
    strncpy(buf, utf8, (size_t)(len - 1));
    buf[len - 1] = '\0';
}

static size_t reelEvenSize(double v) {
    long n = lround(v);
    if (n < 16) n = 16;
    if (n % 2 != 0) n += 1;
    return (size_t)n;
}

@interface ReelSCKRecorder : NSObject <SCStreamOutput, SCStreamDelegate>
@property (nonatomic, strong) SCStream *stream;
@property (nonatomic, strong) AVAssetWriter *writer;
@property (nonatomic, strong) AVAssetWriterInput *videoInput;
@property (nonatomic, strong) AVAssetWriterInputPixelBufferAdaptor *adaptor;
@property (nonatomic, strong) dispatch_queue_t sampleQueue;
@property (nonatomic, assign) BOOL startedSession;
@property (nonatomic, assign) BOOL stopping;
@property (nonatomic, assign) CMTime startPTS;
@property (nonatomic, assign) CMTime lastPTS;
@property (nonatomic, assign) CFTimeInterval startWall;
@property (nonatomic, assign) int frameCount;
@property (nonatomic, assign) CVPixelBufferRef lastPixelBuffer;
@property (nonatomic, copy) NSString *streamError;
@end

@implementation ReelSCKRecorder

- (void)dealloc {
    if (_lastPixelBuffer) {
        CVPixelBufferRelease(_lastPixelBuffer);
        _lastPixelBuffer = NULL;
    }
}

- (void)stream:(SCStream *)stream didStopWithError:(NSError *)error {
    if (error) {
        self.streamError = [error localizedDescription];
    }
}

- (void)stream:(SCStream *)stream
didOutputSampleBuffer:(CMSampleBufferRef)sampleBuffer
        ofType:(SCStreamOutputType)type {
    if (type != SCStreamOutputTypeScreen || self.stopping) {
        return;
    }
    if (!CMSampleBufferIsValid(sampleBuffer)) {
        return;
    }

    // Only write frames that carry complete image data
    CFArrayRef attachments = CMSampleBufferGetSampleAttachmentsArray(sampleBuffer, false);
    if (attachments && CFArrayGetCount(attachments) > 0) {
        CFDictionaryRef dict = (CFDictionaryRef)CFArrayGetValueAtIndex(attachments, 0);
        if (dict) {
            NSNumber *statusNum = (__bridge NSNumber *)CFDictionaryGetValue(dict, (__bridge const void *)SCStreamFrameInfoStatus);
            if (statusNum) {
                SCFrameStatus status = (SCFrameStatus)[statusNum integerValue];
                if (status != SCFrameStatusComplete) {
                    return;
                }
            }
        }
    }

    CVImageBufferRef pb = CMSampleBufferGetImageBuffer(sampleBuffer);
    if (!pb) {
        return;
    }

    CMTime pts = CMSampleBufferGetPresentationTimeStamp(sampleBuffer);
    if (!CMTIME_IS_VALID(pts)) {
        return;
    }

    if (self.writer.status != AVAssetWriterStatusWriting) {
        return;
    }

    if (!self.startedSession) {
        self.startPTS = pts;
        self.lastPTS = kCMTimeInvalid;
        self.startWall = CACurrentMediaTime();
        [self.writer startSessionAtSourceTime:pts];
        self.startedSession = YES;
    } else if (CMTIME_IS_VALID(self.lastPTS) && CMTimeCompare(pts, self.lastPTS) <= 0) {
        return;
    }

    if (self.videoInput.isReadyForMoreMediaData) {
        if ([self.adaptor appendPixelBuffer:pb withPresentationTime:pts]) {
            self.lastPTS = pts;
            self.frameCount++;
            if (self.lastPixelBuffer) {
                CVPixelBufferRelease(self.lastPixelBuffer);
            }
            self.lastPixelBuffer = CVPixelBufferRetain(pb);
        }
    }
}

- (BOOL)setupWriterAtPath:(NSString *)outPath width:(size_t)width height:(size_t)height error:(NSError **)outErr {
    NSURL *url = [NSURL fileURLWithPath:outPath];
    [[NSFileManager defaultManager] removeItemAtURL:url error:nil];

    NSError *err = nil;
    AVAssetWriter *writer = [AVAssetWriter assetWriterWithURL:url fileType:AVFileTypeQuickTimeMovie error:&err];
    if (!writer || err) {
        if (outErr) *outErr = err;
        return NO;
    }

    NSDictionary *compressionProps = @{
        AVVideoAverageBitRateKey: @(16000000),
        AVVideoProfileLevelKey: AVVideoProfileLevelH264HighAutoLevel,
        AVVideoAllowFrameReorderingKey: @NO,
    };
    NSDictionary *videoSettings = @{
        AVVideoCodecKey: AVVideoCodecTypeH264,
        AVVideoWidthKey: @(width),
        AVVideoHeightKey: @(height),
        AVVideoCompressionPropertiesKey: compressionProps,
    };

    AVAssetWriterInput *input = [AVAssetWriterInput assetWriterInputWithMediaType:AVMediaTypeVideo outputSettings:videoSettings];
    input.expectsMediaDataInRealTime = YES;

    NSDictionary *pbAttrs = @{
        (NSString *)kCVPixelBufferPixelFormatTypeKey: @(kCVPixelFormatType_32BGRA),
        (NSString *)kCVPixelBufferWidthKey: @(width),
        (NSString *)kCVPixelBufferHeightKey: @(height),
    };
    AVAssetWriterInputPixelBufferAdaptor *adaptor =
        [AVAssetWriterInputPixelBufferAdaptor assetWriterInputPixelBufferAdaptorWithAssetWriterInput:input
                                                                         sourcePixelBufferAttributes:pbAttrs];

    if (![writer canAddInput:input]) {
        if (outErr) {
            *outErr = [NSError errorWithDomain:@"ReelSCK" code:10 userInfo:@{NSLocalizedDescriptionKey: @"AVAssetWriter cannot add video input"}];
        }
        return NO;
    }
    [writer addInput:input];
    if (![writer startWriting]) {
        if (outErr) *outErr = writer.error;
        return NO;
    }

    self.writer = writer;
    self.videoInput = input;
    self.adaptor = adaptor;
    self.sampleQueue = dispatch_queue_create("com.reel.sck.samples", DISPATCH_QUEUE_SERIAL);
    return YES;
}

- (BOOL)startWithFilter:(SCContentFilter *)filter
                 config:(SCStreamConfiguration *)config
                  error:(NSError **)outErr {
    SCStream *stream = [[SCStream alloc] initWithFilter:filter configuration:config delegate:self];
    NSError *err = nil;
    if (![stream addStreamOutput:self type:SCStreamOutputTypeScreen sampleHandlerQueue:self.sampleQueue error:&err]) {
        if (outErr) *outErr = err;
        return NO;
    }

    dispatch_semaphore_t sem = dispatch_semaphore_create(0);
    __block NSError *startErr = nil;
    [stream startCaptureWithCompletionHandler:^(NSError * _Nullable error) {
        startErr = error;
        dispatch_semaphore_signal(sem);
    }];
    if (dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(10 * NSEC_PER_SEC))) != 0) {
        if (outErr) {
            *outErr = [NSError errorWithDomain:@"ReelSCK" code:11 userInfo:@{NSLocalizedDescriptionKey: @"timed out starting ScreenCaptureKit stream"}];
        }
        return NO;
    }
    if (startErr) {
        if (outErr) *outErr = startErr;
        return NO;
    }

    self.stream = stream;
    self.startWall = CACurrentMediaTime();
    return YES;
}

- (BOOL)stopWithError:(NSError **)outErr {
    if (self.stream) {
        dispatch_semaphore_t stopSem = dispatch_semaphore_create(0);
        [self.stream stopCaptureWithCompletionHandler:^(NSError * _Nullable error) {
            dispatch_semaphore_signal(stopSem);
        }];
        dispatch_semaphore_wait(stopSem, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(5 * NSEC_PER_SEC)));
        self.stream = nil;
    }

    // Drain sampleQueue and append a final copy of the last frame at current elapsed time
    // so even a completely static background window produces a full-duration playable .mov.
    dispatch_sync(self.sampleQueue, ^{
        self.stopping = YES;
        if (self.startedSession && self.lastPixelBuffer && self.writer.status == AVAssetWriterStatusWriting) {
            double elapsed = CACurrentMediaTime() - self.startWall;
            if (elapsed > 0.05) {
                CMTime endPTS = CMTimeAdd(self.startPTS, CMTimeMakeWithSeconds(elapsed, 600));
                if (!CMTIME_IS_VALID(self.lastPTS) || CMTimeCompare(endPTS, self.lastPTS) > 0) {
                    if (self.videoInput.isReadyForMoreMediaData) {
                        if ([self.adaptor appendPixelBuffer:self.lastPixelBuffer withPresentationTime:endPTS]) {
                            self.lastPTS = endPTS;
                            self.frameCount++;
                        }
                    }
                }
            }
        }
        if (self.lastPixelBuffer) {
            CVPixelBufferRelease(self.lastPixelBuffer);
            self.lastPixelBuffer = NULL;
        }
    });

    if (!self.startedSession || self.frameCount == 0) {
        [self.writer cancelWriting];
        NSString *msg = self.streamError ?: @"no video frames received from ScreenCaptureKit";
        if (outErr) {
            *outErr = [NSError errorWithDomain:@"ReelSCK" code:12 userInfo:@{NSLocalizedDescriptionKey: msg}];
        }
        return NO;
    }

    [self.videoInput markAsFinished];
    dispatch_semaphore_t finSem = dispatch_semaphore_create(0);
    [self.writer finishWritingWithCompletionHandler:^{
        dispatch_semaphore_signal(finSem);
    }];
    if (dispatch_semaphore_wait(finSem, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(10 * NSEC_PER_SEC))) != 0) {
        if (outErr) {
            *outErr = [NSError errorWithDomain:@"ReelSCK" code:13 userInfo:@{NSLocalizedDescriptionKey: @"timed out finalizing AVAssetWriter"}];
        }
        return NO;
    }
    if (self.writer.status != AVAssetWriterStatusCompleted) {
        if (outErr) {
            *outErr = self.writer.error ?: [NSError errorWithDomain:@"ReelSCK" code:14 userInfo:@{NSLocalizedDescriptionKey: @"AVAssetWriter did not complete"}];
        }
        return NO;
    }
    return YES;
}

@end

static SCShareableContent *reelFetchShareableContent(NSError **outErr) {
    dispatch_semaphore_t sem = dispatch_semaphore_create(0);
    __block SCShareableContent *content = nil;
    __block NSError *fetchErr = nil;
    // onScreenWindowsOnly:NO allows capturing background / occluded windows without stealing focus.
    [SCShareableContent getShareableContentExcludingDesktopWindows:NO
                                               onScreenWindowsOnly:NO
                                                 completionHandler:^(SCShareableContent * _Nullable sc, NSError * _Nullable error) {
        content = sc;
        fetchErr = error;
        dispatch_semaphore_signal(sem);
    }];
    if (dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, (int64_t)(10 * NSEC_PER_SEC))) != 0) {
        if (outErr) {
            *outErr = [NSError errorWithDomain:@"ReelSCK" code:1 userInfo:@{NSLocalizedDescriptionKey: @"timed out querying SCShareableContent"}];
        }
        return nil;
    }
    if (fetchErr || !content) {
        if (outErr) *outErr = fetchErr;
        return nil;
    }
    return content;
}

void *reelSCKStartWindow(uint32_t windowID, const char *outPath, int fps, char *errBuf, int errBufLen) {
    @autoreleasepool {
        if (fps <= 0) fps = 60;
        NSError *err = nil;
        SCShareableContent *content = reelFetchShareableContent(&err);
        if (!content) {
            reelSetErr(errBuf, errBufLen, err.localizedDescription ?: @"failed to fetch SCShareableContent");
            return NULL;
        }

        SCWindow *target = nil;
        for (SCWindow *w in content.windows) {
            if ((uint32_t)w.windowID == windowID) {
                target = w;
                break;
            }
        }
        if (!target) {
            reelSetErr(errBuf, errBufLen, [NSString stringWithFormat:@"SCWindow %u not found in SCShareableContent", windowID]);
            return NULL;
        }

        SCContentFilter *filter = [[SCContentFilter alloc] initWithDesktopIndependentWindow:target];
        double scale = (double)filter.pointPixelScale;
        if (scale <= 0) scale = 2.0;

        size_t pxW = reelEvenSize(target.frame.size.width * scale);
        size_t pxH = reelEvenSize(target.frame.size.height * scale);

        SCStreamConfiguration *config = [[SCStreamConfiguration alloc] init];
        config.width = pxW;
        config.height = pxH;
        config.pixelFormat = kCVPixelFormatType_32BGRA;
        config.minimumFrameInterval = CMTimeMake(1, fps);
        config.showsCursor = NO;
        config.queueDepth = 6;
        config.scalesToFit = YES;

        ReelSCKRecorder *rec = [[ReelSCKRecorder alloc] init];
        NSString *pathStr = [NSString stringWithUTF8String:outPath];
        if (![rec setupWriterAtPath:pathStr width:pxW height:pxH error:&err]) {
            reelSetErr(errBuf, errBufLen, err.localizedDescription ?: @"setupWriter failed");
            return NULL;
        }
        if (![rec startWithFilter:filter config:config error:&err]) {
            reelSetErr(errBuf, errBufLen, err.localizedDescription ?: @"startCapture failed");
            return NULL;
        }
        return (void *)CFBridgingRetain(rec);
    }
}

void *reelSCKStartRegion(double x, double y, double w, double h, const char *outPath, int fps, char *errBuf, int errBufLen) {
    @autoreleasepool {
        if (fps <= 0) fps = 60;
        NSError *err = nil;
        SCShareableContent *content = reelFetchShareableContent(&err);
        if (!content || content.displays.count == 0) {
            reelSetErr(errBuf, errBufLen, err.localizedDescription ?: @"no SCDisplay available");
            return NULL;
        }

        SCDisplay *targetDisp = content.displays.firstObject;
        CGPoint center = CGPointMake(x + w / 2.0, y + h / 2.0);
        for (SCDisplay *d in content.displays) {
            if (CGRectContainsPoint(d.frame, center)) {
                targetDisp = d;
                break;
            }
        }

        SCContentFilter *filter = [[SCContentFilter alloc] initWithDisplay:targetDisp excludingWindows:@[]];
        double scale = (double)filter.pointPixelScale;
        if (scale <= 0) scale = 2.0;

        size_t pxW = reelEvenSize(w * scale);
        size_t pxH = reelEvenSize(h * scale);

        SCStreamConfiguration *config = [[SCStreamConfiguration alloc] init];
        config.sourceRect = CGRectMake(x - targetDisp.frame.origin.x, y - targetDisp.frame.origin.y, w, h);
        config.width = pxW;
        config.height = pxH;
        config.pixelFormat = kCVPixelFormatType_32BGRA;
        config.minimumFrameInterval = CMTimeMake(1, fps);
        config.showsCursor = NO;
        config.queueDepth = 6;
        config.scalesToFit = YES;

        ReelSCKRecorder *rec = [[ReelSCKRecorder alloc] init];
        NSString *pathStr = [NSString stringWithUTF8String:outPath];
        if (![rec setupWriterAtPath:pathStr width:pxW height:pxH error:&err]) {
            reelSetErr(errBuf, errBufLen, err.localizedDescription ?: @"setupWriter failed");
            return NULL;
        }
        if (![rec startWithFilter:filter config:config error:&err]) {
            reelSetErr(errBuf, errBufLen, err.localizedDescription ?: @"startCapture failed");
            return NULL;
        }
        return (void *)CFBridgingRetain(rec);
    }
}

int reelSCKStop(void *handle, char *errBuf, int errBufLen) {
    if (!handle) return 0;
    @autoreleasepool {
        ReelSCKRecorder *rec = (__bridge_transfer ReelSCKRecorder *)handle;
        NSError *err = nil;
        if (![rec stopWithError:&err]) {
            reelSetErr(errBuf, errBufLen, err.localizedDescription ?: @"stopCapture failed");
            return 1;
        }
        return 0;
    }
}
