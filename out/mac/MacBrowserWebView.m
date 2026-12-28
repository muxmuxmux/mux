#import <AppKit/AppKit.h>
#import <WebKit/WebKit.h>
#import <jni.h>

extern CALayer *MuxAWTWindowLayer(JNIEnv *env, jobject window, jstring library);
extern NSWindow *MuxWindowForLayer(CALayer *windowLayer);

static void browserOnMain(dispatch_block_t task) {
    if (NSThread.isMainThread) task();
    else dispatch_sync(dispatch_get_main_queue(), task);
}

static NSString *browserString(JNIEnv *env, jstring value, jsize maxLength) {
    if (!value || (*env)->GetStringLength(env, value) > maxLength) return nil;
    const jchar *chars = (*env)->GetStringChars(env, value, NULL);
    if (!chars) return nil;
    NSString *text = [NSString stringWithCharacters:chars length:(NSUInteger)(*env)->GetStringLength(env, value)];
    (*env)->ReleaseStringChars(env, value, chars);
    return text;
}

static jstring browserJavaString(JNIEnv *env, NSString *text) {
    if (!text) return NULL;
    NSMutableData *chars = [NSMutableData dataWithLength:text.length * sizeof(jchar)];
    if (text.length) [text getCharacters:chars.mutableBytes range:NSMakeRange(0, text.length)];
    return (*env)->NewString(env, chars.bytes, (jsize)text.length);
}

static BOOL browserAllowsAddress(NSURL *url) {
    NSString *address = url.absoluteString;
    if (!address.length || address.length > 2048 ||
        [address rangeOfCharacterFromSet:NSCharacterSet.whitespaceAndNewlineCharacterSet].location != NSNotFound ||
        [address rangeOfCharacterFromSet:NSCharacterSet.controlCharacterSet].location != NSNotFound ||
        [address containsString:@"\\"]) return NO;
    NSURLComponents *components = [NSURLComponents componentsWithURL:url resolvingAgainstBaseURL:NO];
    NSString *host = components.percentEncodedHost.lowercaseString;
    if (![components.scheme.lowercaseString isEqualToString:@"https"] || components.user != nil ||
        components.password != nil || (components.port && components.port.integerValue != 443) ||
        host.length == 0 || host.length > 253) return NO;
    NSArray<NSString *> *labels = [host componentsSeparatedByString:@"."];
    if (labels.count < 2) return NO;
    NSString *suffix = labels.lastObject;
    NSArray<NSString *> *localSuffixes = @[@"local", @"localhost", @"internal", @"lan", @"home",
        @"invalid", @"test", @"example", @"onion"];
    if ([localSuffixes containsObject:suffix] ||
        [suffix rangeOfString:@"^([a-z]{2,63}|xn--[a-z0-9-]{2,59})$" options:NSRegularExpressionSearch].location == NSNotFound) return NO;
    NSCharacterSet *invalid = [[NSCharacterSet characterSetWithCharactersInString:@"abcdefghijklmnopqrstuvwxyz0123456789-"] invertedSet];
    for (NSString *label in labels) {
        if (label.length == 0 || label.length > 63 || [label hasPrefix:@"-"] || [label hasSuffix:@"-"] ||
            [label rangeOfCharacterFromSet:invalid].location != NSNotFound) return NO;
    }
    return YES;
}

static BOOL browserOnlyFragmentChanged(NSURL *from, NSURL *to) {
    if (!from || !to || [from.absoluteString isEqualToString:to.absoluteString]) return NO;
    return [[from.absoluteString componentsSeparatedByString:@"#"].firstObject
        isEqualToString:[to.absoluteString componentsSeparatedByString:@"#"].firstObject];
}

static BOOL browserReadRequest(NSString *method) {
    NSString *upper = method.uppercaseString;
    return [upper isEqualToString:@"GET"] || [upper isEqualToString:@"HEAD"];
}

static BOOL browserAllowsNavigationMethod(WKNavigationType type, NSString *method, BOOL historyCommand) {
    if (type == WKNavigationTypeFormResubmitted) return NO;
    BOOL replay = historyCommand || type == WKNavigationTypeReload || type == WKNavigationTypeBackForward;
    return !replay || browserReadRequest(method);
}

static int browserURLObserver;

@interface MuxBrowserWebView : WKWebView
@end

@implementation MuxBrowserWebView
- (NSDragOperation)draggingEntered:(id<NSDraggingInfo>)sender { return NSDragOperationNone; }
- (NSDragOperation)draggingUpdated:(id<NSDraggingInfo>)sender { return NSDragOperationNone; }
- (BOOL)performDragOperation:(id<NSDraggingInfo>)sender { return NO; }
@end

