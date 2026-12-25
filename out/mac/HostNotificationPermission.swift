import CoreFoundation
import CoreGraphics
import Darwin
import Foundation
import ImageIO
import UserNotifications

enum HostNotificationAuthorization: String, Encodable {
    case undetermined, denied, authorized, provisional, ephemeral, unavailable, unknown

    init(_ status: UNAuthorizationStatus) {
        switch status {
        case .notDetermined: self = .undetermined
        case .denied: self = .denied
        case .authorized: self = .authorized
        case .provisional: self = .provisional
        // Ephemeral is unavailable to macOS callers, but has a defined wire value.
        @unknown default: self = status.rawValue == 4 ? .ephemeral : .unknown
        }
    }
}

struct HostNotificationPresentation {
    let authorization: HostNotificationAuthorization
    let alerts: Bool
    let allowsPreviews: Bool
    let allowsSenderPictures: Bool

    init(authorization: HostNotificationAuthorization, alerts: Bool = false, allowsPreviews: Bool = false,
         allowsSenderPictures: Bool = false) {
        self.authorization = authorization
        self.alerts = alerts
        self.allowsPreviews = allowsPreviews
        self.allowsSenderPictures = allowsSenderPictures
    }

    init(_ settings: UNNotificationSettings) {
        authorization = HostNotificationAuthorization(settings.authorizationStatus)
        alerts = settings.alertSetting == .enabled && settings.alertStyle != .none
        // macOS decides whether When Unlocked is displayable at presentation time.
        allowsPreviews = settings.showPreviewsSetting == .always || settings.showPreviewsSetting == .whenAuthenticated
        // Only attach a picture when the user permits previews even on the lock screen.
        allowsSenderPictures = settings.showPreviewsSetting == .always
    }
}

struct HostNotificationPermissionStatus: Encodable {
    let authorization: HostNotificationAuthorization
    let alerts: Bool
    let requesting: Bool
    let requestFailed: Bool
    let requestError: HostNotificationError?
}

struct HostNotificationError: Encodable, Equatable {
    let domain: String
    let code: Int

    init?(_ error: Error) {
        let error = error as NSError
        switch error.domain {
        case UNErrorDomain, NSCocoaErrorDomain, NSPOSIXErrorDomain, NSOSStatusErrorDomain, NSMachErrorDomain:
            domain = error.domain
            code = error.code
        default:
            return nil
        }
    }
}

struct HostNotificationActivity: Encodable {
    var incomingItems = 0
    var allowedItems = 0
    var categorySuppressedItems = 0
    var profileSuppressedItems = 0
    var otherSuppressedItems = 0
    var routedToWindow = 0
    var failedWindowHandoffs = 0
    var headlessPermissionSkips = 0
    var enqueuedAdds = 0
    var invokedAdds = 0
    var acceptedAdds = 0
    var rejectedAdds = 0
    var lastAddErrorClass: String?
    var foregroundPresentationRequests = 0
    var retainedRecentNotifications: Int?
    var windowPreviewsWithoutPermit = 0
    var windowPreviewsUnavailable = 0
    var windowPreviewsDisabled = 0
    var windowPreviewsSubmitted = 0
}

enum WindowPreviewOutcome: String {
    case noPermit = "no_permit", invalidPermit = "invalid_or_expired_permit"
    case originUnavailable = "origin_unavailable", originProfile = "origin_profile"
    case originIncognito = "origin_incognito", originNoSafeContent = "origin_no_safe_content"
    case systemPreviewHidden = "system_preview_hidden_or_unknown", systemAuthorization = "system_authorization"
    case settingsTimeout = "settings_timeout", previewDeadline = "preview_deadline"
    case coreWithheld = "core_withheld", connectionFailed = "redemption_connection_failed"
    case responseInvalid = "redemption_response_invalid", invalidContent = "preview_content_invalid"
    case submitted, submittedWithPicture = "submitted_with_picture", attachmentRejected = "attachment_rejected"
    case handoffInvalid = "window_handoff_invalid"
}

