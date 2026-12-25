#import "../MacEmailWebView.m"
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>

/// Drives the email view through the end of its web process, with fictional content and no network.
static void waitFor(NSString *label, BOOL (^done)(void)) {
    NSDate *deadline = [NSDate dateWithTimeIntervalSinceNow:20];
    while (!done()) {
        if (deadline.timeIntervalSinceNow < 0) {
            fprintf(stderr, "Timed out: %s\n", label.UTF8String);
            exit(1);
        }
        [NSRunLoop.currentRunLoop runMode:NSDefaultRunLoopMode beforeDate:[NSDate dateWithTimeIntervalSinceNow:0.02]];
    }
}

static NSString *bodyText(MacEmailWebView *view) {
    __block NSString *text;
    __block BOOL answered = NO;
    [view evaluateJavaScript:@"document.body.innerText" inFrame:nil inContentWorld:WKContentWorld.defaultClientWorld
        completionHandler:^(id result, NSError *error) {
        text = [result isKindOfClass:NSString.class] ? result : nil;
        answered = YES;
    }];
    waitFor(@"read the email", ^{ return answered; });
    return text;
}

int main(void) {
    @autoreleasepool {
        [NSApplication sharedApplication];
        MacEmailPreview *preview = [MacEmailPreview new];
        preview.view = [[MacEmailWebView alloc] initWithLinkHandler:^(NSString *link) {}];
        MacEmailWebView *view = preview.view;
        [view showDocument:@"<body>Hello Alice</body>" allowRemoteImages:NO];
        waitFor(@"show the email", ^{ return (BOOL)!view.hidden; });

        // The process ends under a snapshot: the email comes back, and so does the snapshot.
        // The signal is what memory pressure sends; WebKit's own _killWebContentProcess leaves it running.
        SEL identifier = NSSelectorFromString(@"_webProcessIdentifier");
        pid_t process = [view respondsToSelector:identifier]
            ? ((pid_t (*)(id, SEL))[view methodForSelector:identifier])(view, identifier) : 0;
        if (process <= 1) {
            fprintf(stderr, "This WebKit does not name its web process\n");
            return 1;
        }
        captureEmail(preview, NSMakeSize(300, 200), 0, 300);
        if (kill(process, SIGKILL) != 0) {
            fprintf(stderr, "The web process could not be ended\n");
            return 1;
        }
        waitFor(@"load the email again", ^{ return (BOOL)(view.reloads == 1 && !view.hidden); });
        if (![bodyText(view) isEqualToString:@"Hello Alice"]) {
            fprintf(stderr, "The email stayed blank\n");
            return 1;
        }
        waitFor(@"notice the failed snapshot", ^{ return (BOOL)!preview.capturing; });
        if (preview.failedCapture) {
            NSView *window = [[NSView alloc] initWithFrame:NSMakeRect(0, 0, 400, 400)];
            [window addSubview:view];
            retryFailedCapture(preview);
            if (preview.capturing) {
                fprintf(stderr, "A shown email was moved for a snapshot\n");
                return 1;
            }
            [view removeFromSuperview];
        }
        waitFor(@"take the snapshot", ^{
            retryFailedCapture(preview);
            return (BOOL)(preview.image != nil);
        });

        // A failed snapshot is forgotten once the window shows the email, which may scroll it since.
        __block BOOL retriedOld = NO;
        preview.failedCapture = ^{ retriedOld = YES; };
        preview.failedCaptureReloads = view.reloads + 1;
        NSView *host = [[NSView alloc] initWithFrame:NSMakeRect(0, 0, 400, 400)];
        preview.host = host;
        jlong handle = (jlong)(__bridge void *)preview;
        if (!Java_io_most_shared_MacEmailNative_place(NULL, NULL, handle, 0, 0, 300, 200, YES)) {
            fprintf(stderr, "The email was not shown\n");
            return 1;
        }
        Java_io_most_shared_MacEmailNative_place(NULL, NULL, handle, 0, 0, 0, 0, NO);
        retryFailedCapture(preview);
        if (retriedOld) {
            fprintf(stderr, "An old snapshot was taken again after the email was shown\n");
            return 1;
        }

        // An email that ends its process every time is given up after a few loads.
        for (int i = 0; i < 5; i++) [view webViewWebContentProcessDidTerminate:view];
        if (view.reloads != maxEmailReloads) {
            fprintf(stderr, "Unexpected reload count\n");
            return 1;
        }
        [view showDocument:@"<body>Hello Bob</body>" allowRemoteImages:NO];
        if (view.reloads != 0) return 1;
    }
    printf("Mac email view recovery passed.\n");
    return 0;
}