@interface MuxBrowserTab : NSObject <WKNavigationDelegate, WKUIDelegate>
@property(nonatomic, strong) MuxBrowserWebView *view;
@property(nonatomic, weak) NSView *host;
@property(nonatomic, strong) WKNavigation *navigation;
@property(nonatomic, copy) NSString *seenURL;
@property(nonatomic, copy) NSString *error;
@property(nonatomic) BOOL waiting;
@property(nonatomic) BOOL historyCommand;
@property(nonatomic) BOOL pendingReadRequest;
@property(nonatomic) BOOL committedReadRequest;
@property(nonatomic) BOOL placedViewport;
@property(nonatomic) BOOL retainedViewport;
@property(nonatomic) uint64_t generation;
@property(nonatomic) uint64_t nextEvaluation;
@property(nonatomic) uint64_t evaluation;
@property(nonatomic) uint64_t evaluationGeneration;
@property(nonatomic, copy) NSString *answer;
- (void)observeURL;
- (void)hide;
- (void)invalidate;
- (void)begin;
- (BOOL)readingReady;
- (void)command:(NSString *)operation value:(NSString *)value;
@end

@implementation MuxBrowserTab
- (instancetype)init {
    self = [super init];
    if (self) {
        WKWebViewConfiguration *configuration = [WKWebViewConfiguration new];
        configuration.websiteDataStore = WKWebsiteDataStore.nonPersistentDataStore;
        configuration.preferences.javaScriptCanOpenWindowsAutomatically = NO;
        self.view = [[MuxBrowserWebView alloc] initWithFrame:NSZeroRect configuration:configuration];
        self.view.navigationDelegate = self;
        self.view.UIDelegate = self;
        self.view.allowsLinkPreview = NO;
        self.view.allowsBackForwardNavigationGestures = YES;
        if (@available(macOS 13.3, *)) self.view.inspectable = NO;
        [self.view addObserver:self forKeyPath:@"URL" options:0 context:&browserURLObserver];
    }
    return self;
}

- (void)dealloc {
    [_view removeObserver:self forKeyPath:@"URL" context:&browserURLObserver];
}

- (void)observeValueForKeyPath:(NSString *)keyPath ofObject:(id)object
    change:(NSDictionary<NSKeyValueChangeKey, id> *)change context:(void *)context {
    if (context == &browserURLObserver) [self observeURL];
    else [super observeValueForKeyPath:keyPath ofObject:object change:change context:context];
}

- (void)observeURL {
    NSURL *url = self.view.URL;
    NSString *current = browserAllowsAddress(url) ? url.absoluteString : @"";
    if (![current isEqualToString:self.seenURL]) {
        if (!self.view.loading && current.length > 0) {
            self.waiting = NO;
            self.historyCommand = NO;
        }
        self.seenURL = current;
        self.generation++;
    }
}

- (void)hide {
    if (self.view.superview && !self.retainedViewport) self.generation++;
    NSWindow *window = self.view.window;
    NSResponder *responder = window.firstResponder;
    if ([responder isKindOfClass:NSView.class] && [(NSView *)responder isDescendantOf:self.view]) {
        [window makeFirstResponder:nil];
    }
    [self.view removeFromSuperview];
}

- (void)invalidate {
    self.generation++;
    self.navigation = nil;
    self.waiting = NO;
    self.historyCommand = NO;
    self.pendingReadRequest = NO;
}

- (void)begin {
    [self invalidate];
    self.error = nil;
    self.waiting = YES;
}

- (BOOL)readingReady {
    BOOL hasViewport = self.view.superview != nil || (self.retainedViewport && self.placedViewport);
    return hasViewport && !self.waiting && !self.view.loading && !self.error && self.seenURL.length > 0;
}