enum WindowPreviewRedemption {
    case preview([String: Any])
    case withheld, connectionFailed, timedOut, invalidResponse
}

struct HostNotificationBackend {
    let settings: (@escaping (HostNotificationPresentation) -> Void) -> Void
    let request: (UNAuthorizationOptions, @escaping (Bool, Error?) -> Void) -> Void
    let add: (UNNotificationRequest, @escaping (Error?) -> Void) -> Void
    let deliveredIdentifiers: (@escaping ([String]) -> Void) -> Void

    init(settings: @escaping (@escaping (HostNotificationPresentation) -> Void) -> Void,
         request: @escaping (UNAuthorizationOptions, @escaping (Bool, Error?) -> Void) -> Void,
         add: @escaping (UNNotificationRequest, @escaping (Error?) -> Void) -> Void,
         deliveredIdentifiers: @escaping (@escaping ([String]) -> Void) -> Void) {
        self.settings = settings
        self.request = request
        self.add = add
        self.deliveredIdentifiers = deliveredIdentifiers
    }

    init(center: UNUserNotificationCenter) {
        self.init(settings: { completion in
            center.getNotificationSettings { completion(HostNotificationPresentation($0)) }
        }, request: { options, completion in
            center.requestAuthorization(options: options, completionHandler: completion)
        }, add: { request, completion in
            center.add(request, withCompletionHandler: completion)
        }, deliveredIdentifiers: { completion in
            center.getDeliveredNotifications { notifications in
                completion(notifications.map { $0.request.identifier })
            }
        })
    }
}

final class HostNotificationPermission {
    private let lock = NSLock()
    private var backend: HostNotificationBackend?
    private var requesting = false
    private var requestFailed = false
    private var requestError: HostNotificationError?
    private var counters = HostNotificationActivity()
    private var recentAcceptedIdentifiers: [String] = []
    private let systemQueue: DispatchQueue
    private let settingsTimeout: DispatchTimeInterval
    private let previewQueue: DispatchQueue
    private let onWindowPreview: (Bool, WindowPreviewOutcome) -> Void
    private let onDeliveryFailure: (String) -> Void

    init(systemQueue: DispatchQueue = .main, settingsTimeout: DispatchTimeInterval = .seconds(1),
         previewQueue: DispatchQueue = .global(qos: .userInitiated),
         onWindowPreview: @escaping (Bool, WindowPreviewOutcome) -> Void = { _, _ in },
         onDeliveryFailure: @escaping (String) -> Void) {
        self.systemQueue = systemQueue
        self.previewQueue = previewQueue
        self.settingsTimeout = settingsTimeout
        self.onWindowPreview = onWindowPreview
        self.onDeliveryFailure = onDeliveryFailure
    }

    func install(_ backend: HostNotificationBackend) {
        lock.withLock { self.backend = backend }
    }

    var available: Bool {
        lock.withLock { backend != nil }
    }

    func status() -> HostNotificationPermissionStatus {
        let backend = lock.withLock { self.backend }
        let presentation = backend.map(readSettings) ?? HostNotificationPresentation(authorization: .unavailable)
        return lock.withLock {
            HostNotificationPermissionStatus(authorization: presentation.authorization, alerts: presentation.alerts,
                                             requesting: requesting, requestFailed: requestFailed, requestError: requestError)
        }
    }

    func activity() -> HostNotificationActivity {
        let (backend, counts, recent) = lock.withLock { (self.backend, counters, Set(recentAcceptedIdentifiers)) }
        guard let backend, let delivered = readOnSystemQueue(backend.deliveredIdentifiers) else { return counts }
        var snapshot = counts
        snapshot.retainedRecentNotifications = recent.intersection(delivered).count
        return snapshot
    }

