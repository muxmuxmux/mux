#import <AppKit/AppKit.h>
#import <AVFoundation/AVFoundation.h>
#import <ImageIO/ImageIO.h>
#import <jni.h>
#include <limits.h>
#include <math.h>

extern CALayer *MuxAWTWindowLayer(JNIEnv *env, jobject window, jstring library);
extern NSWindow *MuxWindowForLayer(CALayer *windowLayer);

static void onMain(dispatch_block_t block) {
    if (NSThread.isMainThread) block();
    else dispatch_sync(dispatch_get_main_queue(), block);
}

static NSString *localPath(JNIEnv *env, jstring path) {
    const jchar *chars = (*env)->GetStringChars(env, path, NULL);
    if (!chars) return nil;
    NSString *file = [NSString stringWithCharacters:chars length:(NSUInteger)(*env)->GetStringLength(env, path)];
    (*env)->ReleaseStringChars(env, path, chars);
    return file;
}

static NSData *heifPreview(NSString *file, jint maxSize) {
    if (file.length == 0 || maxSize <= 0) return nil;
    NSURL *url = [NSURL fileURLWithPath:file];
    NSDictionary *resources = [url resourceValuesForKeys:@[NSURLIsRegularFileKey, NSURLFileSizeKey] error:NULL];
    unsigned long long bytes = [resources[NSURLFileSizeKey] unsignedLongLongValue];
    if (![resources[NSURLIsRegularFileKey] boolValue] || bytes == 0 || bytes > 128ULL * 1024 * 1024) return nil;

    NSDictionary *sourceOptions = @{ (__bridge NSString *)kCGImageSourceShouldCache: @NO };
    CGImageSourceRef source = CGImageSourceCreateWithURL((__bridge CFURLRef)url, (__bridge CFDictionaryRef)sourceOptions);
    if (!source) return nil;
    NSString *type = (__bridge NSString *)CGImageSourceGetType(source);
    if (![type isEqualToString:@"public.heic"] && ![type isEqualToString:@"public.heif"] &&
        ![type isEqualToString:@"public.heics"] && ![type isEqualToString:@"public.heifs"]) {
        CFRelease(source);
        return nil;
    }

    size_t index = CGImageSourceGetPrimaryImageIndex(source);
    NSDictionary *properties = CFBridgingRelease(CGImageSourceCopyPropertiesAtIndex(source, index, NULL));
    unsigned long long width = [properties[(__bridge NSString *)kCGImagePropertyPixelWidth] unsignedLongLongValue];
    unsigned long long height = [properties[(__bridge NSString *)kCGImagePropertyPixelHeight] unsignedLongLongValue];
    if (width == 0 || height == 0 || width > (64ULL * 1024 * 1024) / height) {
        CFRelease(source);
        return nil;
    }
    size_t limit = (size_t)MIN(maxSize, 4096);
    NSDictionary *options = @{
        (__bridge NSString *)kCGImageSourceCreateThumbnailFromImageAlways: @YES,
        (__bridge NSString *)kCGImageSourceCreateThumbnailWithTransform: @YES,
        (__bridge NSString *)kCGImageSourceThumbnailMaxPixelSize: @(limit),
    };
    CGImageRef thumbnail = CGImageSourceCreateThumbnailAtIndex(source, index, (__bridge CFDictionaryRef)options);
    CFRelease(source);
    if (!thumbnail) return nil;
    if (CGImageGetWidth(thumbnail) > limit || CGImageGetHeight(thumbnail) > limit) {
        CGImageRelease(thumbnail);
        return nil;
    }

    NSMutableData *preview = [NSMutableData data];
    CGImageDestinationRef destination = CGImageDestinationCreateWithData((__bridge CFMutableDataRef)preview,
                                                                        CFSTR("public.png"), 1, NULL);
    if (!destination) {
        CGImageRelease(thumbnail);
        return nil;
    }
    CGImageDestinationAddImage(destination, thumbnail, NULL);
    BOOL encoded = CGImageDestinationFinalize(destination);
    CFRelease(destination);
    CGImageRelease(thumbnail);
    return encoded ? preview : nil;
}

