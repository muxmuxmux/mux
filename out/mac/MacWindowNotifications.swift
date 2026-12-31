import Darwin
import Foundation
import os

private let notificationLog = Logger(subsystem: "io.most.desktop", category: "NotificationWindow")
private let previewOutcomes = WindowPreviewOutcomeLog()
private let notificationCenter = MacNotificationCenter(permission: HostNotificationPermission(onWindowPreview: previewOutcomes.record) { errorClass in
    notificationLog.error("Notification delivery failed: \(errorClass, privacy: .public)")
})

@_cdecl("mux_window_notifications_prepare")
func muxWindowNotificationsPrepare() -> Bool {
    if notificationCenter.permission.available { return true }
    if Thread.isMainThread { return notificationCenter.install() }
    return DispatchQueue.main.sync { notificationCenter.install() }
}

@_cdecl("mux_window_notifications_settings")
func muxWindowNotificationsSettings() -> UnsafeMutablePointer<CChar>? {
    muxWindowNotificationsPrepare()
    let permission = notificationCenter.permission
    let status = permission.status()
    guard let data = try? JSONEncoder().encode(status) else { return nil }
    notificationLog.notice("Window notification settings: authorization=\(status.authorization.rawValue, privacy: .public) alerts=\(status.alerts, privacy: .public)")
    if let error = status.requestError {
        notificationLog.error("Window authorization failed: domain=\(error.domain, privacy: .public) code=\(error.code, privacy: .public)")
    }
    DispatchQueue.global(qos: .utility).async {
        let activity = permission.activity()
        notificationLog.notice("Window notification activity: enqueued=\(activity.enqueuedAdds, privacy: .public) invoked=\(activity.invokedAdds, privacy: .public) accepted=\(activity.acceptedAdds, privacy: .public) rejected=\(activity.rejectedAdds, privacy: .public) foreground=\(activity.foregroundPresentationRequests, privacy: .public) retained=\(activity.retainedRecentNotifications ?? -1, privacy: .public)")
        notificationLog.notice("Window notification previews: noPermit=\(activity.windowPreviewsWithoutPermit, privacy: .public) unavailable=\(activity.windowPreviewsUnavailable, privacy: .public) disabled=\(activity.windowPreviewsDisabled, privacy: .public) submitted=\(activity.windowPreviewsSubmitted, privacy: .public)")
    }
    return strdup(String(decoding: data, as: UTF8.self))
}

@_cdecl("mux_window_notifications_request")
func muxWindowNotificationsRequest() -> Bool {
    muxWindowNotificationsPrepare() && notificationCenter.permission.requestAuthorization()
}

@_cdecl("mux_window_notifications_submit")
func muxWindowNotificationsSubmit(_ encoded: UnsafePointer<CChar>, _ socketPath: UnsafePointer<CChar>) {
    let decoded = MacWindowNotificationRoute.decode(String(cString: encoded))
    guard let request = decoded, muxWindowNotificationsPrepare() else {
        if let decoded { MacRequestPictures.discard(decoded) }
        previewOutcomes.record(false, .handoffInvalid)
        return
    }
    let path = String(cString: socketPath)
    notificationCenter.permission.deliverWindow(request) { token, deadline in
        MacNotificationPreviewWire.redeem(token, at: path, before: deadline)
    }
}

private final class WindowPreviewOutcomeLog {
    private struct Count {
        var since: DispatchTime
        var occurrences: Int
    }
    private let lock = NSLock()
    private var counts: [String: Count] = [:]

    // Record the first observation, then aggregate repeats of each fixed outcome.
    func record(_ isEmail: Bool, _ outcome: WindowPreviewOutcome) {
        let kind = isEmail ? "email" : "other"
        let key = kind + outcome.rawValue
        let now = DispatchTime.now()
        let total = lock.withLock { () -> Int? in
            guard var count = counts[key] else {
                counts[key] = Count(since: now, occurrences: 0)
                return 1
            }
            count.occurrences += 1
            guard now >= count.since + .seconds(60) else {
                counts[key] = count
                return nil
            }
            counts[key] = Count(since: now, occurrences: 0)
            return count.occurrences
        }
        if let total {
            notificationLog.notice("Window notification preview outcome: kind=\(kind, privacy: .public) outcome=\(outcome.rawValue, privacy: .public) count=\(total, privacy: .public)")
        }
    }
}