    func allowedIncomingItem(_ event: [String: Any]) -> (id: Int, kind: String?)? {
        guard event["type"] as? String == "item.added",
              let item = event["item"] as? [String: Any], item["from_me"] as? Bool != true,
              let itemID = item["id"] as? Int else { return nil }
        let allowedCategory = event["system_allowed"] as? Bool != false
        let notify = event["notify"] as? Bool == true
        let delivery = event["delivery"] as? String
        lock.withLock {
            counters.incomingItems += 1
            if !allowedCategory {
                counters.categorySuppressedItems += 1
            } else if notify {
                counters.allowedItems += 1
            } else if delivery == "off" || delivery == "held" {
                counters.profileSuppressedItems += 1
            } else {
                counters.otherSuppressedItems += 1
            }
        }
        guard allowedCategory, notify else { return nil }
        return (itemID, item["kind"] as? String)
    }

    func recordForegroundPresentationRequest() {
        lock.withLock { counters.foregroundPresentationRequests += 1 }
    }

    func recordWindowHandoff(_ sent: Bool) {
        lock.withLock {
            if sent { counters.routedToWindow += 1 }
            else { counters.failedWindowHandoffs += 1 }
        }
    }

    // Called by a socket worker. Only the user's explicit action enters this path.
    func requestAuthorization() -> Bool {
        let claimed = lock.withLock { () -> (HostNotificationBackend?, Bool) in
            guard let backend else { return (nil, false) }
            guard !requesting else { return (nil, true) }
            requesting = true
            requestFailed = false
            requestError = nil
            return (backend, true)
        }
        guard let backend = claimed.0 else { return claimed.1 }
        let presentation = readSettings(backend)
        guard presentation.authorization == .undetermined else {
            finishRequest(failed: presentation.authorization == .unknown)
            return true
        }

        systemQueue.async {
            backend.request([.alert, .badge, .sound]) { _, error in
                self.finishRequest(failed: error != nil, requestError: error.flatMap(HostNotificationError.init))
            }
        }
        return true
    }

    func deliver(_ request: UNNotificationRequest) {
        let backend = lock.withLock { () -> HostNotificationBackend? in
            guard let backend = self.backend else { return nil }
            counters.enqueuedAdds += 1
            return backend
        }
        guard let backend else {
            MacRequestPictures.discard(request)
            return
        }
        systemQueue.async { self.add(request, using: backend, fallback: MacRequestPictures.withoutPicture(request)) }
    }

    private func add(_ request: UNNotificationRequest, using backend: HostNotificationBackend,
                     picture: MacNotificationPicture? = nil, fallback: UNNotificationRequest? = nil) {
        lock.withLock { counters.invokedAdds += 1 }
        // Read before the add: an accepted attachment no longer points at the temporary file.
        let pictures = MacRequestPictures.files(in: request)
        backend.add(request) { error in
            picture?.remove()
            if error != nil { MacRequestPictures.discard(pictures) }
            let errorClass = error.map(Self.deliveryErrorClass)
            self.lock.withLock {
                if let errorClass {
                    self.counters.rejectedAdds += 1
                    self.counters.lastAddErrorClass = errorClass
                } else {
                    self.counters.acceptedAdds += 1
                    if self.recentAcceptedIdentifiers.count == 32 { self.recentAcceptedIdentifiers.removeFirst() }
                    self.recentAcceptedIdentifiers.append(request.identifier)
                }
            }
            if let errorClass { self.onDeliveryFailure(errorClass) }
            // An explicit attachment rejection did not post an alert. Submit one plain alert.
            if errorClass == "attachment", let fallback {
                self.recordWindowPreview(.attachmentRejected, for: fallback)
                self.add(fallback, using: backend)
            }
        }
    }

    private func recordWindowPreview(_ outcome: WindowPreviewOutcome, for request: UNNotificationRequest) {
        guard request.identifier.hasPrefix("message-") else { return }
        onWindowPreview(MacMessageNotifications.isEmail(request), outcome)
    }