- (void)command:(NSString *)operation value:(NSString *)value {
    [self observeURL];
    if ([operation isEqualToString:@"retainViewport"] || [operation isEqualToString:@"releaseViewport"]) {
        self.retainedViewport = [operation isEqualToString:@"retainViewport"] && self.placedViewport;
        return;
    }
    if ([operation isEqualToString:@"stop"]) {
        [self invalidate];
        [self.view stopLoading];
        return;
    }
    if ([operation isEqualToString:@"scrollUp"] || [operation isEqualToString:@"scrollDown"]) {
        if (![self readingReady]) return;
        NSString *script = [operation isEqualToString:@"scrollUp"]
            ? @"window.scrollBy(0, -Math.round(innerHeight * 0.8))"
            : @"window.scrollBy(0, Math.round(innerHeight * 0.8))";
        [self.view evaluateJavaScript:script inFrame:nil inContentWorld:WKContentWorld.defaultClientWorld completionHandler:nil];
        return;
    }
    if ([operation isEqualToString:@"load"]) {
        NSURL *url = value.length ? [NSURL URLWithString:value] : nil;
        if (!browserAllowsAddress(url)) {
            self.error = @"Enter a public HTTPS address.";
            return;
        }
        NSURL *prior = self.view.URL;
        [self begin];
        self.navigation = [self.view loadRequest:[NSURLRequest requestWithURL:url]];
        if (browserOnlyFragmentChanged(prior, url) && !self.view.loading) self.waiting = NO;
    } else if ([operation isEqualToString:@"back"] && self.view.canGoBack) {
        [self begin];
        self.historyCommand = YES;
        self.navigation = [self.view goBack];
    } else if ([operation isEqualToString:@"forward"] && self.view.canGoForward) {
        [self begin];
        self.historyCommand = YES;
        self.navigation = [self.view goForward];
    } else if ([operation isEqualToString:@"reload"] && browserAllowsAddress(self.view.URL)) {
        if (!self.committedReadRequest || self.waiting || self.view.loading) {
            self.error = @"Reload is unavailable for a page that may repeat a form submission.";
            return;
        }
        [self begin];
        self.historyCommand = YES;
        self.navigation = [self.view reload];
    }
    if (!self.navigation && !self.view.loading) {
        self.waiting = NO;
        self.historyCommand = NO;
    }
}

- (void)webView:(WKWebView *)webView decidePolicyForNavigationAction:(WKNavigationAction *)action
    decisionHandler:(void (^)(WKNavigationActionPolicy))decisionHandler {
    BOOL mainFrame = action.targetFrame.isMainFrame;
    BOOL safeMethod = browserAllowsNavigationMethod(action.navigationType, action.request.HTTPMethod, self.historyCommand);
    if (!action.targetFrame || action.shouldPerformDownload || !safeMethod || !browserAllowsAddress(action.request.URL)) {
        if (mainFrame) {
            [self invalidate];
            if (!safeMethod) self.error = @"This page would repeat a form submission.";
            else self.error = action.shouldPerformDownload ? @"Downloads aren’t available in this browser."
                    : @"This page tried to open an unsupported address.";
        } else if (!action.targetFrame && action.sourceFrame.isMainFrame) {
            self.error = @"This link tried to open a new window.";
        }
        decisionHandler(WKNavigationActionPolicyCancel);
        return;
    }
    if (mainFrame) {
        BOOL sameDocument = browserOnlyFragmentChanged(webView.URL, action.request.URL);
        self.generation++;
        self.error = nil;
        self.waiting = !sameDocument;
        if (!sameDocument) self.pendingReadRequest = browserReadRequest(action.request.HTTPMethod);
    }
    decisionHandler(WKNavigationActionPolicyAllow);
}

- (void)webView:(WKWebView *)webView decidePolicyForNavigationResponse:(WKNavigationResponse *)response
    decisionHandler:(void (^)(WKNavigationResponsePolicy))decisionHandler {
    NSHTTPURLResponse *http = [response.response isKindOfClass:NSHTTPURLResponse.class] ? (id)response.response : nil;
    NSString *type = [[[http valueForHTTPHeaderField:@"Content-Disposition"] componentsSeparatedByString:@";"].firstObject
        stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceCharacterSet].lowercaseString;
    BOOL allowed = browserAllowsAddress(response.response.URL) && response.canShowMIMEType && ![type isEqualToString:@"attachment"];
    if (!allowed && response.isForMainFrame) {
        [self invalidate];
        self.error = @"This page can’t be displayed in the browser.";
    }
    decisionHandler(allowed ? WKNavigationResponsePolicyAllow : WKNavigationResponsePolicyCancel);
}

- (void)webView:(WKWebView *)webView didStartProvisionalNavigation:(WKNavigation *)navigation {
    self.generation++;
    self.navigation = navigation;
    self.waiting = YES;
}

- (void)webView:(WKWebView *)webView didCommitNavigation:(WKNavigation *)navigation {
    if (self.navigation != navigation) return;
    self.committedReadRequest = self.pendingReadRequest;
    [self observeURL];
}

- (void)webView:(WKWebView *)webView didFinishNavigation:(WKNavigation *)navigation {
    if (self.navigation != navigation) return;
    self.navigation = nil;
    self.waiting = NO;
    self.historyCommand = NO;
    [self observeURL];
}

