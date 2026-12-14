import Darwin
import Foundation
import os

private let notificationLog = Logger(subsystem: "io.most.desktop", category: "NotificationWindow")
private let notificationCenter = MacNotificationCenter(permission: HostNotificationPermission { errorClass in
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
    }
    return strdup(String(decoding: data, as: UTF8.self))
}

@_cdecl("mux_window_notifications_request")
func muxWindowNotificationsRequest() -> Bool {
    muxWindowNotificationsPrepare() && notificationCenter.permission.requestAuthorization()
}

@_cdecl("mux_window_notifications_submit")
func muxWindowNotificationsSubmit(_ encoded: UnsafePointer<CChar>) {
    guard let request = MacWindowNotificationRoute.decode(String(cString: encoded)),
          muxWindowNotificationsPrepare() else { return }
    notificationCenter.permission.deliver(request)
}
