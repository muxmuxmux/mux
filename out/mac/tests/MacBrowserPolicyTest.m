#import "../MacBrowserWebView.m"
#include <stdio.h>
#include <stdlib.h>

static void requirePolicy(BOOL test, NSString *label) {
    if (test) return;
    fprintf(stderr, "Unexpected Browser policy for %s\n", label.UTF8String);
    exit(1);
}

int main(void) {
    @autoreleasepool {
        NSArray<NSString *> *allowed = @[@"https://fixtures.example.com/docs",
            @"https://fixtures.example.com:443/docs?q=1#chapter"];
        NSArray<NSString *> *blocked = @[@"http://fixtures.example.com", @"https://127.0.0.1",
            @"https://[::1]", @"https://fixtures.local", @"https://fixtures.example.com:8443",
            @"https://user@fixtures.example.com", @"https://user:pass@fixtures.example.com",
            @"file:///fixture.html", @"javascript:alert(1)", @"https://a-.example.com"];
        for (NSString *address in allowed) requirePolicy(browserAllowsAddress([NSURL URLWithString:address]), address);
        for (NSString *address in blocked) requirePolicy(!browserAllowsAddress([NSURL URLWithString:address]), address);

        NSURL *first = [NSURL URLWithString:@"https://fixtures.example.com/docs#before"];
        NSURL *second = [NSURL URLWithString:@"https://fixtures.example.com/docs#after"];
        NSURL *redirect = [NSURL URLWithString:@"https://fixtures.example.com/other"];
        requirePolicy(browserOnlyFragmentChanged(first, second), @"same document");
        requirePolicy(!browserOnlyFragmentChanged(first, redirect), @"different document");
        requirePolicy(!browserOnlyFragmentChanged(first, first), @"same URL");

        requirePolicy(browserAllowsNavigationMethod(WKNavigationTypeReload, @"GET", YES), @"GET reload");
        requirePolicy(browserAllowsNavigationMethod(WKNavigationTypeBackForward, @"HEAD", YES), @"HEAD history");
        requirePolicy(!browserAllowsNavigationMethod(WKNavigationTypeReload, @"POST", YES), @"POST reload");
        requirePolicy(!browserAllowsNavigationMethod(WKNavigationTypeBackForward, @"POST", NO), @"native POST history");
        requirePolicy(!browserAllowsNavigationMethod(WKNavigationTypeFormResubmitted, @"GET", NO), @"form resubmission");
        requirePolicy(!browserAllowsNavigationMethod(WKNavigationTypeOther, @"POST", YES), @"POST during history");
        requirePolicy(!browserAllowsNavigationMethod(WKNavigationTypeReload, nil, YES), @"unknown reload method");
        requirePolicy(browserAllowsNavigationMethod(WKNavigationTypeFormSubmitted, @"POST", NO), @"initial manual POST");
    }
    return 0;
}
