import AppKit
import Foundation
import JavaScriptCore
import WebKit

private struct Source: Decodable {
    let type: String
    let name: String
    let domain: String
}

private struct Field: Decodable {
    let id: String
    let required: Bool
    let pattern: String
    let sources: [Source]

    func accepts(_ value: String) -> Bool {
        !value.isEmpty && (pattern.isEmpty || value.range(of: pattern, options: .regularExpression) != nil)
    }
}

private struct Request: Decodable {
    let network: String
    let url: URL
    let fields: [Field]

    var domains: [String] {
        switch network {
        case "messenger": return ["messenger.com", "facebook.com"]
        case "instagram": return ["instagram.com"]
        case "x": return ["x.com", "twitter.com"]
        case "reddit": return ["reddit.com"]
        case "slack": return ["slack.com"]
        default: return []
        }
    }

    func includes(_ host: String) -> Bool {
        let name = host.lowercased()
        return domains.contains { name == $0 || name.hasSuffix("." + $0) }
    }

    func permits(_ url: URL) -> Bool {
        url.scheme == "https" && url.user == nil && url.password == nil && (url.port ?? 443) == 443 &&
            (url.host.map(includes) ?? false)
    }

    var valid: Bool {
        permits(url) && !fields.isEmpty && fields.count <= 32 && Set(fields.map(\.id)).count == fields.count &&
            fields.allSatisfy { field in
                !field.id.isEmpty && !field.sources.isEmpty && field.sources.allSatisfy {
                    if $0.type == "special" {
                        return network == "slack" && field.id == "auth_token" && $0.name == "fi.mau.slack.auth_token"
                    }
                    return $0.type == "cookie" && !$0.name.isEmpty &&
                        ($0.domain.isEmpty || includes($0.domain.trimmingCharacters(in: CharacterSet(charactersIn: "."))))
                }
            }
    }

    func values(from cookies: [HTTPCookie], at page: URL, slackToken: String? = nil) -> [String: String]? {
        guard permits(page), let host = page.host?.lowercased() else { return nil }
        let ordered = cookies.sorted { $0.path.count > $1.path.count }
        var values: [String: String] = [:]
        for field in fields {
            for source in field.sources {
                if source.type == "special" {
                    if network == "slack", let slackToken, field.accepts(slackToken) {
                        values[field.id] = slackToken
                        break
                    }
                    continue
                }
                let expected = source.domain.lowercased().trimmingCharacters(in: CharacterSet(charactersIn: "."))
                let cookie = ordered.first { cookie in
                    let domain = cookie.domain.lowercased().trimmingCharacters(in: CharacterSet(charactersIn: "."))
                    let cookieHost = expected.isEmpty ? host : expected
                    let matches = cookieHost == domain || cookieHost.hasSuffix("." + domain)
                    return cookie.name == source.name && includes(domain) && matches &&
                        field.accepts(cookie.value) && (cookie.expiresDate.map { $0 > Date() } ?? true)
                }
                if let cookie {
                    values[field.id] = cookie.value
                    break
                }
            }
            if field.required && values[field.id] == nil { return nil }
        }
        return values.isEmpty ? nil : values
    }
}

