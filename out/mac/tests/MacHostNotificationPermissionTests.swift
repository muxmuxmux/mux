import Darwin
import Foundation
import UserNotifications

private final class FakeCenter {
    var settings: HostNotificationPresentation? = HostNotificationPresentation(authorization: .undetermined)
    var holdSettings = false
    var finishSettings: ((HostNotificationPresentation) -> Void)?
    var onAdd: (() -> Void)?
    var requested: [UNAuthorizationOptions] = []
    var finishRequest: ((Bool, Error?) -> Void)?
    var delivered: [String] = []
    var requestedContent: [UNNotificationContent] = []
    var retainedIdentifiers: [String]? = []
    var failure: Error?
    var failureOnce: Error?
    var holdAddCompletion = false
    var finishAdd: ((Error?) -> Void)?

    var backend: HostNotificationBackend {
        HostNotificationBackend(settings: { completion in
            if self.holdSettings { self.finishSettings = completion }
            else if let settings = self.settings { completion(settings) }
        }, request: { options, completion in
            self.requested.append(options)
            self.finishRequest = completion
        }, add: { request, completion in
            self.delivered.append(request.identifier)
            self.requestedContent.append(request.content)
            self.onAdd?()
            if self.holdAddCompletion { self.finishAdd = completion }
            else {
                let error = self.failureOnce ?? self.failure
                self.failureOnce = nil
                completion(error)
            }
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

    static func windowNotificationPreviewUsesScopedWireAndNativePolicy(_ queue: DispatchQueue) throws {
        let center = FakeCenter()
        var observed: [WindowPreviewOutcome] = []
        let window = HostNotificationPermission(systemQueue: queue, settingsTimeout: .milliseconds(100),
                                                previewQueue: queue,
                                                onWindowPreview: { _, outcome in observed.append(outcome) }) { _ in }
        window.install(center.backend)
        let now = Int64(Date().timeIntervalSince1970 * 1000)
        let token = String(repeating: "af", count: 16)
        let permit: [String: Any] = [
            "version": 1, "item_id": 12, "conversation_id": 5, "expires_ts": now + 15_000, "token": token,
        ]
        let preview = ["title": "Alice · Fixture group", "body": "One two"]
        func incoming(_ dto: Any?, kind: String = "message") throws -> [String: Any] {
            var event: [String: Any] = [
                "type": "item.added", "notify": true, "system_allowed": true, "conversation_id": 5,
                "item": ["id": 12, "kind": kind, "summary": "Untrusted raw fixture"],
            ]
            event["desktop_preview"] = dto
            let wire = try JSONSerialization.data(withJSONObject: event)
            return try JSONSerialization.jsonObject(with: wire) as? [String: Any] ?? [:]
        }
        let scopedEvent = try incoming(permit)
        let wire = try JSONSerialization.data(withJSONObject: scopedEvent)
        guard let publicFrame = MacMessageNotifications.subscriberFrame(wire, event: scopedEvent),
              let publicEvent = try JSONSerialization.jsonObject(with: publicFrame) as? [String: Any] else {
            preconditionFailure("ordinary subscription event was not preserved")
        }
        precondition(publicEvent["desktop_preview"] == nil && publicEvent["type"] as? String == "item.added")
        precondition(!String(decoding: publicFrame, as: UTF8.self).contains(token))
        let scoped = MacMessageNotifications.request(for: scopedEvent, id: 12, kind: "message", now: now)
        precondition(scoped.content.title == "mux" && scoped.content.body == "New message")
        precondition(MacMessageNotifications.permit(in: scoped, now: now) == token)
        for (kind, title, body) in [("tracking", "Flight", "Check-in is open"),
                                    ("github", "Fixture thread", "Changes requested")] {
            let event = try incoming(permit, kind: kind)
            let qualified = MacMessageNotifications.request(for: event, id: 12, kind: kind, now: now)
            precondition(qualified.content.title == "mux" && qualified.content.body == "New notification")
            precondition(MacMessageNotifications.permit(in: qualified, now: now) == token)
            let preview = MacMessageNotifications.nativeRequest(qualified, preview: ["title": title, "body": body], now: now)
            precondition(preview.content.title == title && preview.content.body == body && preview.content.userInfo.isEmpty)
            let generic = MacMessageNotifications.nativeRequest(qualified, now: now)
            precondition(generic.content.title == "mux" && generic.content.body == "New notification" && generic.content.userInfo.isEmpty)
        }
        let unknown = MacMessageNotifications.request(for: try incoming(permit, kind: "unknown"), id: 12, kind: "unknown", now: now)
        precondition(MacMessageNotifications.permit(in: unknown, now: now) == nil)
        precondition(MacMessageNotifications.nativeRequest(unknown).content.userInfo.isEmpty)
        let unsupported: [Any?] = [
            nil, "untyped preview", permit.merging(["version": 9]) { _, new in new },
            permit.merging(["version": true]) { _, new in new },
            permit.merging(["item_id": 12.5]) { _, new in new },
            permit.merging(["item_id": 11]) { _, new in new },
            permit.merging(["conversation_id": 20]) { _, new in new },
            permit.merging(["expires_ts": now - 1]) { _, new in new },
            permit.merging(["token": String(repeating: "z", count: 32)]) { _, new in new },
        ]
        for invalid in unsupported {
            let generic = MacMessageNotifications.request(for: try incoming(invalid), id: 12, kind: "message", now: now)
            precondition(generic.content.title == "mux" && generic.content.body == "New message")
            precondition(MacMessageNotifications.permit(in: generic, now: now) == nil)
            precondition(MacMessageNotifications.nativeRequest(generic).content.userInfo.isEmpty)
        }
        let later = MacMessageNotifications.nativeRequest(scoped, preview: preview, now: now + 16_000)
        precondition(later.content.title == "mux" && later.content.body == "New message" && later.content.userInfo.isEmpty)

        func submit(_ input: UNNotificationRequest? = nil, genericBody: String = "New message",
                    redeem: @escaping (String) -> [String: Any]?) {
            let routed = MacWindowNotificationRoute.deliver(input ?? scoped, toWindow: { frame in
                guard let event = (try? JSONSerialization.jsonObject(with: frame)) as? [String: Any],
                      let archive = event["request"] as? String,
                      let request = MacWindowNotificationRoute.decode(archive) else { return false }
                precondition(request.content.title == "mux" && request.content.body == genericBody)
                window.deliverWindow(request) { token, _ in
                    redeem(token).map(WindowPreviewRedemption.preview) ?? .withheld
                }
                return true
            }, headless: { _ in preconditionFailure("window handoff must own the notification") })
            precondition(routed == .handedOff)
            queue.sync {}
            queue.sync {}
        }

        let allowed = HostNotificationPresentation(authorization: .authorized, alerts: true, allowsPreviews: true)
        queue.sync { center.settings = allowed }
        submit { provided in
            precondition(provided == token)
            return preview
        }
        queue.sync {
            precondition(center.requestedContent.count == 1)
            precondition(center.requestedContent.last?.title == "Alice · Fixture group")
            precondition(center.requestedContent.last?.body == "One two")
            precondition(center.requestedContent.last?.userInfo.isEmpty == true)
        }
        submit { _ in nil } // Core revoked the queued permit after the profile changed.
        submit { _ in ["title": "Alice", "body": String(repeating: "x", count: 241)] }
        queue.sync {
            precondition(center.requestedContent.count == 3)
            precondition(center.requestedContent.dropFirst().allSatisfy {
                $0.title == "mux" && $0.body == "New message" && $0.userInfo.isEmpty
            })
            center.settings = HostNotificationPresentation(authorization: .authorized, alerts: true, allowsPreviews: false)
        }
        submit { _ in preconditionFailure("hidden native preview must not redeem the permit") }
        queue.sync {
            precondition(center.requestedContent.count == 4)
            precondition(center.requestedContent.last?.title == "mux" && center.requestedContent.last?.body == "New message")
            center.settings = HostNotificationPresentation(authorization: .denied)
        }
        submit { _ in preconditionFailure("revoked native authorization must not redeem the permit") }
        queue.sync { precondition(center.requestedContent.count == 4) }

        let timedOut = DispatchSemaphore(value: 0)
        queue.sync {
            center.holdSettings = true
            center.onAdd = { timedOut.signal() }
        }
        submit { _ in preconditionFailure("a late settings reply must not redeem the permit") }
        precondition(timedOut.wait(timeout: .now() + .seconds(2)) == .success)
        queue.sync {
            precondition(center.requestedContent.count == 5)
            precondition(center.requestedContent.last?.title == "mux" && center.requestedContent.last?.userInfo.isEmpty == true)
            center.finishSettings?(allowed)
            center.finishSettings = nil
        }
        queue.sync { precondition(center.requestedContent.count == 5) }

        let emailEvent = try incoming(permit, kind: "email")
        let email = MacMessageNotifications.request(for: emailEvent, id: 12, kind: "email")
        let emailWithoutPermit = MacMessageNotifications.request(for: try incoming(nil, kind: "email"), id: 12, kind: "email")
        queue.sync {
            center.holdSettings = false
            center.onAdd = nil
            center.settings = allowed
        }
        submit(email, genericBody: "New email") { provided in
            precondition(provided == token)
            return ["title": "documents@example.org", "body": "Attachment"]
        }
        queue.sync {
            precondition(center.requestedContent.last?.title == "documents@example.org")
            precondition(center.requestedContent.last?.body == "Attachment")
            precondition(center.requestedContent.last?.userInfo.isEmpty == true)
        }
        submit(emailWithoutPermit, genericBody: "New email") { _ in
            preconditionFailure("email without a permit must remain generic")
        }
        queue.sync { precondition(center.requestedContent.last?.body == "New email") }
        let activity = window.activity()
        precondition(activity.windowPreviewsWithoutPermit == 1 && activity.windowPreviewsSubmitted == 2)
        precondition(activity.windowPreviewsDisabled == 1 && activity.windowPreviewsUnavailable == 3)
        queue.sync {
            precondition(observed == [.submitted, .coreWithheld, .invalidContent, .systemPreviewHidden,
                                     .systemAuthorization, .settingsTimeout, .submitted, .noPermit])
        }

        let originEvent: [String: Any] = ["desktop_preview_outcome": "origin_incognito"]
        let originWire = try JSONSerialization.data(withJSONObject: originEvent)
        let publicOrigin = MacMessageNotifications.subscriberFrame(originWire, event: originEvent) ?? Data()
        precondition(!String(decoding: publicOrigin, as: UTF8.self).contains("origin_incognito"))
        let origin = MacMessageNotifications.request(for: originEvent, id: 12, kind: "email")
        submit(origin, genericBody: "New email") { _ in preconditionFailure("no permit may redeem") }
        queue.sync {
            precondition(observed.last == .originIncognito)
            precondition(center.requestedContent.last?.userInfo.isEmpty == true)
        }
    }

    static func main() throws {
        let queue = DispatchQueue(label: "mux.notification-fixture")
        windowOwnsEachEligibleNotification(queue)
        try windowNotificationPreviewUsesScopedWireAndNativePolicy(queue)
        try windowSenderPictureRequiresCurrentPreviewAndAlwaysPolicy(queue)
        previewReadUsesOneDeadline()
        try undeliveredRequestPicturesAreRemoved(queue)
        try matterNoticePreservesOnlyItsTapLink()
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

    static func undeliveredRequestPicturesAreRemoved(_ queue: DispatchQueue) throws {
        let files = FileManager.default
        // A 1x1 PNG, enough for the attachment check.
        let png = Data(base64Encoded: "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")!
        var made: [URL] = []
        defer { for file in made { try? files.removeItem(at: file) } }
        func request(_ name: String = "mux-request-") throws -> (UNNotificationRequest, URL) {
            let url = files.temporaryDirectory.appendingPathComponent("\(name)\(UUID().uuidString).png")
            made.append(url)
            try png.write(to: url)
            let content = UNMutableNotificationContent()
            content.title = "Alice"
            content.attachments = [try UNNotificationAttachment(identifier: "avatar", url: url)]
            return (UNNotificationRequest(identifier: "request-1", content: content, trigger: nil), url)
        }
        func exists(_ url: URL) -> Bool { files.fileExists(atPath: url.path) }
        let center = FakeCenter()
        let permission = HostNotificationPermission(systemQueue: queue) { _ in }

        // Nothing to deliver to.
        for deliver in [permission.deliver, permission.deliverWhenAuthorized] {
            let (item, picture) = try request()
            deliver(item)
            precondition(!exists(picture))
        }

        permission.install(center.backend)
        // Not authorized.
        queue.sync { center.settings = HostNotificationPresentation(authorization: .denied) }
        let (unauthorized, unauthorizedPicture) = try request()
        permission.deliverWhenAuthorized(unauthorized)
        queue.sync {}
        precondition(!exists(unauthorizedPicture))

        // Rejected by the center, while a file that is not a request picture stays.
        queue.sync { center.failure = NSError(domain: UNErrorDomain, code: 1) }
        let (rejected, rejectedPicture) = try request()
        let (other, otherPicture) = try request("fixture-")
        permission.deliver(rejected)
        permission.deliver(other)
        queue.sync {}
        precondition(!exists(rejectedPicture) && exists(otherPicture))
        queue.sync { precondition(center.delivered.count == 2) }

        // Only the picture was rejected: the request shows without it, once.
        queue.sync {
            center.failure = nil
            center.failureOnce = NSError(domain: UNErrorDomain, code: 100)
            center.requestedContent = []
        }
        let (plain, plainPicture) = try request()
        permission.deliver(plain)
        queue.sync {}
        queue.sync {
            precondition(center.requestedContent.map(\.attachments.count) == [1, 0])
            precondition(center.requestedContent.last?.title == "Alice")
        }
        precondition(!exists(plainPicture))

        // Accepted: the center owns the file.
        let (accepted, acceptedPicture) = try request()
        permission.deliver(accepted)
        queue.sync {}
        precondition(exists(acceptedPicture))

        // The window process still knows the file after the handoff.
        let archive = try NSKeyedArchiver.archivedData(withRootObject: accepted, requiringSecureCoding: true)
        let handed = MacWindowNotificationRoute.decode(archive.base64EncodedString())!
        MacRequestPictures.discard(handed)
        precondition(!exists(acceptedPicture))
    }

    static func matterNoticePreservesOnlyItsTapLink() throws {
        let link = "mux-local://v1/fixture." + String(repeating: "a", count: 43)
        let now = Int64(Date().timeIntervalSince1970 * 1000)
        let token = String(repeating: "ab", count: 16)
        let event: [String: Any] = ["link": link, "token": token, "expires_ts": now + 15_000]
        let fields = try JSONSerialization.jsonObject(with: JSONSerialization.data(withJSONObject: event)) as? [String: Any] ?? [:]
        guard let notice = MacMessageNotifications.matterRequest(for: fields, now: now) else {
            preconditionFailure("well-formed local Matter notice did not reach native delivery")
        }
        precondition(notice.content.title == "Mux AI" && notice.content.body == "Open Matter")
        precondition(MacMessageNotifications.permit(in: notice, now: now) == token)
        let options: [[String: Any]?] = [nil, ["title": "Fixture Matter", "body": "Take the notes", "silent": true]]
        for preview in options {
            let content = MacMessageNotifications.nativeRequest(notice, preview: preview, now: now).content
            precondition(content.userInfo.count == 1)
            precondition(content.userInfo[MacMessageNotifications.matterLinkKey] as? String == link)
            precondition(content.body == (preview?["body"] as? String ?? "Open Matter"))
            precondition(content.sound == nil)
        }
        precondition(MacMessageNotifications.matterRequest(for: fields, now: now + 15_001) == nil)
        precondition(MacMessageNotifications.matterURL("https://example.org/") == nil)
    }

    static func windowSenderPictureRequiresCurrentPreviewAndAlwaysPolicy(_ queue: DispatchQueue) throws {
        let center = FakeCenter()
        let window = HostNotificationPermission(systemQueue: queue, previewQueue: queue) { _ in }
        window.install(center.backend)
        let work = FileManager.default.temporaryDirectory.appendingPathComponent("mux-thumbnail-fixture-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: work, withIntermediateDirectories: false)
        defer { try? FileManager.default.removeItem(at: work) }
        let file = work.appendingPathComponent("portrait.png")
        let malformed = work.appendingPathComponent("malformed.png")
        let symlink = work.appendingPathComponent("untrusted.png")
        let onePixelPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGO4U2H0HwAGQAKGyfHw4wAAAABJRU5ErkJggg=="
        guard let png = Data(base64Encoded: onePixelPNG) else { preconditionFailure("missing PNG fixture") }
        try png.write(to: file)
        try Data("not an image".utf8).write(to: malformed)
        try FileManager.default.createSymbolicLink(at: symlink, withDestinationURL: file)
        let token = String(repeating: "ab", count: 16)
        let always = HostNotificationPresentation(authorization: .authorized, alerts: true,
                                                  allowsPreviews: true, allowsSenderPictures: true)
        let unlocked = HostNotificationPresentation(authorization: .authorized, alerts: true, allowsPreviews: true)
        let hidden = HostNotificationPresentation(authorization: .authorized, alerts: true)
        let preview = ["title": "Alice", "body": "Hello", "sender_avatar_path": file.path]

        func submit(hint: URL, settings: HostNotificationPresentation, deniedAttachment: Bool = false,
                    result: @escaping (String) -> [String: Any]?) throws {
            let event: [String: Any] = [
                "conversation_id": 5,
                "desktop_preview": [
                    "version": 1, "item_id": 12, "conversation_id": 5, "token": token,
                    "expires_ts": Int64(Date().timeIntervalSince1970 * 1000) + 15_000, "avatar_hint": hint.path,
                ] as [String: Any],
            ]
            let wire = try JSONSerialization.data(withJSONObject: event)
            let fields = try JSONSerialization.jsonObject(with: wire) as? [String: Any] ?? [:]
            let request = MacMessageNotifications.request(for: fields, id: 12, kind: "message")
            let publicWire = MacMessageNotifications.subscriberFrame(wire, event: fields) ?? Data()
            precondition(!String(decoding: publicWire, as: UTF8.self).contains(hint.lastPathComponent))
            precondition(MacMessageNotifications.nativeRequest(request).content.userInfo.isEmpty)
            queue.sync {
                center.settings = settings
                if deniedAttachment { center.failureOnce = NSError(domain: UNErrorDomain, code: 100) }
            }
            window.deliverWindow(request) { claim, _ in
                precondition(claim == token)
                return result(claim).map(WindowPreviewRedemption.preview) ?? .withheld
            }
            queue.sync {}
            queue.sync {}
        }

        try submit(hint: file, settings: always) { _ in preview }
        queue.sync {
            guard let alert = center.requestedContent.last, let picture = alert.attachments.first else {
                preconditionFailure("the exact approved sender picture did not reach native submission")
            }
            precondition(alert.title == "Alice" && alert.body == "Hello" && alert.userInfo.isEmpty)
            precondition(picture.identifier == "sender" && picture.url.path != file.path)
            precondition(!FileManager.default.fileExists(atPath: picture.url.path))
            precondition(FileManager.default.fileExists(atPath: file.path))
        }
        try submit(hint: file, settings: unlocked) { _ in preview }
        try submit(hint: malformed, settings: always) { _ in
            preview.merging(["sender_avatar_path": malformed.path]) { _, fresh in fresh }
        }
        try submit(hint: symlink, settings: always) { _ in
            preview.merging(["sender_avatar_path": symlink.path]) { _, fresh in fresh }
        }
        try submit(hint: file, settings: always) { _ in
            // A changed sender picture in the final Core decision must not reuse the prepared one.
            preview.merging(["sender_avatar_path": malformed.path]) { _, fresh in fresh }
        }
        queue.sync {
            precondition(center.requestedContent.count == 5)
            precondition(center.requestedContent.dropFirst().allSatisfy {
                $0.title == "Alice" && $0.attachments.isEmpty && $0.userInfo.isEmpty
            })
        }
        try submit(hint: file, settings: hidden) { _ in
            preconditionFailure("hidden native preview must not redeem a sender picture")
        }
        try submit(hint: file, settings: always) { _ in nil }
        try submit(hint: file, settings: always, deniedAttachment: true) { _ in preview }
        queue.sync {
            precondition(center.requestedContent.count == 9)
            precondition(center.requestedContent[7].attachments.count == 1)
            for index in [5, 6, 8] {
                let alert = center.requestedContent[index]
                precondition(alert.title == "mux" && alert.body == "New message" &&
                             alert.attachments.isEmpty && alert.userInfo.isEmpty)
            }
        }
    }

    static func previewReadUsesOneDeadline() {
        var fds = [Int32](repeating: -1, count: 2)
        precondition(socketpair(AF_UNIX, SOCK_STREAM, 0, &fds) == 0)
        let client = fds[0], server = fds[1]
        defer { close(client); close(server) }
        let flags = fcntl(client, F_GETFL)
        precondition(flags >= 0 && fcntl(client, F_SETFL, flags | O_NONBLOCK) == 0)
        let done = DispatchSemaphore(value: 0)
        let token = String(repeating: "ac", count: 16)
        DispatchQueue.global().async {
            defer { done.signal() }
            var request = Data()
            var byte: UInt8 = 0
            while Darwin.read(server, &byte, 1) == 1, byte != 10 { request.append(byte) }
            let body = (try? JSONSerialization.jsonObject(with: request)) as? [String: Any]
            precondition(body?["method"] as? String == "desktop.notifications.preview")
            precondition((body?["params"] as? [String: String])?["token"] == token)
            let first = Data(#"{"ok":true,"result":{"title":"Fixture","#.utf8)
            let second = Data((#""body":"Example"}}"# + "\n").utf8)
            precondition(first.withUnsafeBytes { Darwin.write(server, $0.baseAddress, $0.count) } == first.count)
            usleep(10_000)
            precondition(second.withUnsafeBytes { Darwin.write(server, $0.baseAddress, $0.count) } == second.count)
        }
        var writes = 0
        let preview = MacNotificationPreviewWire.exchange(token, on: client, before: .now() + .seconds(1)) { fd, bytes, count in
            writes += 1
            if writes == 1 {
                errno = EINTR
                return -1
            }
            return Darwin.write(fd, bytes, min(count, 8))
        }
        guard case .preview(let body) = preview else {
            preconditionFailure("fragmented private preview response did not redeem")
        }
        precondition(body["body"] as? String == "Example" && writes > 2)
        precondition(done.wait(timeout: .now() + .seconds(1)) == .success)
        // The peer remains connected and does not reply to a new synthetic request.
        guard case .timedOut = MacNotificationPreviewWire.exchange(String(repeating: "bb", count: 16),
                                                                   on: client, before: .now() + .milliseconds(20)) else {
            preconditionFailure("preview socket did not respect its one monotonic deadline")
        }
    }
}
