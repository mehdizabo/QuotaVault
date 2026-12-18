#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#include <stdlib.h>
#include <string.h>
#include "webview_darwin.h"

static NSMutableDictionary<NSNumber *, id> *gControllers = nil;

static NSMutableDictionary<NSNumber *, id> *qdControllers(void) {
    if (gControllers == nil) {
        gControllers = [NSMutableDictionary new];
    }
    return gControllers;
}

// The store every sign-in window takes Google's cookies from and gives them
// back to. WebKit only opens a store's cookie jar once a page is attached to
// it, so one empty page is kept for the life of the app.
static WKWebView *qdSharedPage(NSString *uuid) {
    static WKWebView *page = nil;
    if (page == nil) {
        if (@available(macOS 14.0, *)) {
            NSUUID *identifier = [[NSUUID alloc] initWithUUIDString:uuid];
            if (identifier == nil) {
                return nil;
            }
            WKWebViewConfiguration *config = [WKWebViewConfiguration new];
            config.websiteDataStore = [WKWebsiteDataStore dataStoreForIdentifier:identifier];
            page = [[WKWebView alloc] initWithFrame:NSZeroRect configuration:config];
        }
    }
    return page;
}

// Copies the cookies that may be shared from one page's store to another's.
// The blocks hold both pages, so neither store closes before the copy ends.
static void qdCopySharedCookies(WKWebView *from, WKWebView *to, BOOL incoming, dispatch_block_t done) {
    [from.configuration.websiteDataStore.httpCookieStore getAllCookies:^(NSArray<NSHTTPCookie *> *cookies) {
        (void)from;
        WKHTTPCookieStore *target = to.configuration.websiteDataStore.httpCookieStore;
        dispatch_group_t group = dispatch_group_create();
        int copied = 0;
        for (NSHTTPCookie *cookie in cookies) {
            if (!qdWebviewShareCookie((char *)cookie.domain.UTF8String)) {
                continue;
            }
            copied++;
            dispatch_group_enter(group);
            [target setCookie:cookie completionHandler:^{
                dispatch_group_leave(group);
            }];
        }
        qdWebviewSharedCookies(incoming ? 1 : 0, copied);
        dispatch_group_notify(group, dispatch_get_main_queue(), done);
    }];
}

static BOOL qdIsBenignBlankURL(NSString *raw) {
    if (raw == nil || raw.length == 0) {
        return YES;
    }
    return [raw isEqualToString:@"about:blank"] || [raw hasPrefix:@"about:blank#"] || [raw hasPrefix:@"about:blank?"];
}

static BOOL qdIsIgnoredNavError(NSError *error) {
    if (error == nil) {
        return YES;
    }
    if ([error.domain isEqualToString:NSURLErrorDomain] && error.code == NSURLErrorCancelled) {
        return YES;
    }
    if ([error.domain isEqualToString:@"WebKitErrorDomain"] && (error.code == 102 || error.code == 204)) {
        return YES;
    }
    return NO;
}

@class QDWebviewController;

@interface QDPopupController : NSObject <NSWindowDelegate, WKNavigationDelegate, WKUIDelegate>
@property (nonatomic, assign) uintptr_t token;
@property (nonatomic, assign) BOOL enforceAllowlist;
@property (nonatomic, assign) BOOL closed;
@property (nonatomic, weak) QDWebviewController *parent;
@property (nonatomic, strong) NSWindow *window;
@property (nonatomic, strong) WKWebView *webView;
- (void)closePopup;
@end

@interface QDWebviewController : NSObject <NSWindowDelegate, WKNavigationDelegate, WKUIDelegate, WKScriptMessageHandler>
@property (nonatomic, assign) uintptr_t token;
@property (nonatomic, assign) BOOL visible;
@property (nonatomic, assign) BOOL enforceAllowlist;
@property (nonatomic, assign) BOOL closed;
@property (nonatomic, assign) BOOL observingURL;
@property (nonatomic, copy) NSString *sharedUUID;
@property (nonatomic, strong) NSWindow *window;
@property (nonatomic, strong) WKWebView *webView;
@property (nonatomic, strong) NSMutableArray<QDPopupController *> *popups;
- (void)removePopup:(QDPopupController *)popup;
- (void)closeAll;
@end

@implementation QDPopupController

- (void)closePopup {
    if (self.closed) {
        return;
    }
    self.closed = YES;
    self.webView.navigationDelegate = nil;
    self.webView.UIDelegate = nil;
    self.window.delegate = nil;
    [self.window orderOut:nil];
    [self.window close];
    self.webView = nil;
    self.window = nil;
    [self.parent removePopup:self];
}

- (void)windowWillClose:(NSNotification *)notification {
    (void)notification;
    [self closePopup];
}