JNIEXPORT jbyteArray JNICALL Java_io_most_shared_MacMediaActions_heifPreview(
    JNIEnv *env, jobject receiver, jstring path, jint maxSize) {
    if (!path) return NULL;
    @autoreleasepool {
        NSData *preview = heifPreview(localPath(env, path), maxSize);
        if (preview.length == 0 || preview.length > 72U * 1024 * 1024) return NULL;
        jsize length = (jsize)preview.length;
        jbyteArray result = (*env)->NewByteArray(env, length);
        if (result) (*env)->SetByteArrayRegion(env, result, 0, length, (const jbyte *)preview.bytes);
        return result;
    }
}

JNIEXPORT jboolean JNICALL Java_io_most_shared_MacMediaActions_share(
    JNIEnv *env, jobject receiver, jobject owner, jstring library, jstring path) {
    CALayer *layer = MuxAWTWindowLayer(env, owner, library);
    if (!layer) return JNI_FALSE;
    NSString *file = localPath(env, path);
    if (!file) return JNI_FALSE;

    __block BOOL shown = NO;
    onMain(^{
        NSWindow *window = MuxWindowForLayer(layer);
        NSView *anchor = window.contentView;
        if (!window.visible || !anchor || ![NSFileManager.defaultManager isReadableFileAtPath:file]) return;
        NSSharingServicePicker *picker = [[NSSharingServicePicker alloc] initWithItems:@[[NSURL fileURLWithPath:file]]];
        NSPoint point = [anchor convertPoint:window.mouseLocationOutsideOfEventStream fromView:nil];
        if (!NSPointInRect(point, anchor.bounds)) {
            point = NSMakePoint(NSMidX(anchor.bounds), NSMidY(anchor.bounds));
        }
        [picker showRelativeToRect:NSMakeRect(point.x, point.y, 1, 1) ofView:anchor preferredEdge:NSRectEdgeMinY];
        shown = YES;
    });
    return shown ? JNI_TRUE : JNI_FALSE;
}

// The Compose pager retains gestures and window chrome above the native video surface.
@interface MuxVideoSurface : NSView
@end
@implementation MuxVideoSurface
- (NSView *)hitTest:(NSPoint)point { return nil; }
@end

@interface MuxViewerVideo : NSObject
@property(nonatomic, strong) AVPlayer *player;
@property(nonatomic, strong) AVPlayerLooper *looper;
@property(nonatomic, strong) MuxVideoSurface *surface;
@property(nonatomic, weak) NSView *host;
@property(nonatomic) BOOL desiredPlayback;
@end
@implementation MuxViewerVideo
@end

JNIEXPORT jlong JNICALL Java_io_most_shared_MacMediaActions_openVideo(
    JNIEnv *env, jobject receiver, jobject owner, jstring library, jstring path, jboolean loop) {
    CALayer *layer = MuxAWTWindowLayer(env, owner, library);
    if (!layer) return 0;
    NSString *file = localPath(env, path);
    if (!file || !file.isAbsolutePath || ![NSFileManager.defaultManager isReadableFileAtPath:file]) return 0;
    __block jlong handle = 0;
    onMain(^{
        NSView *host = MuxWindowForLayer(layer).contentView;
        if (!host) return;
        AVPlayerItem *item = [AVPlayerItem playerItemWithURL:[NSURL fileURLWithPath:file]];
        MuxViewerVideo *video = [MuxViewerVideo new];
        if (loop) {
            AVQueuePlayer *queue = [AVQueuePlayer queuePlayerWithItems:@[]];
            video.looper = [AVPlayerLooper playerLooperWithPlayer:queue templateItem:item];
            video.player = queue;
            video.player.muted = YES;
        } else {
            video.player = [AVPlayer playerWithPlayerItem:item];
        }
        video.desiredPlayback = YES;
        video.host = host;
        video.surface = [MuxVideoSurface new];
        video.surface.wantsLayer = YES;
        AVPlayerLayer *picture = [AVPlayerLayer playerLayerWithPlayer:video.player];
        picture.videoGravity = AVLayerVideoGravityResizeAspect;
        video.surface.layer = picture;
        handle = (jlong)(__bridge_retained void *)video;
    });
    return handle;
}

