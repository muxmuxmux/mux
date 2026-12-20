// The native close path must detach the player even when a late AVFoundation callback retains it.
// No window, share picker, camera, or audio playback is started.
#import "../MacMediaActions.m"

CALayer *MuxAWTWindowLayer(JNIEnv *env, jobject window, jstring library) { return nil; }
NSWindow *MuxWindowForLayer(CALayer *layer) { return nil; }

static BOOL verifyHEIFPreview(NSURL *folder) {
    // A synthetic HEIF photo without an extension, as it is stored in the attachment cache.
    NSURL *url = [folder URLByAppendingPathComponent:@"photo-blob"];
    CGColorSpaceRef color = CGColorSpaceCreateDeviceRGB();
    CGContextRef context = CGBitmapContextCreate(NULL, 64, 32, 8, 0, color, kCGImageAlphaPremultipliedLast);
    CGColorSpaceRelease(color);
    if (!context) return NO;
    CGContextSetRGBFillColor(context, 0.6, 0.2, 0.4, 1.0);
    CGContextFillRect(context, CGRectMake(0, 0, 64, 32));
    CGImageRef photo = CGBitmapContextCreateImage(context);
    CGContextRelease(context);
    if (!photo) return NO;
    CGImageDestinationRef output = CGImageDestinationCreateWithURL((__bridge CFURLRef)url, CFSTR("public.heic"), 1, NULL);
    if (!output) {
        CGImageRelease(photo);
        return NO;
    }
    CGImageDestinationAddImage(output, photo, NULL);
    BOOL written = CGImageDestinationFinalize(output);
    CFRelease(output);
    CGImageRelease(photo);
    if (!written) return NO;

    NSData *original = [NSData dataWithContentsOfURL:url];
    NSData *preview = heifPreview(url.path, 16);
    if (!preview || ![original isEqualToData:[NSData dataWithContentsOfURL:url]]) return NO;
    CGImageSourceRef rendered = CGImageSourceCreateWithData((__bridge CFDataRef)preview, NULL);
    if (!rendered) return NO;
    CGImageRef image = CGImageSourceCreateImageAtIndex(rendered, 0, NULL);
    CFRelease(rendered);
    if (!image) return NO;
    BOOL correctSize = CGImageGetWidth(image) == 16 && CGImageGetHeight(image) == 8;
    CGImageRelease(image);

    NSURL *invalid = [folder URLByAppendingPathComponent:@"invalid.heic"];
    const unsigned char header[] = {0, 0, 0, 16, 'f', 't', 'y', 'p', 'h', 'e', 'i', 'c', 0, 0, 0, 0};
    if (![[NSData dataWithBytes:header length:sizeof(header)] writeToURL:invalid atomically:YES]) return NO;
    return correctSize && !heifPreview(invalid.path, 16) && !heifPreview(url.path, 0);
}

int main(int argc, const char **argv) {
    if (argc != 2) return 1;
    @autoreleasepool {
        NSURL *url = [NSURL fileURLWithPath:@(argv[1])];
        for (NSNumber *loop in @[@NO, @YES]) {
            AVPlayerItem *item = [AVPlayerItem playerItemWithURL:url];
            MuxViewerVideo *video = [MuxViewerVideo new];
            if (loop.boolValue) {
                AVQueuePlayer *queue = [AVQueuePlayer queuePlayerWithItems:@[]];
                video.looper = [AVPlayerLooper playerLooperWithPlayer:queue templateItem:item];
                video.player = queue;
            } else {
                video.player = [AVPlayer playerWithPlayerItem:item];
            }
            video.surface = [MuxVideoSurface new];
            video.surface.wantsLayer = YES;
            video.surface.layer = [AVPlayerLayer playerLayerWithPlayer:video.player];
            NSView *host = [NSView new];
            [host addSubview:video.surface];
            jlong handle = (jlong)(__bridge_retained void *)video;
            Java_io_most_shared_MacMediaActions_closeVideo(NULL, NULL, handle);
            if (video.player.currentItem || video.player.rate != 0 || video.surface.superview ||
                ((AVPlayerLayer *)video.surface.layer).player) return 2;
        }
    }
    NSURL *folder = [[NSURL fileURLWithPath:NSTemporaryDirectory() isDirectory:YES]
                     URLByAppendingPathComponent:NSUUID.UUID.UUIDString isDirectory:YES];
    NSFileManager *files = NSFileManager.defaultManager;
    if (![files createDirectoryAtURL:folder withIntermediateDirectories:NO
                           attributes:@{NSFilePosixPermissions: @0700} error:NULL]) return 3;
    BOOL passed = verifyHEIFPreview(folder);
    [files removeItemAtURL:folder error:NULL];
    if (!passed) return 3;
    puts("Native video close and bounded HEIF preview passed");
    return 0;
}