- (void)webViewDidClose:(WKWebView *)webView {
    (void)webView;
    [self closePopup];
}

- (void)webView:(WKWebView *)webView decidePolicyForNavigationAction:(WKNavigationAction *)navigationAction decisionHandler:(void (^)(WKNavigationActionPolicy))decisionHandler {
    (void)webView;
    if (navigationAction.targetFrame != nil && !navigationAction.targetFrame.isMainFrame) {
        decisionHandler(WKNavigationActionPolicyAllow);
        return;
    }
    NSString *raw = navigationAction.request.URL.absoluteString;
    if (!self.enforceAllowlist || qdIsBenignBlankURL(raw)) {
        decisionHandler(WKNavigationActionPolicyAllow);
        return;
    }
    if (qdWebviewAllowNavigation(self.token, (char *)[raw UTF8String])) {
        decisionHandler(WKNavigationActionPolicyAllow);
        return;
    }
    decisionHandler(WKNavigationActionPolicyCancel);
}

@end

@implementation QDWebviewController

- (instancetype)init {
    self = [super init];
    if (self) {
        _popups = [NSMutableArray new];
    }
    return self;
}

- (void)removePopup:(QDPopupController *)popup {
    [self.popups removeObject:popup];
}

- (void)closeAll {
    if (self.closed) {
        return;
    }
    self.closed = YES;
    if (self.sharedUUID.length > 0 && self.webView != nil) {
        WKWebView *shared = qdSharedPage(self.sharedUUID);
        if (shared != nil) {
            qdCopySharedCookies(self.webView, shared, NO, ^{});
        }
    }
    NSArray<QDPopupController *> *openPopups = [self.popups copy];
    [self.popups removeAllObjects];
    for (QDPopupController *popup in openPopups) {
        [popup closePopup];
    }
    if (self.observingURL && self.webView != nil) {
        @try {
            [self.webView removeObserver:self forKeyPath:@"URL"];
        } @catch (NSException *exception) {
            (void)exception;
        }
        self.observingURL = NO;
    }
    if (self.webView != nil) {
        [self.webView.configuration.userContentController removeScriptMessageHandlerForName:@"quotavault"];
        self.webView.navigationDelegate = nil;
        self.webView.UIDelegate = nil;
        [self.webView stopLoading];
    }
    if (self.window != nil) {
        self.window.delegate = nil;
        [self.window orderOut:nil];
        [self.window close];
    }
    self.webView = nil;
    self.window = nil;
    [qdControllers() removeObjectForKey:@(self.token)];
}

- (void)observeValueForKeyPath:(NSString *)keyPath ofObject:(id)object change:(NSDictionary<NSKeyValueChangeKey,id> *)change context:(void *)context {
    (void)object;
    (void)change;
    (void)context;
    if (self.closed || ![keyPath isEqualToString:@"URL"]) {
        return;
    }
    NSString *raw = self.webView.URL.absoluteString;
    if (raw != nil && raw.length > 0 && !qdIsBenignBlankURL(raw)) {
        qdWebviewURLEvent(self.token, (char *)[raw UTF8String]);
    }
}

- (void)windowWillClose:(NSNotification *)notification {
    (void)notification;
    if (self.closed) {
        return;
    }
    uintptr_t tok = self.token;
    [self closeAll];
    qdWebviewWindowClosed(tok);
}

- (void)userContentController:(WKUserContentController *)userContentController didReceiveScriptMessage:(WKScriptMessage *)message {
    (void)userContentController;
    if (self.closed) {
        return;
    }
    if ([message.body isKindOfClass:[NSString class]]) {
        qdWebviewScriptMessage(self.token, (char *)[(NSString *)message.body UTF8String]);
    }
}

- (void)webView:(WKWebView *)webView decidePolicyForNavigationAction:(WKNavigationAction *)navigationAction decisionHandler:(void (^)(WKNavigationActionPolicy))decisionHandler {
    (void)webView;
    if (self.closed) {
        decisionHandler(WKNavigationActionPolicyCancel);
        return;
    }
    if (navigationAction.targetFrame != nil && !navigationAction.targetFrame.isMainFrame) {
        decisionHandler(WKNavigationActionPolicyAllow);
        return;
    }
    NSString *raw = navigationAction.request.URL.absoluteString;
    if (!self.enforceAllowlist || qdIsBenignBlankURL(raw)) {
        decisionHandler(WKNavigationActionPolicyAllow);
        return;
    }
    if (qdWebviewAllowNavigation(self.token, (char *)[raw UTF8String])) {
        decisionHandler(WKNavigationActionPolicyAllow);
        return;
    }
    decisionHandler(WKNavigationActionPolicyCancel);
    qdWebviewNavigationBlocked(self.token, (char *)[raw UTF8String]);
}