JNIEXPORT void JNICALL Java_io_most_shared_MacMediaActions_placeVideo(
    JNIEnv *env, jobject receiver, jlong handle, jint x, jint y, jint width, jint height) {
    onMain(^{
        MuxViewerVideo *video = (__bridge MuxViewerVideo *)(void *)handle;
        NSView *host = video.host;
        if (!host || width <= 0 || height <= 0) return;
        CGFloat bottom = host.isFlipped ? y : NSHeight(host.bounds) - y - height;
        video.surface.frame = NSMakeRect(x, bottom, width, height);
        if (video.surface.superview != host) {
            [host addSubview:video.surface positioned:NSWindowAbove relativeTo:nil];
            if (video.desiredPlayback) [video.player play];
        }
    });
}

JNIEXPORT jint JNICALL Java_io_most_shared_MacMediaActions_videoState(
    JNIEnv *env, jobject receiver, jlong handle) {
    __block jint result = 0;
    onMain(^{
        MuxViewerVideo *video = (__bridge MuxViewerVideo *)(void *)handle;
        AVPlayerItemStatus status = video.player.currentItem.status;
        if (status == AVPlayerItemStatusFailed || video.player.status == AVPlayerStatusFailed ||
            (video.looper && video.looper.status == AVPlayerLooperStatusFailed)) result = -1;
        else if (status == AVPlayerItemStatusReadyToPlay) result = 1;
    });
    return result;
}

JNIEXPORT void JNICALL Java_io_most_shared_MacMediaActions_playVideo(
    JNIEnv *env, jobject receiver, jlong handle, jboolean playing) {
    onMain(^{
        MuxViewerVideo *video = (__bridge MuxViewerVideo *)(void *)handle;
        video.desiredPlayback = playing;
        if (playing && video.surface.superview) {
            AVPlayerItem *item = video.player.currentItem;
            if (CMTIME_IS_NUMERIC(item.duration) && CMTimeCompare(video.player.currentTime, item.duration) >= 0) {
                [video.player seekToTime:kCMTimeZero];
            }
            [video.player play];
        } else {
            [video.player pause];
        }
    });
}

JNIEXPORT void JNICALL Java_io_most_shared_MacMediaActions_closeVideo(
    JNIEnv *env, jobject receiver, jlong handle) {
    onMain(^{
        MuxViewerVideo *video = (__bridge_transfer MuxViewerVideo *)(void *)handle;
        [video.player pause];
        [video.looper disableLooping];
        if ([video.player isKindOfClass:AVQueuePlayer.class]) [(AVQueuePlayer *)video.player removeAllItems];
        else [video.player replaceCurrentItemWithPlayerItem:nil];
        ((AVPlayerLayer *)video.surface.layer).player = nil;
        [video.surface removeFromSuperview];
    });
}

// Outgoing copies are encoded to the app's private scratch path. The original is read-only.
static BOOL writeOutboundImage(CGImageRef image, NSURL *output, CFStringRef type, double quality) {
    CGImageDestinationRef destination = CGImageDestinationCreateWithURL((__bridge CFURLRef)output, type, 1, NULL);
    if (!destination) return NO;
    NSDictionary *options = @{ (__bridge NSString *)kCGImageDestinationLossyCompressionQuality: @(quality) };
    CGImageDestinationAddImage(destination, image, (__bridge CFDictionaryRef)options);
    BOOL written = CGImageDestinationFinalize(destination);
    CFRelease(destination);
    return written;
}

