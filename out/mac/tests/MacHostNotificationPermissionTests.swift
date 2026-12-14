import Foundation
import UserNotifications

private final class FakeCenter {
    var settings: HostNotificationPresentation? = HostNotificationPresentation(authorization: .undetermined)
    var requested: [UNAuthorizationOptions] = []
    var finishRequest: ((Bool, Error?) -> Void)?
    var delivered: [String] = []
    var retainedIdentifiers: [String]? = []
    var failure: Error?
    var holdAddCompletion = false
    var finishAdd: ((Error?) -> Void)?

    var backend: HostNotificationBackend {
        HostNotificationBackend(settings: { completion in
            if let settings = self.settings { completion(settings) }
        }, request: { options, completion in
            self.requested.append(options)
            self.finishRequest = completion
        }, add: { request, completion in
            self.delivered.append(request.identifier)
            if self.holdAddCompletion { self.finishAdd = completion }
            else { completion(self.failure) }
        }, deliveredIdentifiers: { completion in
            if let identifiers = self.retainedIdentifiers { completion(identifiers) }
        })
    }

    func finish(_ authorization: HostNotificationAuthorization, error: Error? = nil) {
        settings = HostNotificationPresentation(authorization: authorization, alerts: authorization == .authorized)
        let callback = finishRequest
        finishRequest = nil
        callback?(authorization == .authorized, error)
    }
}

@main
private enum HostNotificationPermissionTests {
    static func windowOwnsEachEligibleNotification(_ queue: DispatchQueue) {
        let hostCenter = FakeCenter()
        let windowCenter = FakeCenter()
        let host = HostNotificationPermission(systemQueue: queue) { _ in }
        let window = HostNotificationPermission(systemQueue: queue) { _ in }
        host.install(hostCenter.backend)
        window.install(windowCenter.backend)
        queue.sync {
            windowCenter.settings = HostNotificationPresentation(authorization: .authorized, alerts: true)
        }
        precondition(host.status().authorization == .undetermined)
        precondition(window.status().authorization == .authorized && window.status().alerts)

        let item: [String: Any] = ["id": 7, "kind": "message"]
        let suppressed: [String: Any] = ["type": "item.added", "item": item, "notify": true, "system_allowed": false]
        precondition(host.allowedIncomingItem(suppressed) == nil)
        let allowed: [String: Any] = ["type": "item.added", "item": item, "notify": true, "system_allowed": true]
        guard let eligible = host.allowedIncomingItem(allowed) else { preconditionFailure("expected eligible notification") }
        let content = UNMutableNotificationContent()
        content.title = "mux"
        content.body = "New message"
        content.categoryIdentifier = "synthetic-category"
        content.userInfo = ["network": "synthetic"]
        content.sound = .default
        let request = UNNotificationRequest(identifier: "message-\(eligible.id)", content: content, trigger: nil)

        var windowWrites = 0
        let accepted = MacWindowNotificationRoute.deliver(request, toWindow: { frame in
            windowWrites += 1
            guard let fields = (try? JSONSerialization.jsonObject(with: frame)) as? [String: Any],
                  fields["type"] as? String == "desktop.notification.window",
                  let archive = fields["request"] as? String,
                  let request = MacWindowNotificationRoute.decode(archive) else { return false }
            precondition(request.content.body == "New message" && request.content.title == "mux")
            precondition(request.content.categoryIdentifier == "synthetic-category")
            precondition(request.content.userInfo["network"] as? String == "synthetic" && request.content.sound != nil)
            window.deliver(request)
            return true
        }, headless: host.deliverWhenAuthorized)
        precondition(accepted == .handedOff && windowWrites == 1)
        queue.sync { precondition(windowCenter.delivered == ["message-7"] && hostCenter.delivered.isEmpty) }
        precondition(window.activity().acceptedAdds == 1)
        precondition(host.activity().allowedItems == 1 && host.activity().categorySuppressedItems == 1)

        let interrupted = MacWindowNotificationRoute.deliver(request, toWindow: { _ in
            windowWrites += 1
            return false
        }, headless: { _ in preconditionFailure("an uncertain window handoff must not be replayed") })
        precondition(interrupted == .handoffFailed && windowWrites == 2)
        precondition(MacWindowNotificationRoute.decode("invalid packet") == nil)

        precondition(MacWindowNotificationRoute.deliver(request, toWindow: nil, headless: host.deliverWhenAuthorized) == .headless)
        queue.sync { precondition(hostCenter.delivered.isEmpty) }
        precondition(host.activity().headlessPermissionSkips == 1)
        queue.sync { hostCenter.settings = HostNotificationPresentation(authorization: .authorized) }
        precondition(MacWindowNotificationRoute.deliver(request, toWindow: nil, headless: host.deliverWhenAuthorized) == .headless)
        queue.sync {}
        queue.sync { precondition(hostCenter.delivered == ["message-7"] && windowCenter.delivered == ["message-7"]) }
    }

