// The native close path must detach the player even when a late AVFoundation callback retains it.
// No window, share picker, camera, or audio playback is started.
#import "../MacMediaActions.m"

CALayer *MuxAWTWindowLayer(JNIEnv *env, jobject window, jstring library) { return nil; }
NSWindow *MuxWindowForLayer(CALayer *layer) { return nil; }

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
    puts("Native video close detached both single and looping synthetic players");
    return 0;
}