JNIEXPORT jintArray JNICALL Java_io_most_shared_MacOutboundMediaNative_photo(
    JNIEnv *env, jobject receiver, jstring input, jstring output, jint maxSide, jint quality, jboolean jpeg, jboolean png) {
    @autoreleasepool {
        NSURL *sourceURL = [NSURL fileURLWithPath:localPath(env, input)];
        NSURL *outputURL = [NSURL fileURLWithPath:localPath(env, output)];
        NSDictionary *readOptions = @{ (__bridge NSString *)kCGImageSourceShouldCache: @NO };
        CGImageSourceRef source = CGImageSourceCreateWithURL((__bridge CFURLRef)sourceURL, (__bridge CFDictionaryRef)readOptions);
        if (!source) return NULL;
        size_t index = CGImageSourceGetPrimaryImageIndex(source);
        NSDictionary *properties = CFBridgingRelease(CGImageSourceCopyPropertiesAtIndex(source, index, NULL));
        unsigned long long width = [properties[(__bridge NSString *)kCGImagePropertyPixelWidth] unsignedLongLongValue];
        unsigned long long height = [properties[(__bridge NSString *)kCGImagePropertyPixelHeight] unsignedLongLongValue];
        if (maxSide < 1 || maxSide > 2560 || CGImageSourceGetCount(source) != 1 || width == 0 ||
            height == 0 || width > 128000000ULL / height) {
            CFRelease(source);
            return NULL;
        }
        NSDictionary *options = @{
            (__bridge NSString *)kCGImageSourceCreateThumbnailFromImageAlways: @YES,
            (__bridge NSString *)kCGImageSourceCreateThumbnailWithTransform: @YES,
            (__bridge NSString *)kCGImageSourceThumbnailMaxPixelSize: @(maxSide)
        };
        CGImageRef image = CGImageSourceCreateThumbnailAtIndex(source, index, (__bridge CFDictionaryRef)options);
        CFRelease(source);
        if (!image) return NULL;
        CGImageAlphaInfo alpha = CGImageGetAlphaInfo(image);
        BOOL useJPEG = jpeg && (alpha == kCGImageAlphaNone || alpha == kCGImageAlphaNoneSkipLast ||
            alpha == kCGImageAlphaNoneSkipFirst);
        BOOL written = (useJPEG || png) &&
            writeOutboundImage(image, outputURL, useJPEG ? CFSTR("public.jpeg") : CFSTR("public.png"), quality / 100.0);
        jint values[] = {useJPEG ? 1 : 2, (jint)CGImageGetWidth(image), (jint)CGImageGetHeight(image)};
        CGImageRelease(image);
        if (!written) return NULL;
        jintArray result = (*env)->NewIntArray(env, 3);
        if (result) (*env)->SetIntArrayRegion(env, result, 0, 3, values);
        return result;
    }
}

static CGRect outboundVideoBounds(AVAssetTrack *track) {
    CGRect natural = (CGRect){CGPointZero, track.naturalSize};
    return CGRectStandardize(CGRectApplyAffineTransform(natural, track.preferredTransform));
}

JNIEXPORT jintArray JNICALL Java_io_most_shared_MacOutboundMediaNative_videoInfo(
    JNIEnv *env, jobject receiver, jstring input) {
    @autoreleasepool {
        AVURLAsset *asset = [AVURLAsset URLAssetWithURL:[NSURL fileURLWithPath:localPath(env, input)] options:nil];
        AVAssetTrack *track = [asset tracksWithMediaType:AVMediaTypeVideo].firstObject;
        if (!track) return NULL;
        CGRect bounds = outboundVideoBounds(track);
        double duration = CMTimeGetSeconds(asset.duration) * 1000;
        if (!isfinite(duration) || duration <= 0 || duration > INT_MAX ||
            !isfinite(bounds.size.width) || !isfinite(bounds.size.height) ||
            MIN(bounds.size.width, bounds.size.height) < 1 || MAX(bounds.size.width, bounds.size.height) > 16384) return NULL;
        jint values[] = {(jint)bounds.size.width, (jint)bounds.size.height, (jint)llround(duration),
            [asset tracksWithMediaType:AVMediaTypeAudio].count > 0};
        jintArray result = (*env)->NewIntArray(env, 4);
        if (result) (*env)->SetIntArrayRegion(env, result, 0, 4, values);
        return result;
    }
}

