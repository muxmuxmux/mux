import Foundation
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

    init(authorization: HostNotificationAuthorization, alerts: Bool = false) {
        self.authorization = authorization
        self.alerts = alerts
    }

    init(_ settings: UNNotificationSettings) {
        authorization = HostNotificationAuthorization(settings.authorizationStatus)
        alerts = settings.alertSetting == .enabled && settings.alertStyle != .none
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
    private let onDeliveryFailure: (String) -> Void

    init(systemQueue: DispatchQueue = .main, settingsTimeout: DispatchTimeInterval = .seconds(1),
         onDeliveryFailure: @escaping (String) -> Void) {
        self.systemQueue = systemQueue
        self.settingsTimeout = settingsTimeout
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
        guard let backend else { return }
        systemQueue.async {
            self.lock.withLock { self.counters.invokedAdds += 1 }
            backend.add(request) { error in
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
            }
        }
    }

    func deliverWhenAuthorized(_ request: UNNotificationRequest) {
        guard let backend = lock.withLock({ self.backend }) else {
            lock.withLock { counters.headlessPermissionSkips += 1 }
            return
        }
        systemQueue.async {
            backend.settings { presentation in
                switch presentation.authorization {
                case .authorized, .provisional, .ephemeral:
                    self.deliver(request)
                default:
                    self.lock.withLock { self.counters.headlessPermissionSkips += 1 }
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