    static func main() throws {
        let queue = DispatchQueue(label: "mux.notification-fixture")
        windowOwnsEachEligibleNotification(queue)
        let center = FakeCenter()
        var deliveryFailures: [String] = []
        let permission = HostNotificationPermission(systemQueue: queue, settingsTimeout: .milliseconds(100)) {
            deliveryFailures.append($0)
        }

        precondition(!permission.available && !permission.requestAuthorization())
        precondition(permission.status().authorization == .unavailable)
        precondition(permission.activity().retainedRecentNotifications == nil)
        permission.install(center.backend)
        precondition(permission.status().authorization == .undetermined)
        precondition(queue.sync { center.requested.isEmpty })

        precondition(permission.requestAuthorization() && permission.requestAuthorization())
        let pending = permission.status()
        precondition(pending.requesting && !pending.requestFailed)
        precondition(queue.sync { center.requested == [[.alert, .badge, .sound]] })
        queue.sync { center.finish(.denied) }
        let denied = permission.status()
        precondition(denied.authorization == .denied && !denied.alerts && !denied.requesting && !denied.requestFailed)
        precondition(permission.requestAuthorization())
        precondition(queue.sync { center.requested.count == 1 })

        queue.sync { center.settings = HostNotificationPresentation(authorization: .undetermined) }
        precondition(permission.requestAuthorization())
        queue.sync { center.finish(.undetermined, error: NSError(domain: "fixture", code: 1)) }
        precondition(permission.status().requestFailed && !permission.status().requesting)
        precondition(permission.status().requestError == nil)
        precondition(permission.requestAuthorization())
        queue.sync {
            center.finish(.undetermined, error: NSError(domain: NSCocoaErrorDomain, code: 4099,
                userInfo: [NSLocalizedDescriptionKey: "private fixture"]))
        }
        let failedStatus = permission.status()
        precondition(failedStatus.requestError?.domain == NSCocoaErrorDomain && failedStatus.requestError?.code == 4099)
        let failedReport = String(decoding: try JSONEncoder().encode(failedStatus), as: UTF8.self)
        precondition(!failedReport.contains("private fixture"))
        precondition(permission.requestAuthorization())
        precondition(permission.status().requestError == nil)
        queue.sync { center.finish(.authorized) }
        let authorized = permission.status()
        precondition(authorized.authorization == .authorized && authorized.alerts && !authorized.requestFailed)
        queue.sync { center.settings = HostNotificationPresentation(authorization: .authorized) }
        precondition(!permission.status().alerts)
        for authorization in [HostNotificationAuthorization.provisional, .ephemeral] {
            queue.sync { center.settings = HostNotificationPresentation(authorization: authorization) }
            precondition(permission.status().authorization == authorization)
        }

        queue.sync { center.settings = nil }
        precondition(permission.status().authorization == .unknown)
        precondition(permission.requestAuthorization() && permission.status().requestFailed)
        precondition(!permission.status().requesting)
        queue.sync { precondition(center.requested.count == 4) }

        let silent = UNMutableNotificationContent()
        let ringing = UNMutableNotificationContent()
        ringing.sound = .default
        precondition(HostNotificationPermission.foregroundOptions(for: silent) == [.banner, .list])
        precondition(HostNotificationPermission.foregroundOptions(for: ringing) == [.banner, .list, .sound])

        let item: [String: Any] = ["id": 42, "kind": "message", "summary": "private fixture"]
        precondition(permission.allowedIncomingItem(["type": "hub.changed"]) == nil)
        precondition(permission.allowedIncomingItem(["type": "item.added", "notify": true, "system_allowed": true, "item": item])?.id == 42)
        precondition(permission.allowedIncomingItem(["type": "item.added", "notify": false, "system_allowed": false, "item": item]) == nil)
        precondition(permission.allowedIncomingItem(["type": "item.added", "notify": false, "delivery": "held", "item": item]) == nil)
        precondition(permission.allowedIncomingItem(["type": "item.added", "notify": false, "delivery": "off", "item": item]) == nil)
        precondition(permission.allowedIncomingItem(["type": "item.added", "notify": false, "item": item]) == nil)
        precondition(permission.allowedIncomingItem(["type": "item.added", "notify": true, "item": ["id": 1, "from_me": true]]) == nil)
        permission.recordForegroundPresentationRequest()

        queue.sync { center.holdAddCompletion = true }
        permission.deliver(UNNotificationRequest(identifier: "pending-fixture", content: silent, trigger: nil))
        queue.sync {}
        let adding = permission.activity()
        precondition(adding.enqueuedAdds == 1 && adding.invokedAdds == 1 && adding.acceptedAdds == 0 && adding.rejectedAdds == 0)
        queue.sync {
            center.holdAddCompletion = false
            center.finishAdd?(nil)
            center.finishAdd = nil
        }

        permission.deliver(UNNotificationRequest(identifier: "message-fixture", content: silent, trigger: nil))
        queue.sync {
            center.failure = NSError(domain: UNErrorDomain, code: 1,
                                     userInfo: [NSLocalizedDescriptionKey: "private fixture"])
        }
        permission.deliver(UNNotificationRequest(identifier: "call-fixture", content: ringing, trigger: nil))
        queue.sync {
            precondition(center.delivered == ["pending-fixture", "message-fixture", "call-fixture"])
            precondition(deliveryFailures == ["permission"])
            center.retainedIdentifiers = ["message-fixture", "call-fixture", "older-untracked-fixture"]
        }
        let activity = permission.activity()
        precondition(activity.incomingItems == 5 && activity.allowedItems == 1 && activity.categorySuppressedItems == 1)
        precondition(activity.profileSuppressedItems == 2 && activity.otherSuppressedItems == 1)
        precondition(activity.enqueuedAdds == 3 && activity.invokedAdds == 3)
        precondition(activity.acceptedAdds == 2 && activity.rejectedAdds == 1 && activity.lastAddErrorClass == "permission")
        precondition(activity.foregroundPresentationRequests == 1 && activity.retainedRecentNotifications == 1)
        let report = String(decoding: try JSONEncoder().encode(activity), as: UTF8.self)
        precondition(!report.contains("private fixture") && !report.contains("message-fixture"))
        queue.sync { center.retainedIdentifiers = nil }
        precondition(permission.activity().retainedRecentNotifications == nil)
        let encoded = try JSONEncoder().encode(authorized)
        let fields = try JSONSerialization.jsonObject(with: encoded) as? [String: Any]
        precondition(fields?["authorization"] as? String == "authorized")
        precondition(fields?["alerts"] as? Bool == true)
        precondition(fields?["requesting"] as? Bool == false)
        precondition(fields?["requestFailed"] as? Bool == false)
    }
}
