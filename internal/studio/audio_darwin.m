#import <Foundation/Foundation.h>
#import <AVFoundation/AVFoundation.h>
#include <string.h>

@interface ReelStudioAudio : NSObject
@property (nonatomic, strong) AVAudioEngine *engine;
@property (nonatomic, strong) AVAudioPlayerNode *player;
@property (nonatomic, strong) AVAudioFormat *format;
@property (nonatomic, strong) AVAudioPCMBuffer *fullBuffer;
@property (nonatomic, assign) BOOL muted;
@property (nonatomic, assign) BOOL engineStarted;
@end

@implementation ReelStudioAudio

- (instancetype)init {
    self = [super init];
    if (self) {
        _engine = [[AVAudioEngine alloc] init];
        _player = [[AVAudioPlayerNode alloc] init];
        _format = [[AVAudioFormat alloc] initStandardFormatWithSampleRate:48000.0 channels:2];
        [_engine attachNode:_player];
        [_engine connect:_player to:_engine.mainMixerNode format:_format];
    }
    return self;
}

- (void)loadInterleaved:(const float *)interleaved frames:(int)numFrames {
    [self.player stop];
    if (!interleaved || numFrames <= 0) {
        self.fullBuffer = nil;
        return;
    }
    AVAudioPCMBuffer *buf = [[AVAudioPCMBuffer alloc] initWithPCMFormat:self.format frameCapacity:(AVAudioFrameCount)numFrames];
    if (!buf) {
        self.fullBuffer = nil;
        return;
    }
    buf.frameLength = (AVAudioFrameCount)numFrames;
    float *chL = buf.floatChannelData[0];
    float *chR = buf.floatChannelData[1];
    for (int i = 0; i < numFrames; i++) {
        chL[i] = interleaved[i * 2];
        chR[i] = interleaved[i * 2 + 1];
    }
    self.fullBuffer = buf;
}

- (void)playFromFrame:(int)startFrame {
    if (!self.fullBuffer) return;
    int total = (int)self.fullBuffer.frameLength;
    if (total <= 0) return;
    if (startFrame < 0) startFrame = 0;
    if (startFrame >= total) startFrame = 0;

    int rem = total - startFrame;
    if (rem <= 0) return;

    AVAudioPCMBuffer *slice = [[AVAudioPCMBuffer alloc] initWithPCMFormat:self.format frameCapacity:(AVAudioFrameCount)rem];
    if (!slice) return;
    slice.frameLength = (AVAudioFrameCount)rem;
    memcpy(slice.floatChannelData[0], self.fullBuffer.floatChannelData[0] + startFrame, (size_t)rem * sizeof(float));
    memcpy(slice.floatChannelData[1], self.fullBuffer.floatChannelData[1] + startFrame, (size_t)rem * sizeof(float));

    if (!self.engineStarted) {
        NSError *err = nil;
        if ([self.engine startAndReturnError:&err]) {
            self.engineStarted = YES;
        } else {
            return;
        }
    }

    [self.player stop];
    self.player.volume = self.muted ? 0.0f : 1.0f;
    [self.player scheduleBuffer:slice atTime:nil options:AVAudioPlayerNodeBufferInterrupts completionHandler:nil];
    [self.player play];
}

- (void)pause {
    if (self.player) {
        [self.player stop];
    }
}

- (void)setMutedState:(BOOL)muted {
    self.muted = muted;
    if (self.player) {
        self.player.volume = muted ? 0.0f : 1.0f;
    }
}

- (void)shutdown {
    if (self.player) {
        [self.player stop];
    }
    if (self.engine && self.engineStarted) {
        [self.engine stop];
        self.engineStarted = NO;
    }
    self.fullBuffer = nil;
}

@end

void *reelAudioNew(void) {
    @autoreleasepool {
        ReelStudioAudio *a = [[ReelStudioAudio alloc] init];
        return (void *)CFBridgingRetain(a);
    }
}

int reelAudioLoadPCM(void *h, const float *interleaved, int numFrames) {
    if (!h) return 1;
    @autoreleasepool {
        ReelStudioAudio *a = (__bridge ReelStudioAudio *)h;
        [a loadInterleaved:interleaved frames:numFrames];
        return 0;
    }
}

void reelAudioPlayFromFrame(void *h, int startFrame) {
    if (!h) return;
    @autoreleasepool {
        ReelStudioAudio *a = (__bridge ReelStudioAudio *)h;
        [a playFromFrame:startFrame];
    }
}

void reelAudioPause(void *h) {
    if (!h) return;
    @autoreleasepool {
        ReelStudioAudio *a = (__bridge ReelStudioAudio *)h;
        [a pause];
    }
}

void reelAudioSetMuted(void *h, int muted) {
    if (!h) return;
    @autoreleasepool {
        ReelStudioAudio *a = (__bridge ReelStudioAudio *)h;
        [a setMutedState:(muted != 0)];
    }
}

void reelAudioClose(void *h) {
    if (!h) return;
    @autoreleasepool {
        ReelStudioAudio *a = (__bridge_transfer ReelStudioAudio *)h;
        [a shutdown];
    }
}