- (void)webView:(WKWebView *)webView didFailProvisionalNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    if (self.navigation != navigation) return;
    [self invalidate];
    if (error.code != NSURLErrorCancelled) self.error = @"This page couldn’t be loaded. Try again.";
    [self observeURL];
}

- (void)webView:(WKWebView *)webView didFailNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    [self webView:webView didFailProvisionalNavigation:navigation withError:error];
}

- (void)webViewWebContentProcessDidTerminate:(WKWebView *)webView {
    [self invalidate];
    self.error = @"The web page stopped. Reload to try again.";
}

- (void)webView:(WKWebView *)webView didReceiveAuthenticationChallenge:(NSURLAuthenticationChallenge *)challenge
    completionHandler:(void (^)(NSURLSessionAuthChallengeDisposition, NSURLCredential *))completionHandler {
    BOOL systemTrust = [challenge.protectionSpace.authenticationMethod isEqualToString:NSURLAuthenticationMethodServerTrust];
    completionHandler(systemTrust ? NSURLSessionAuthChallengePerformDefaultHandling : NSURLSessionAuthChallengeCancelAuthenticationChallenge, nil);
}

- (void)webView:(WKWebView *)webView authenticationChallenge:(NSURLAuthenticationChallenge *)challenge
    shouldAllowDeprecatedTLS:(void (^)(BOOL))decisionHandler {
    decisionHandler(NO);
}

- (WKWebView *)webView:(WKWebView *)webView createWebViewWithConfiguration:(WKWebViewConfiguration *)configuration
    forNavigationAction:(WKNavigationAction *)navigationAction windowFeatures:(WKWindowFeatures *)windowFeatures {
    return nil;
}

- (void)webView:(WKWebView *)webView runOpenPanelWithParameters:(WKOpenPanelParameters *)parameters
    initiatedByFrame:(WKFrameInfo *)frame completionHandler:(void (^)(NSArray<NSURL *> *))completionHandler {
    completionHandler(nil);
}

- (void)webView:(WKWebView *)webView requestMediaCapturePermissionForOrigin:(WKSecurityOrigin *)origin
    initiatedByFrame:(WKFrameInfo *)frame type:(WKMediaCaptureType)type decisionHandler:(void (^)(WKPermissionDecision))decisionHandler {
    decisionHandler(WKPermissionDecisionDeny);
}

- (void)webView:(WKWebView *)webView requestGeolocationPermissionForOrigin:(WKSecurityOrigin *)origin
    initiatedByFrame:(WKFrameInfo *)frame decisionHandler:(void (^)(WKPermissionDecision))decisionHandler {
    decisionHandler(WKPermissionDecisionDeny);
}
@end

static MuxBrowserTab *browserTab(jlong handle) {
    return (__bridge MuxBrowserTab *)(void *)handle;
}

JNIEXPORT jlong JNICALL Java_io_most_shared_MacBrowserNative_create(JNIEnv *env, jobject receiver) {
    __block jlong handle = 0;
    browserOnMain(^{ handle = (jlong)(__bridge_retained void *)[MuxBrowserTab new]; });
    return handle;
}

JNIEXPORT jboolean JNICALL Java_io_most_shared_MacBrowserNative_attach(
    JNIEnv *env, jobject receiver, jlong handle, jobject window, jstring jawt) {
    CALayer *layer = MuxAWTWindowLayer(env, window, jawt);
    if (!layer) return JNI_FALSE;
    __block BOOL attached = NO;
    browserOnMain(^{
        NSView *host = MuxWindowForLayer(layer).contentView;
        MuxBrowserTab *tab = browserTab(handle);
        if (host && tab) {
            [tab hide];
            tab.host = host;
            attached = YES;
        }
    });
    return attached;
}

JNIEXPORT jboolean JNICALL Java_io_most_shared_MacBrowserNative_place(
    JNIEnv *env, jobject receiver, jlong handle, jint x, jint y, jint width, jint height) {
    __block BOOL placed = NO;
    browserOnMain(^{
        MuxBrowserTab *tab = browserTab(handle);
        NSView *host = tab.host;
        if (!host || width <= 0 || height <= 0) {
            [tab hide];
            return;
        }
        CGFloat bottom = host.isFlipped ? y : NSHeight(host.bounds) - y - height;
        NSRect frame = NSMakeRect(x, bottom, width, height);
        if (!NSContainsRect(NSInsetRect(host.bounds, -1, -1), frame)) {
            [tab hide];
            return;
        }
        if (tab.placedViewport && !NSEqualSizes(tab.view.frame.size, frame.size)) tab.generation++;
        tab.view.frame = frame;
        tab.placedViewport = YES;
        if (tab.view.superview != host) [host addSubview:tab.view positioned:NSWindowAbove relativeTo:nil];
        placed = YES;
    });
    return placed;
}