    func deliverWindow(_ request: UNNotificationRequest, redeem: @escaping (String, DispatchTime) -> WindowPreviewRedemption) {
        guard let permit = MacMessageNotifications.permit(in: request) else {
            let outcome = MacMessageNotifications.noPermitOutcome(request)
            if request.identifier.hasPrefix("message-") {
                lock.withLock {
                    if outcome == .invalidPermit { counters.windowPreviewsUnavailable += 1 }
                    else { counters.windowPreviewsWithoutPermit += 1 }
                }
            }
            recordWindowPreview(outcome, for: request)
            deliver(MacMessageNotifications.nativeRequest(request))
            return
        }
        guard let backend = lock.withLock({ self.backend }) else { return }
        let attempt = WindowPreviewAttempt()
        let generic = MacMessageNotifications.nativeRequest(request)
        let deadline = DispatchTime.now() + settingsTimeout
        systemQueue.asyncAfter(deadline: deadline) {
            guard let outcome = attempt.timeout() else { return }
            self.lock.withLock { self.counters.windowPreviewsUnavailable += 1 }
            self.recordWindowPreview(outcome, for: request)
            self.deliver(generic)
        }
        systemQueue.async {
            backend.settings { presentation in
                switch presentation.authorization {
                case .authorized, .provisional, .ephemeral:
                    if !presentation.allowsPreviews {
                        if attempt.finish() {
                            self.lock.withLock { self.counters.windowPreviewsDisabled += 1 }
                            self.recordWindowPreview(.systemPreviewHidden, for: request)
                            self.deliver(generic)
                        }
                    } else if attempt.beginRedeem() {
                        self.previewQueue.async {
                            guard DispatchTime.now() < deadline, attempt.isPending else { return }
                            let picture = presentation.allowsSenderPictures
                                ? MacMessageNotifications.prepareSenderPicture(in: request) : nil
                            guard DispatchTime.now() < deadline, attempt.isPending else {
                                picture?.remove()
                                return
                            }
                            // Redeem after local image preparation. Core confirms the same picture
                            // and the currently authorized preview together before native submission.
                            let response = redeem(permit, deadline)
                            guard attempt.finish() else {
                                picture?.remove()
                                return
                            }
                            let beforeDeadline = DispatchTime.now() < deadline
                            let stillValid = MacMessageNotifications.permit(in: request) != nil
                            let decision: (preview: [String: Any]?, failure: WindowPreviewOutcome)
                            switch response {
                            case .preview(let content): decision = (content, .invalidContent)
                            case .withheld: decision = (nil, .coreWithheld)
                            case .connectionFailed: decision = (nil, .connectionFailed)
                            case .timedOut: decision = (nil, .previewDeadline)
                            case .invalidResponse: decision = (nil, .responseInvalid)
                            }
                            let (submitted, hasPreview, attached) = MacMessageNotifications.nativeRequestResult(
                                request, preview: beforeDeadline && stillValid ? decision.preview : nil, picture: picture)
                            if !attached { picture?.remove() }
                            self.lock.withLock {
                                self.counters.enqueuedAdds += 1
                                if hasPreview { self.counters.windowPreviewsSubmitted += 1 }
                                else { self.counters.windowPreviewsUnavailable += 1 }
                            }
                            // The center is thread-safe. Submit here so no window queue sits
                            // between the current Core decision and the native add.
                            self.add(submitted, using: backend, picture: attached ? picture : nil,
                                     fallback: attached ? generic : nil)
                            let outcome: WindowPreviewOutcome
                            if hasPreview { outcome = attached ? .submittedWithPicture : .submitted }
                            else if !beforeDeadline { outcome = .previewDeadline }
                            else if !stillValid { outcome = .invalidPermit }
                            else { outcome = decision.failure }
                            self.recordWindowPreview(outcome, for: request)
                        }
                    }
                case .denied, .undetermined:
                    if attempt.finish() { self.recordWindowPreview(.systemAuthorization, for: request) }
                default:
                    if attempt.finish() {
                        self.lock.withLock { self.counters.windowPreviewsUnavailable += 1 }
                        self.recordWindowPreview(.systemAuthorization, for: request)
                        self.deliver(generic)
                    }
                }
            }
        }
    }