- (WKWebView *)webView:(WKWebView *)webView createWebViewWithConfiguration:(WKWebViewConfiguration *)configuration forNavigationAction:(WKNavigationAction *)navigationAction windowFeatures:(WKWindowFeatures *)windowFeatures {
    (void)webView;
    (void)windowFeatures;
    if (self.closed || !self.visible) {
        return nil;
    }
    NSString *raw = navigationAction.request.URL.absoluteString;
    if (self.enforceAllowlist && !qdIsBenignBlankURL(raw) && !qdWebviewAllowNavigation(self.token, (char *)[raw UTF8String])) {
        return nil;
    }
    NSRect frame = NSMakeRect(0, 0, 500, 680);
    NSWindow *popupWindow = [[NSWindow alloc] initWithContentRect:frame
                                                        styleMask:(NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskResizable)
                                                          backing:NSBackingStoreBuffered
                                                            defer:NO];
    popupWindow.releasedWhenClosed = NO;
    popupWindow.title = @"QuotaVault — Sign In";
    popupWindow.level = NSFloatingWindowLevel;

    WKWebView *popupWebView = [[WKWebView alloc] initWithFrame:frame configuration:configuration];
    popupWebView.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;

    QDPopupController *popup = [QDPopupController new];
    popup.token = self.token;
    popup.enforceAllowlist = self.enforceAllowlist;
    popup.parent = self;
    popup.window = popupWindow;
    popup.webView = popupWebView;

    popupWindow.delegate = popup;
    popupWebView.navigationDelegate = popup;
    popupWebView.UIDelegate = popup;
    popupWindow.contentView = popupWebView;

    [self.popups addObject:popup];
    [popupWindow center];
    [popupWindow makeKeyAndOrderFront:nil];
    [NSApp activateIgnoringOtherApps:YES];
    return popupWebView;
}

- (void)webView:(WKWebView *)webView didFinishNavigation:(WKNavigation *)navigation {
    (void)navigation;
    if (self.closed) {
        return;
    }
    NSString *raw = webView.URL.absoluteString ?: @"";
    if (self.visible && raw.length > 0 && !qdIsBenignBlankURL(raw)) {
        qdWebviewURLEvent(self.token, (char *)[raw UTF8String]);
    }
    qdWebviewPageLoaded(self.token, (char *)[raw UTF8String]);
}

- (void)webView:(WKWebView *)webView didFailNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    (void)webView;
    (void)navigation;
    if (self.closed || qdIsIgnoredNavError(error)) {
        return;
    }
    NSString *msg = error.localizedDescription ?: @"navigation failed";
    qdWebviewPageFailed(self.token, (char *)[msg UTF8String]);
}

- (void)webView:(WKWebView *)webView didFailProvisionalNavigation:(WKNavigation *)navigation withError:(NSError *)error {
    (void)webView;
    (void)navigation;
    if (self.closed || qdIsIgnoredNavError(error)) {
        return;
    }
    NSString *msg = error.localizedDescription ?: @"provisional navigation failed";
    qdWebviewPageFailed(self.token, (char *)[msg UTF8String]);
}

@end

char *qv_wkwebview_version(void) {
    @autoreleasepool {
        if (NSClassFromString(@"WKWebView") == nil) {
            return NULL;
        }
        NSString *osVer = [[NSProcessInfo processInfo] operatingSystemVersionString];
        NSString *ver = [NSString stringWithFormat:@"WKWebView (macOS %@)", osVer ?: @"unknown"];
        return strdup([ver UTF8String]);
    }
}