JNIEXPORT jstring JNICALL Java_io_most_shared_MacBrowserNative_state(JNIEnv *env, jobject receiver, jlong handle) {
    __block NSString *wire;
    browserOnMain(^{
        MuxBrowserTab *tab = browserTab(handle);
        if (!tab) return;
        [tab observeURL];
        NSString *title = tab.view.title ?: @"";
        if (title.length > 256) {
            NSRange last = [title rangeOfComposedCharacterSequenceAtIndex:255];
            title = [title substringToIndex:NSMaxRange(last) <= 256 ? 256 : last.location];
        }
        NSData *data = [NSJSONSerialization dataWithJSONObject:@{
            @"url": tab.seenURL ?: @"", @"title": title, @"generation": @(tab.generation),
            @"loading": @(tab.waiting || tab.view.loading), @"canBack": @(tab.view.canGoBack),
            @"canForward": @(tab.view.canGoForward), @"error": tab.error ?: NSNull.null
        } options:0 error:NULL];
        if (data) wire = [[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding];
    });
    return browserJavaString(env, wire);
}

JNIEXPORT void JNICALL Java_io_most_shared_MacBrowserNative_command(
    JNIEnv *env, jobject receiver, jlong handle, jstring operation, jstring value) {
    NSString *kind = browserString(env, operation, 24);
    NSString *text = browserString(env, value, 2048);
    browserOnMain(^{ [browserTab(handle) command:kind value:text]; });
}

JNIEXPORT jlong JNICALL Java_io_most_shared_MacBrowserNative_startEvaluation(
    JNIEnv *env, jobject receiver, jlong handle, jlong expectedGeneration, jstring body) {
    NSString *script = browserString(env, body, 65536);
    if (!script.length) return 0;
    __block uint64_t started = 0;
    browserOnMain(^{
        MuxBrowserTab *tab = browserTab(handle);
        [tab observeURL];
        if (![tab readingReady] || tab.generation != (uint64_t)expectedGeneration || tab.evaluation != 0) return;
        started = ++tab.nextEvaluation;
        uint64_t request = started;
        tab.evaluation = request;
        tab.evaluationGeneration = tab.generation;
        tab.answer = nil;
        __weak MuxBrowserTab *owner = tab;
        [tab.view evaluateJavaScript:script inFrame:nil inContentWorld:WKContentWorld.defaultClientWorld
            completionHandler:^(id value, NSError *error) {
                MuxBrowserTab *current = owner;
                if (current.evaluation != request) return;
                [current observeURL];
                current.answer = !error && [current readingReady] && current.generation == (uint64_t)expectedGeneration &&
                    [value isKindOfClass:NSString.class] && [(NSString *)value length] <= 65536 ? value : @"";
            }];
    });
    return (jlong)started;
}

JNIEXPORT jstring JNICALL Java_io_most_shared_MacBrowserNative_takeEvaluation(
    JNIEnv *env, jobject receiver, jlong handle, jlong evaluation) {
    __block NSString *answer;
    browserOnMain(^{
        MuxBrowserTab *tab = browserTab(handle);
        [tab observeURL];
        if (tab.evaluation != (uint64_t)evaluation || tab.generation != tab.evaluationGeneration || ![tab readingReady]) {
            answer = @"";
        } else {
            answer = tab.answer;
        }
    });
    return browserJavaString(env, answer);
}

JNIEXPORT void JNICALL Java_io_most_shared_MacBrowserNative_clearEvaluation(
    JNIEnv *env, jobject receiver, jlong handle, jlong evaluation) {
    browserOnMain(^{
        MuxBrowserTab *tab = browserTab(handle);
        if (tab.evaluation != (uint64_t)evaluation) return;
        tab.evaluation = 0;
        tab.answer = nil;
    });
}

JNIEXPORT void JNICALL Java_io_most_shared_MacBrowserNative_close(JNIEnv *env, jobject receiver, jlong handle) {
    browserOnMain(^{
        MuxBrowserTab *tab = (__bridge_transfer MuxBrowserTab *)(void *)handle;
        [tab invalidate];
        tab.evaluation = 0;
        tab.view.navigationDelegate = nil;
        tab.view.UIDelegate = nil;
        [tab.view stopLoading];
        [tab hide];
    });
}