    func deliverWhenAuthorized(_ request: UNNotificationRequest) {
        guard let backend = lock.withLock({ self.backend }) else {
            lock.withLock { counters.headlessPermissionSkips += 1 }
            MacRequestPictures.discard(request)
            return
        }
        systemQueue.async {
            backend.settings { presentation in
                switch presentation.authorization {
                case .authorized, .provisional, .ephemeral:
                    self.deliver(MacMessageNotifications.nativeRequest(request))
                default:
                    self.lock.withLock { self.counters.headlessPermissionSkips += 1 }
                    MacRequestPictures.discard(request)
                }
            }
        }
    }

    private func finishRequest(failed: Bool, requestError: HostNotificationError? = nil) {
        lock.withLock {
            requesting = false
            requestFailed = failed
            self.requestError = requestError
        }
    }

    private func readSettings(_ backend: HostNotificationBackend) -> HostNotificationPresentation {
        readOnSystemQueue(backend.settings) ?? HostNotificationPresentation(authorization: .unknown)
    }

    private func readOnSystemQueue<Value>(_ read: @escaping (@escaping (Value) -> Void) -> Void) -> Value? {
        // Never block the same queue that invokes UserNotifications. Callers are socket workers.
        let ready = DispatchSemaphore(value: 0)
        let resultLock = NSLock()
        var result: Value?
        systemQueue.async {
            read { value in
                resultLock.withLock { result = value }
                ready.signal()
            }
        }
        guard ready.wait(timeout: .now() + settingsTimeout) == .success else { return nil }
        return resultLock.withLock { result }
    }

    static func foregroundOptions(for content: UNNotificationContent) -> UNNotificationPresentationOptions {
        content.sound == nil ? [.banner, .list] : [.banner, .list, .sound]
    }

    private static func deliveryErrorClass(_ error: Error) -> String {
        let error = error as NSError
        guard error.domain == UNErrorDomain else { return "other" }
        switch error.code {
        case 1: return "permission"
        case 100...105: return "attachment"
        case 1400...1401: return "request"
        case 1500...1501: return "content"
        case 1600: return "badge"
        default: return "notification-center"
        }
    }
}

// Exactly one add may leave the bounded settings/redeem flow.
private final class WindowPreviewAttempt {
    private let lock = NSLock()
    private var redeeming = false
    private var finished = false

    var isPending: Bool { lock.withLock { !finished } }

    func beginRedeem() -> Bool {
        lock.withLock {
            guard !finished, !redeeming else { return false }
            redeeming = true
            return true
        }
    }

    func finish() -> Bool {
        lock.withLock {
            guard !finished else { return false }
            finished = true
            return true
        }
    }

    func timeout() -> WindowPreviewOutcome? {
        lock.withLock {
            guard !finished else { return nil }
            finished = true
            return redeeming ? .previewDeadline : .settingsTimeout
        }
    }
}

enum MacMessageNotifications {
    static let matterCategory = "mux.matter"
    static let matterLinkKey = "mux_matter_link"
    private static let untilKey = "mux_preview_until"
    private static let tokenKey = "mux_preview_token"
    private static let avatarKey = "mux_preview_avatar_hint"
    private static let outcomeKey = "mux_preview_outcome"

    static func subscriberFrame(_ data: Data, event: [String: Any]) -> Data? {
        guard event["desktop_preview"] != nil || event["desktop_preview_outcome"] != nil else { return data }
        var shared = event
        shared.removeValue(forKey: "desktop_preview")
        shared.removeValue(forKey: "desktop_preview_outcome")
        return try? JSONSerialization.data(withJSONObject: shared)
    }