@interface MuxOutboundVideo : NSObject
@property (nonatomic, strong) AVAssetReader *reader;
@property (nonatomic, strong) AVAssetWriter *writer;
@property (nonatomic, strong) dispatch_queue_t queue;
@property (nonatomic) NSUInteger remainingTracks;
- (BOOL)writeInput:(AVAssetWriterInput *)input fromOutput:(AVAssetReaderOutput *)output;
- (void)streamOutput:(AVAssetReaderOutput *)output intoInput:(AVAssetWriterInput *)input;
- (void)cancel;
@end

@implementation MuxOutboundVideo
- (BOOL)writeInput:(AVAssetWriterInput *)input fromOutput:(AVAssetReaderOutput *)output {
    if (![_reader canAddOutput:output] || ![_writer canAddInput:input]) return NO;
    [_reader addOutput:output];
    [_writer addInput:input];
    _remainingTracks++;
    return YES;
}

- (void)streamOutput:(AVAssetReaderOutput *)output intoInput:(AVAssetWriterInput *)input {
    __weak MuxOutboundVideo *weakSelf = self;
    [input requestMediaDataWhenReadyOnQueue:_queue usingBlock:^{
        MuxOutboundVideo *job = weakSelf;
        if (!job) return;
        while (input.readyForMoreMediaData && job.writer.status == AVAssetWriterStatusWriting) {
            @autoreleasepool {
                CMSampleBufferRef sample = [output copyNextSampleBuffer];
                if (!sample) {
                    if (job.reader.status == AVAssetReaderStatusFailed) {
                        [job.writer cancelWriting];
                        return;
                    }
                    [input markAsFinished];
                    if (--job.remainingTracks == 0) [job.writer finishWritingWithCompletionHandler:^{}];
                    return;
                }
                BOOL appended = [input appendSampleBuffer:sample];
                CFRelease(sample);
                if (!appended) {
                    [job.reader cancelReading];
                    if (job.writer.status == AVAssetWriterStatusWriting) [job.writer cancelWriting];
                    return;
                }
            }
        }
    }];
}

- (void)cancel {
    dispatch_sync(_queue, ^{
        if (self.reader.status == AVAssetReaderStatusReading) [self.reader cancelReading];
        if (self.writer.status == AVAssetWriterStatusWriting) [self.writer cancelWriting];
    });
}
@end

static AVMutableVideoComposition *outboundComposition(AVURLAsset *asset, AVAssetTrack *track, jint maxSide) {
    CGRect bounds = outboundVideoBounds(track);
    double longest = MAX(bounds.size.width, bounds.size.height);
    if (!isfinite(longest) || MIN(bounds.size.width, bounds.size.height) < 1 || longest > 16384) return nil;
    double scale = MIN(1.0, maxSide / longest);
    CGSize render = CGSizeMake(MAX(2, floor(bounds.size.width * scale / 2) * 2),
                               MAX(2, floor(bounds.size.height * scale / 2) * 2));
    scale = MIN(scale, MIN(render.width / bounds.size.width, render.height / bounds.size.height));
    CGAffineTransform transform = CGAffineTransformConcat(track.preferredTransform,
        CGAffineTransformMakeTranslation(-bounds.origin.x, -bounds.origin.y));
    transform = CGAffineTransformConcat(transform, CGAffineTransformMakeScale(scale, scale));
    transform = CGAffineTransformConcat(transform, CGAffineTransformMakeTranslation(
        (render.width - bounds.size.width * scale) / 2, (render.height - bounds.size.height * scale) / 2));
    AVMutableVideoCompositionLayerInstruction *layer = [AVMutableVideoCompositionLayerInstruction
        videoCompositionLayerInstructionWithAssetTrack:track];
    [layer setTransform:transform atTime:kCMTimeZero];
    AVMutableVideoCompositionInstruction *instruction = [AVMutableVideoCompositionInstruction videoCompositionInstruction];
    instruction.layerInstructions = @[layer];
    instruction.timeRange = CMTimeRangeMake(kCMTimeZero, asset.duration);
    AVMutableVideoComposition *composition = [AVMutableVideoComposition videoComposition];
    composition.instructions = @[instruction];
    composition.renderSize = render;
    const float rate = track.nominalFrameRate;
    composition.frameDuration = rate >= 1 && rate < 30 ? CMTimeMake(1000, (int32_t)round(rate * 1000)) : CMTimeMake(1, 30);
    return composition;
}