void qv_wv_open(uintptr_t token,
                const char *uuidStr,
                const char *startURL,
                const char *title,
                int width,
                int height,
                int visible,
                int enforceNavAllowlist,
                const char *sharedUUID) {
    NSString *nsUUID = uuidStr ? [NSString stringWithUTF8String:uuidStr] : @"";
    NSString *nsURL = startURL ? [NSString stringWithUTF8String:startURL] : @"";
    NSString *nsTitle = title ? [NSString stringWithUTF8String:title] : @"QuotaVault";
    NSString *nsShared = sharedUUID ? [NSString stringWithUTF8String:sharedUUID] : @"";
    dispatch_async(dispatch_get_main_queue(), ^{ @autoreleasepool {
        QDWebviewController *ctrl = [QDWebviewController new];
        ctrl.token = token;
        ctrl.visible = (visible != 0);
        ctrl.enforceAllowlist = (enforceNavAllowlist != 0);
        ctrl.sharedUUID = nsShared;

        WKWebViewConfiguration *config = [WKWebViewConfiguration new];
        config.applicationNameForUserAgent = @"Version/18.4 Safari/605.1.15";
        config.preferences.javaScriptCanOpenWindowsAutomatically = YES;
        if (@available(macOS 14.0, *)) {
            NSUUID *uuid = [[NSUUID alloc] initWithUUIDString:nsUUID];
            if (uuid != nil) {
                config.websiteDataStore = [WKWebsiteDataStore dataStoreForIdentifier:uuid];
            }
        }
        WKUserContentController *ucc = [WKUserContentController new];
        [ucc addScriptMessageHandler:ctrl name:@"quotavault"];
        config.userContentController = ucc;

        NSRect frame = visible
            ? NSMakeRect(0, 0, width, height)
            : NSMakeRect(-10000, -10000, width, height);
        NSWindowStyleMask style = visible
            ? (NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskResizable | NSWindowStyleMaskMiniaturizable)
            : NSWindowStyleMaskBorderless;

        NSWindow *win = [[NSWindow alloc] initWithContentRect:frame
                                                    styleMask:style
                                                      backing:NSBackingStoreBuffered
                                                        defer:NO];
        win.releasedWhenClosed = NO;
        win.title = nsTitle;
        if (!visible) {
            win.alphaValue = 0.0;
            win.opaque = NO;
            win.ignoresMouseEvents = YES;
            win.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces | NSWindowCollectionBehaviorIgnoresCycle;
        }

        WKWebView *wv = [[WKWebView alloc] initWithFrame:NSMakeRect(0, 0, width, height) configuration:config];
        wv.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
        wv.navigationDelegate = ctrl;
        wv.UIDelegate = ctrl;

        ctrl.window = win;
        ctrl.webView = wv;
        win.delegate = ctrl;
        win.contentView = wv;

        if (visible) {
            [wv addObserver:ctrl forKeyPath:@"URL" options:NSKeyValueObservingOptionNew context:NULL];
            ctrl.observingURL = YES;
        }

        qdControllers()[@(token)] = ctrl;

        if (visible) {
            win.level = NSFloatingWindowLevel;
            [win center];
            [win makeKeyAndOrderFront:nil];
            [NSApp activateIgnoringOtherApps:YES];
        } else {
            [win orderBack:nil];
        }

        NSURL *url = [NSURL URLWithString:nsURL];
        if (url == nil) {
            qdWebviewPageFailed(token, (char *)"invalid start URL");
            return;
        }
        NSURLRequest *request = [NSURLRequest requestWithURL:url];
        WKWebView *shared = nsShared.length > 0 ? qdSharedPage(nsShared) : nil;
        if (shared == nil) {
            [wv loadRequest:request];
            return;
        }
        // The page loads once the cookies are in place, or after a moment
        // regardless: a sign-in window must never stay blank.
        __block BOOL started = NO;
        dispatch_block_t start = ^{
            if (started || ctrl.closed) {
                return;
            }
            started = YES;
            [wv loadRequest:request];
        };
        qdCopySharedCookies(shared, wv, YES, start);
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 2 * NSEC_PER_SEC), dispatch_get_main_queue(), start);
    }});
}

void qv_wv_eval(uintptr_t token, const char *script) {
    NSString *nsScript = script ? [NSString stringWithUTF8String:script] : @"";
    dispatch_async(dispatch_get_main_queue(), ^{ @autoreleasepool {
        QDWebviewController *ctrl = qdControllers()[@(token)];
        if (ctrl == nil || ctrl.closed || ctrl.webView == nil) {
            return;
        }
        [ctrl.webView evaluateJavaScript:nsScript completionHandler:^(id result, NSError *error) {
            (void)result;
            if (error != nil && !ctrl.closed) {
                qdWebviewScriptMessage(token, (char *)"{\"kind\":\"error\",\"value\":\"eval failed\"}");
            }
        }];
    }});
}

void qv_wv_close(uintptr_t token) {
    dispatch_async(dispatch_get_main_queue(), ^{ @autoreleasepool {
        QDWebviewController *ctrl = qdControllers()[@(token)];
        if (ctrl != nil) {
            [ctrl closeAll];
        }
    }});
}

void qv_wv_clear_data(const char *uuidStr) {
    if (uuidStr == NULL) {
        return;
    }
    if (@available(macOS 14.0, *)) {
        // dataStoreForIdentifier is only valid inside a real app bundle; a test
        // binary has no bundle identifier and must not reach WebKit here.
        if ([[NSBundle mainBundle] bundleIdentifier] == nil) {
            return;
        }
        NSUUID *identifier = [[NSUUID alloc] initWithUUIDString:[NSString stringWithUTF8String:uuidStr]];
        if (identifier == nil) {
            return;
        }
        WKWebsiteDataStore *store = [WKWebsiteDataStore dataStoreForIdentifier:identifier];
        [store removeDataOfTypes:[WKWebsiteDataStore allWebsiteDataTypes]
                  modifiedSince:[NSDate dateWithTimeIntervalSince1970:0]
              completionHandler:^{}];
    }
}