    static func request(for event: [String: Any], id: Int, kind: String?, now: Int64? = nil) -> UNNotificationRequest {
        let now = now ?? wallTime()
        let content = UNMutableNotificationContent()
        content.title = "mux"
        content.body = genericBody(kind)
        if let preview = event["desktop_preview"] as? [String: Any],
           integer(preview["version"]) == 1,
           integer(preview["item_id"]) == Int64(id),
           let conversation = integer(event["conversation_id"]), conversation > 0,
           integer(preview["conversation_id"]) == conversation,
           let expiry = integer(preview["expires_ts"]), expiry > now, expiry <= now + 20_000,
           let token = preview["token"] as? String, isPreviewToken(token),
           let kind, ["message", "email", "reaction_activity", "tracking", "github"].contains(kind) {
            content.userInfo = [untilKey: expiry, tokenKey: token]
            if let path = preview["avatar_hint"] as? String, path.utf8.count <= 2048,
               ["message", "email", "reaction_activity"].contains(kind) {
                content.userInfo[avatarKey] = path
            }
        } else if event["desktop_preview"] != nil {
            content.userInfo[outcomeKey] = WindowPreviewOutcome.invalidPermit.rawValue
        } else if let reason = event["desktop_preview_outcome"] as? String,
                  let outcome = WindowPreviewOutcome(rawValue: reason) {
            switch outcome {
            case .originUnavailable, .originProfile, .originIncognito, .originNoSafeContent:
                content.userInfo[outcomeKey] = reason
            default: break
            }
        }
        return UNNotificationRequest(identifier: "message-\(id)", content: content, trigger: nil)
    }

    static func matterRequest(for event: [String: Any], now: Int64? = nil) -> UNNotificationRequest? {
        let now = now ?? wallTime()
        guard let url = matterURL(event["link"]), let token = event["token"] as? String, isPreviewToken(token),
              let expires = integer(event["expires_ts"]), now < expires, expires <= now + 20_000 else { return nil }
        let content = UNMutableNotificationContent()
        content.title = "Mux AI"
        content.body = "Open Matter"
        content.categoryIdentifier = matterCategory
        content.userInfo = [matterLinkKey: url.absoluteString, untilKey: expires, tokenKey: token]
        return UNNotificationRequest(identifier: "matter-\(UUID().uuidString)", content: content, trigger: nil)
    }

    static func matterURL(_ raw: Any?) -> URL? {
        guard let link = raw as? String, link.utf8.count <= 2110,
              link.range(of: #"^mux-local://v1/[A-Za-z0-9_-]{1,2048}[.][A-Za-z0-9_-]{43}$"#,
                         options: .regularExpression) == (link.startIndex..<link.endIndex) else { return nil }
        return URL(string: link)
    }

    static func permit(in request: UNNotificationRequest, now: Int64? = nil) -> String? {
        let now = now ?? wallTime()
        guard let expiry = integer(request.content.userInfo[untilKey]), expiry > now, expiry <= now + 20_000,
              let token = request.content.userInfo[tokenKey] as? String, isPreviewToken(token) else { return nil }
        return token
    }

    static func isPreviewToken(_ value: String) -> Bool {
        value.utf8.count == 32 && value.utf8.allSatisfy { (48...57).contains($0) || (97...102).contains($0) }
    }

    static func nativeRequest(_ request: UNNotificationRequest, preview: [String: Any]? = nil,
                              now: Int64? = nil) -> UNNotificationRequest {
        nativeRequestResult(request, preview: preview, now: now).0
    }

    fileprivate static func hasPreviewMetadata(_ request: UNNotificationRequest) -> Bool {
        request.content.userInfo[untilKey] != nil || request.content.userInfo[tokenKey] != nil ||
            request.content.userInfo[avatarKey] != nil || request.content.userInfo[outcomeKey] != nil
    }

    fileprivate static func noPermitOutcome(_ request: UNNotificationRequest) -> WindowPreviewOutcome {
        if let reason = request.content.userInfo[outcomeKey] as? String,
           let outcome = WindowPreviewOutcome(rawValue: reason) { return outcome }
        return hasPreviewMetadata(request) ? .invalidPermit : .noPermit
    }

    fileprivate static func isEmail(_ request: UNNotificationRequest) -> Bool {
        request.content.body == genericBody("email")
    }

    fileprivate static func prepareSenderPicture(in request: UNNotificationRequest) -> MacNotificationPicture? {
        guard permit(in: request) != nil, let path = request.content.userInfo[avatarKey] as? String else { return nil }
        return MacNotificationPicture.make(localPath: path)
    }