static MuxOutboundVideo *startOutboundVideo(NSURL *sourceURL, NSURL *outputURL, jint maxSide, jint videoBitrate, jint audioBitrate) {
    AVURLAsset *asset = [AVURLAsset URLAssetWithURL:sourceURL options:nil];
    AVAssetTrack *video = [asset tracksWithMediaType:AVMediaTypeVideo].firstObject;
    AVAssetTrack *audio = [asset tracksWithMediaType:AVMediaTypeAudio].firstObject;
    if (!video || !CMTIME_IS_NUMERIC(asset.duration) || CMTimeCompare(asset.duration, kCMTimeZero) <= 0) return nil;
    AVMutableVideoComposition *composition = outboundComposition(asset, video, maxSide);
    if (!composition) return nil;
    MuxOutboundVideo *job = [MuxOutboundVideo new];
    job.reader = [[AVAssetReader alloc] initWithAsset:asset error:NULL];
    job.writer = [AVAssetWriter assetWriterWithURL:outputURL fileType:AVFileTypeMPEG4 error:NULL];
    job.queue = dispatch_queue_create("io.most.outbound-video", DISPATCH_QUEUE_SERIAL);
    if (!job.reader || !job.writer) return nil;
    job.writer.shouldOptimizeForNetworkUse = YES;
    NSDictionary *pixels = @{ (__bridge NSString *)kCVPixelBufferPixelFormatTypeKey: @(kCVPixelFormatType_32BGRA) };
    AVAssetReaderVideoCompositionOutput *videoOutput =
        [AVAssetReaderVideoCompositionOutput assetReaderVideoCompositionOutputWithVideoTracks:@[video] videoSettings:pixels];
    videoOutput.videoComposition = composition;
    videoOutput.alwaysCopiesSampleData = NO;
    AVAssetWriterInput *videoInput = [AVAssetWriterInput assetWriterInputWithMediaType:AVMediaTypeVideo outputSettings:@{
        AVVideoCodecKey: AVVideoCodecTypeH264,
        AVVideoWidthKey: @(composition.renderSize.width), AVVideoHeightKey: @(composition.renderSize.height),
        AVVideoCompressionPropertiesKey: @{AVVideoAverageBitRateKey: @(videoBitrate)}
    }];
    if (![job writeInput:videoInput fromOutput:videoOutput]) return nil;
    AVAssetReaderAudioMixOutput *audioOutput = nil;
    AVAssetWriterInput *audioInput = nil;
    if (audio) {
        if (audioBitrate <= 0) return nil;
        CMAudioFormatDescriptionRef description = (__bridge CMAudioFormatDescriptionRef)audio.formatDescriptions.firstObject;
        const AudioStreamBasicDescription *format = description ? CMAudioFormatDescriptionGetStreamBasicDescription(description) : NULL;
        NSUInteger channels = format != NULL && format->mChannelsPerFrame == 1 ? 1 : 2;
        audioOutput = [AVAssetReaderAudioMixOutput assetReaderAudioMixOutputWithAudioTracks:@[audio] audioSettings:@{
            AVFormatIDKey: @(kAudioFormatLinearPCM), AVSampleRateKey: @48000,
            AVNumberOfChannelsKey: @(channels), AVLinearPCMBitDepthKey: @16,
            AVLinearPCMIsFloatKey: @NO,
        }];
        audioOutput.alwaysCopiesSampleData = NO;
        audioInput = [AVAssetWriterInput assetWriterInputWithMediaType:AVMediaTypeAudio outputSettings:@{
            AVFormatIDKey: @(kAudioFormatMPEG4AAC), AVSampleRateKey: @48000,
            AVNumberOfChannelsKey: @(channels), AVEncoderBitRateKey: @(audioBitrate),
        }];
        if (![job writeInput:audioInput fromOutput:audioOutput]) return nil;
    }
    if (![job.reader startReading]) return nil;
    if (![job.writer startWriting]) {
        [job.reader cancelReading];
        return nil;
    }
    [job.writer startSessionAtSourceTime:kCMTimeZero];
    [job streamOutput:videoOutput intoInput:videoInput];
    if (audio) [job streamOutput:audioOutput intoInput:audioInput];
    return job;
}

