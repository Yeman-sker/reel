//go:build darwin

#import <Foundation/Foundation.h>
#import <CoreGraphics/CoreGraphics.h>
#import <ImageIO/ImageIO.h>
#include <stdlib.h>
#include <math.h>

// reel_decode_wallpaper_cover decodes any macOS-supported image (.heic, .jpg, .png, .tiff)
// natively via ImageIO + CoreGraphics into a premultiplied sRGB RGBA buffer of size dstW x dstH,
// applying exact centered aspect-fill ("cover") cropping with high-quality interpolation.
int reel_decode_wallpaper_cover(const char *path, int dstW, int dstH, uint8_t **outRGBA) {
    if (!path || dstW <= 0 || dstH <= 0 || !outRGBA) {
        return -1;
    }
    *outRGBA = NULL;

    @autoreleasepool {
        NSString *nsPath = [NSString stringWithUTF8String:path];
        if (!nsPath) {
            return -2;
        }
        NSURL *url = [NSURL fileURLWithPath:nsPath];
        CGImageSourceRef src = CGImageSourceCreateWithURL((__bridge CFURLRef)url, NULL);
        if (!src) {
            return -3;
        }

        // Compute an optimal thumbnail bound so we avoid full 36MP decode for 1080p/96px targets,
        // while preserving crisp 1:1 sharpness across any aspect ratio difference.
        int maxDim = (dstW > dstH ? dstW : dstH) * 2;
        if (maxDim < 256) {
            maxDim = 256;
        }
        if (maxDim > 3840) {
            maxDim = 3840;
        }

        NSDictionary *opts = @{
            (id)kCGImageSourceCreateThumbnailFromImageAlways : @YES,
            (id)kCGImageSourceCreateThumbnailWithTransform   : @YES,
            (id)kCGImageSourceShouldCacheImmediately         : @NO,
            (id)kCGImageSourceThumbnailMaxPixelSize          : @(maxDim),
        };
        CGImageRef cgImg = CGImageSourceCreateThumbnailAtIndex(src, 0, (__bridge CFDictionaryRef)opts);
        if (!cgImg) {
            cgImg = CGImageSourceCreateImageAtIndex(src, 0, NULL);
        }
        CFRelease(src);
        if (!cgImg) {
            return -4;
        }

        size_t srcW = CGImageGetWidth(cgImg);
        size_t srcH = CGImageGetHeight(cgImg);
        if (srcW == 0 || srcH == 0) {
            CGImageRelease(cgImg);
            return -5;
        }

        size_t stride = (size_t)dstW * 4;
        uint8_t *buf = (uint8_t *)calloc((size_t)dstH, stride);
        if (!buf) {
            CGImageRelease(cgImg);
            return -6;
        }

        CGColorSpaceRef cs = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
        if (!cs) {
            cs = CGColorSpaceCreateDeviceRGB();
        }
        CGContextRef ctx = CGBitmapContextCreate(
            buf,
            (size_t)dstW,
            (size_t)dstH,
            8,
            stride,
            cs,
            kCGImageAlphaPremultipliedLast | kCGBitmapByteOrder32Big
        );
        CGColorSpaceRelease(cs);
        if (!ctx) {
            free(buf);
            CGImageRelease(cgImg);
            return -7;
        }

        // Exact centered aspect-fill ("cover") rect in CoreGraphics coordinates.
        double scaleX = (double)dstW / (double)srcW;
        double scaleY = (double)dstH / (double)srcH;
        double scale = (scaleX > scaleY) ? scaleX : scaleY;
        double drawW = (double)srcW * scale;
        double drawH = (double)srcH * scale;
        double drawX = ((double)dstW - drawW) * 0.5;
        double drawY = ((double)dstH - drawH) * 0.5;

        CGContextSetInterpolationQuality(ctx, kCGInterpolationHigh);
        CGContextDrawImage(ctx, CGRectMake(drawX, drawY, drawW, drawH), cgImg);

        CGContextRelease(ctx);
        CGImageRelease(cgImg);

        *outRGBA = buf;
        return 0;
    }
}