    fileprivate static func nativeRequestResult(_ request: UNNotificationRequest, preview: [String: Any]?,
                                                now: Int64? = nil, picture: MacNotificationPicture? = nil)
    -> (UNNotificationRequest, Bool, Bool) {
        guard hasPreviewMetadata(request) else { return (request, false, false) }
        let content = request.content.mutableCopy() as? UNMutableNotificationContent ?? UNMutableNotificationContent()
        content.userInfo.removeValue(forKey: untilKey)
        content.userInfo.removeValue(forKey: tokenKey)
        content.userInfo.removeValue(forKey: avatarKey)
        content.userInfo.removeValue(forKey: outcomeKey)
        var hasPreview = false
        var attached = false
        if permit(in: request, now: now) != nil,
           let title = preview?["title"] as? String, valid(title, limit: 100),
           let body = preview?["body"] as? String, valid(body, limit: 240) {
            hasPreview = true
            content.title = title
            content.body = body
            if request.content.categoryIdentifier == matterCategory && preview?["silent"] as? Bool != true {
                content.sound = .default
            }
            if let picture, let approved = preview?["sender_avatar_path"] as? String, picture.sourcePath == approved {
                content.attachments = [picture.attachment]
                attached = true
            }
        }
        return (UNNotificationRequest(identifier: request.identifier, content: content, trigger: request.trigger), hasPreview, attached)
    }

    private static func integer(_ raw: Any?) -> Int64? {
        guard let number = raw as? NSNumber, CFGetTypeID(number) != CFBooleanGetTypeID(),
              let value = number as? Int64, number.compare(NSNumber(value: value)) == .orderedSame else { return nil }
        return value
    }

    private static func valid(_ text: String, limit: Int) -> Bool {
        guard text.utf8.count <= 4 * limit, text.unicodeScalars.count <= limit,
              !text.trimmingCharacters(in: .whitespaces).isEmpty else { return false }
        return !text.unicodeScalars.contains {
            $0.properties.generalCategory == .control || (0x202a...0x202e).contains($0.value) ||
                (0x2066...0x2069).contains($0.value)
        }
    }

    private static func genericBody(_ kind: String?) -> String {
        switch kind {
        case "message": return "New message"
        case "email": return "New email"
        case "reaction_activity": return "New reaction"
        default: return "New notification"
        }
    }

    private static func wallTime() -> Int64 {
        Int64(Date().timeIntervalSince1970 * 1000)
    }
}

/// The temporary picture files that request notifications attach (MacRequestNotifications). The
/// center moves the file away when it accepts the notification; one it never took is removed here.
enum MacRequestPictures {
    static func files(in request: UNNotificationRequest) -> [URL] {
        let temporary = FileManager.default.temporaryDirectory.resolvingSymlinksInPath().path
        return request.content.attachments.map(\.url).filter {
            $0.isFileURL && $0.lastPathComponent.hasPrefix("mux-request-") &&
                $0.deletingLastPathComponent().resolvingSymlinksInPath().path == temporary
        }
    }

    /// The same notification without its request picture, nil when it carries none.
    static func withoutPicture(_ request: UNNotificationRequest) -> UNNotificationRequest? {
        guard !files(in: request).isEmpty,
              let content = request.content.mutableCopy() as? UNMutableNotificationContent else { return nil }
        content.attachments = []
        return UNNotificationRequest(identifier: request.identifier, content: content, trigger: request.trigger)
    }

    static func discard(_ files: [URL]) {
        for file in files { try? FileManager.default.removeItem(at: file) }
    }

    static func discard(_ request: UNNotificationRequest) { discard(files(in: request)) }
}

private struct MacNotificationPicture {
    let attachment: UNNotificationAttachment
    let sourcePath: String
    private let directory: URL
    private static let maxBytes = 2 * 1024 * 1024
    private static let maxDimension = 4096