JNIEXPORT jlong JNICALL Java_io_most_shared_MacOutboundMediaNative_startVideo(
    JNIEnv *env, jobject receiver, jstring input, jstring output, jint maxSide, jint videoBitrate, jint audioBitrate) {
    @autoreleasepool {
        if (maxSide < 2 || maxSide > 1280 || videoBitrate <= 0 || videoBitrate > 4000000) return 0;
        MuxOutboundVideo *job = startOutboundVideo([NSURL fileURLWithPath:localPath(env, input)],
            [NSURL fileURLWithPath:localPath(env, output)], maxSide, videoBitrate, audioBitrate);
        return job ? (jlong)(intptr_t)CFBridgingRetain(job) : 0;
    }
}

JNIEXPORT jint JNICALL Java_io_most_shared_MacOutboundMediaNative_videoState(
    JNIEnv *env, jobject receiver, jlong handle) {
    MuxOutboundVideo *job = (__bridge MuxOutboundVideo *)(void *)(intptr_t)handle;
    switch (job.writer.status) {
        case AVAssetWriterStatusWriting: return 0;
        case AVAssetWriterStatusCompleted: return 1;
        default: return -1;
    }
}

JNIEXPORT void JNICALL Java_io_most_shared_MacOutboundMediaNative_closeVideo(
    JNIEnv *env, jobject receiver, jlong handle) {
    @autoreleasepool {
        MuxOutboundVideo *job = CFBridgingRelease((CFTypeRef)(intptr_t)handle);
        [job cancel];
    }
}

JNIEXPORT jboolean JNICALL Java_io_most_shared_MacOutboundMediaNative_thumbnail(
    JNIEnv *env, jobject receiver, jstring input, jstring output, jint maxSide) {
    @autoreleasepool {
        AVURLAsset *asset = [AVURLAsset URLAssetWithURL:[NSURL fileURLWithPath:localPath(env, input)] options:nil];
        AVAssetImageGenerator *generator = [AVAssetImageGenerator assetImageGeneratorWithAsset:asset];
        generator.appliesPreferredTrackTransform = YES;
        generator.maximumSize = CGSizeMake(maxSide, maxSide);
        CGImageRef image = [generator copyCGImageAtTime:kCMTimeZero actualTime:NULL error:NULL];
        if (!image) return JNI_FALSE;
        BOOL written = writeOutboundImage(image, [NSURL fileURLWithPath:localPath(env, output)], CFSTR("public.jpeg"), 0.82);
        CGImageRelease(image);
        return written ? JNI_TRUE : JNI_FALSE;
    }
}
