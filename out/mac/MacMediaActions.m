#import <AppKit/AppKit.h>
#import <AVFoundation/AVFoundation.h>
#import <ImageIO/ImageIO.h>
#import <jni.h>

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