    static func make(localPath: String) -> Self? {
        guard let png = thumbnail(localPath: localPath) else { return nil }
        let files = FileManager.default
        let directory = files.temporaryDirectory.appendingPathComponent("mux-notification-\(UUID().uuidString)", isDirectory: true)
        let url = directory.appendingPathComponent("sender.png")
        do {
            try files.createDirectory(at: directory, withIntermediateDirectories: false,
                                      attributes: [.posixPermissions: 0o700])
            try png.write(to: url, options: .atomic)
            let attachment = try UNNotificationAttachment(identifier: "sender", url: url,
                                                           options: [UNNotificationAttachmentOptionsTypeHintKey: "public.png"])
            return Self(attachment: attachment, sourcePath: localPath, directory: directory)
        } catch {
            try? files.removeItem(at: directory)
            return nil
        }
    }

    func remove() {
        try? FileManager.default.removeItem(at: directory)
    }

    private static func thumbnail(localPath: String) -> Data? {
        guard localPath.hasPrefix("/"), !localPath.utf8.contains(0) else { return nil }
        let fd = open(localPath, O_RDONLY | O_NONBLOCK | O_NOFOLLOW | O_CLOEXEC)
        guard fd >= 0 else { return nil }
        let file = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
        var info = stat()
        guard fstat(fd, &info) == 0, (info.st_mode & S_IFMT) == S_IFREG,
              info.st_size > 0, info.st_size <= Int64(maxBytes),
              let data = try? file.read(upToCount: maxBytes + 1), data.count == Int(info.st_size),
              let source = CGImageSourceCreateWithData(data as CFData, nil),
              let properties = CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [String: Any],
              let width = properties[kCGImagePropertyPixelWidth as String] as? Int,
              let height = properties[kCGImagePropertyPixelHeight as String] as? Int,
              (1...maxDimension).contains(width), (1...maxDimension).contains(height) else { return nil }
        let size = 96
        let options: [String: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways as String: true,
            kCGImageSourceCreateThumbnailWithTransform as String: true,
            kCGImageSourceThumbnailMaxPixelSize as String: 2 * size,
        ]
        guard let sourceImage = CGImageSourceCreateThumbnailAtIndex(source, 0, options as CFDictionary),
              let canvas = CGContext(data: nil, width: size, height: size, bitsPerComponent: 8, bytesPerRow: 0,
                                     space: CGColorSpaceCreateDeviceRGB(),
                                     bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else { return nil }
        let side = CGFloat(size)
        let scale = side / CGFloat(min(sourceImage.width, sourceImage.height))
        let w = CGFloat(sourceImage.width) * scale
        let h = CGFloat(sourceImage.height) * scale
        canvas.addEllipse(in: CGRect(x: 0, y: 0, width: side, height: side))
        canvas.clip()
        canvas.draw(sourceImage, in: CGRect(x: (side - w) / 2, y: (side - h) / 2, width: w, height: h))
        let png = NSMutableData()
        guard let image = canvas.makeImage(),
              let output = CGImageDestinationCreateWithData(png, "public.png" as CFString, 1, nil) else { return nil }
        CGImageDestinationAddImage(output, image, nil)
        return CGImageDestinationFinalize(output) ? png as Data : nil
    }
}

enum MacWindowNotificationRoute {
    private static let type = "desktop.notification.window"
    static let maxArchiveBytes = 256 * 1024

    enum Outcome: Equatable {
        case headless, handedOff, handoffFailed
    }

    static func deliver(_ request: UNNotificationRequest, toWindow: ((Data) -> Bool)?,
                        headless: (UNNotificationRequest) -> Void) -> Outcome {
        guard let toWindow else {
            headless(request)
            return .headless
        }
        guard let archive = try? NSKeyedArchiver.archivedData(withRootObject: request, requiringSecureCoding: true),
              archive.count <= maxArchiveBytes,
              let frame = try? JSONSerialization.data(withJSONObject: ["type": type, "request": archive.base64EncodedString()]),
              toWindow(frame) else { return .handoffFailed }
        return .handedOff
    }

    static func decode(_ archive: String) -> UNNotificationRequest? {
        guard archive.utf8.count <= ((maxArchiveBytes + 2) / 3) * 4,
              let data = Data(base64Encoded: archive), data.count <= maxArchiveBytes else { return nil }
        return try? NSKeyedUnarchiver.unarchivedObject(ofClass: UNNotificationRequest.self, from: data)
    }
}