// Only the user-selected workspace is considered when several Slack teams share this window.
private let slackTokenScript = #"""
(() => {
    try {
        const config = JSON.parse(localStorage.getItem("localConfig_v2") || "{}");
        const teams = Object.entries(config.teams || {}).filter(([, team]) =>
            typeof team?.token === "string" && team.token.startsWith("xoxc-"));
        const active = location.pathname.match(/^\/client\/([A-Z0-9]+)(?:\/|$)/)?.[1];
        const eligible = active ? teams.filter(([key, team]) =>
            active === key || active === team.id || active === team.team_id) : teams;
        return eligible.length === 1 ? eligible[0][1].token : null;
    } catch {
        return null;
    }
})()
"""#

private final class SignInWindow: NSObject, WKNavigationDelegate, NSWindowDelegate {
    let request: Request
    let window: NSWindow
    let web: WKWebView
    let notice = NSTextField(labelWithString: "After signing in, click Continue.")
    lazy var proceed = NSButton(title: "Continue", target: self, action: #selector(continueSignIn))

    init(_ request: Request) {
        self.request = request
        let configuration = WKWebViewConfiguration()
        configuration.websiteDataStore = .nonPersistent()
        web = WKWebView(frame: .zero, configuration: configuration)
        window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 850, height: 700),
                          styleMask: [.titled, .closable, .resizable, .miniaturizable],
                          backing: .buffered, defer: false)
        super.init()
        window.title = "mux account sign-in"
        window.delegate = self
        web.navigationDelegate = self
        let cancel = NSButton(title: "Cancel", target: self, action: #selector(cancelSignIn))
        let controls = NSStackView(views: [notice, NSView(), cancel, proceed])
        controls.spacing = 10
        let panel = NSStackView(views: [web, controls])
        panel.orientation = .vertical
        panel.alignment = .width
        panel.edgeInsets = NSEdgeInsets(top: 8, left: 8, bottom: 8, right: 8)
        panel.spacing = 8
        web.setContentHuggingPriority(.defaultLow, for: .vertical)
        controls.setContentHuggingPriority(.required, for: .vertical)
        window.contentView = panel
        window.minSize = NSSize(width: 550, height: 440)
    }

    func show() {
        window.center()
        window.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
        web.load(URLRequest(url: request.url))
    }

    func webView(_ webView: WKWebView, decidePolicyFor navigationAction: WKNavigationAction,
                 decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        guard navigationAction.targetFrame?.isMainFrame != false else {
            decisionHandler(.allow)
            return
        }
        guard let url = navigationAction.request.url, request.permits(url) else {
            notice.stringValue = "This page is outside the provider’s sign-in domains."
            decisionHandler(.cancel)
            return
        }
        if navigationAction.targetFrame == nil {
            decisionHandler(.cancel)
            web.load(navigationAction.request)
        } else {
            decisionHandler(.allow)
        }
    }

    func webView(_ webView: WKWebView, didCommit navigation: WKNavigation!) {
        if let host = webView.url?.host, request.includes(host) {
            window.title = "mux sign-in · " + host
        }
    }

    @objc func continueSignIn() {
        guard let page = web.url, request.permits(page) else { return }
        proceed.isEnabled = false
        if request.network == "slack" {
            web.evaluateJavaScript(slackTokenScript) { [weak self] value, _ in
                self?.finishSignIn(at: page, slackToken: value as? String)
            }
        } else {
            finishSignIn(at: page, slackToken: nil)
        }
    }

    private func finishSignIn(at page: URL, slackToken: String?) {
        web.configuration.websiteDataStore.httpCookieStore.getAllCookies { [weak self] cookies in
            guard let self else { return }
            defer { self.proceed.isEnabled = true }
            guard self.web.url == page,
                  let values = self.request.values(from: cookies, at: page, slackToken: slackToken),
                  let encoded = try? JSONEncoder().encode(values), encoded.count < 12_000 else {
                self.notice.stringValue = self.request.network == "slack"
                    ? "Open the Slack workspace you want and try again."
                    : "Sign-in is incomplete. Finish it here, then click Continue."
                return
            }
            FileHandle.standardOutput.write(encoded)
            exit(0)
        }
    }

    @objc func cancelSignIn() { exit(1) }

    func windowWillClose(_ notification: Notification) { cancelSignIn() }
}

private func selfTest() -> Bool {
    let request = Request(network: "instagram", url: URL(string: "https://www.instagram.com/")!, fields: [
        Field(id: "session", required: true, pattern: "", sources: [
            Source(type: "cookie", name: "sessionid", domain: "instagram.com")
        ])
    ])
    func cookie(_ domain: String) -> HTTPCookie {
        HTTPCookie(properties: [.domain: domain, .path: "/", .name: "sessionid", .value: "fixture"])!
    }
    let foreign = URL(string: "https://instagram.com.example.org/")!
    let sibling = URL(string: "https://instagram.com:1234/")!
    guard let js = JSContext() else { return false }
    js.evaluateScript(#"""
        const localStorage = { getItem: () => '{"teams":{"T1":{"token":"xoxc-fixture1"},"T2":{"token":"xoxc-fixture2"}}}' };
        const location = { pathname: "/client/T2/channel" };
        """#)
    guard js.evaluateScript(slackTokenScript).toString() == "xoxc-fixture2" else { return false }
    js.evaluateScript(#"location.pathname = "/signin";"#)
    guard js.evaluateScript(slackTokenScript).isNull else { return false }
    return request.valid && request.values(from: [cookie(".instagram.com")], at: request.url) == ["session": "fixture"] &&
        request.values(from: [cookie("example.org")], at: request.url) == nil &&
        request.values(from: [cookie(".instagram.com")], at: foreign) == nil && !request.permits(sibling)
}

if CommandLine.arguments == [CommandLine.arguments[0], "--self-test"] {
    exit(selfTest() ? 0 : 2)
}
guard CommandLine.arguments.count == 1,
      let raw = try? FileHandle.standardInput.read(upToCount: 64_000),
      let request = try? JSONDecoder().decode(Request.self, from: raw), request.valid else { exit(2) }
let app = NSApplication.shared
app.setActivationPolicy(.accessory)
private let controller = SignInWindow(request)
controller.show()
app.run()
