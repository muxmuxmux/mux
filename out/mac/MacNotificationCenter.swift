import AppKit
import UserNotifications

/// Incoming calls on the Mac (apps.md "macOS incoming calls"): Answer opens the network's own Mac
/// app, which answers the call; mux never answers or declines one.
enum MacCalls {
    static let category = "mux.call"
    static let answer = "answer"
    /// The network's Mac apps, first installed one wins.
    static let apps: [String: [String]] = [
        "whatsapp": ["net.whatsapp.WhatsApp"],
        "telegram": ["ru.keepcoder.Telegram", "org.telegram.desktop"],
        "messenger": ["com.facebook.archon"],
        "signal": ["org.whispersystems.signal-desktop"],
        "discord": ["com.hnc.Discord"],
    ]
    static let labels = ["whatsapp": "WhatsApp", "telegram": "Telegram", "messenger": "Messenger",
                         "signal": "Signal", "matrix": "Matrix", "instagram": "Instagram", "discord": "Discord"]

    static func appURL(network: String) -> URL? {
        for id in apps[network] ?? [] {
            if let url = NSWorkspace.shared.urlForApplication(withBundleIdentifier: id) { return url }
        }
        return nil
    }

    /// The notification for a ringing call whose alert is on, or nil for any other event.
    static func content(for event: [String: Any]) -> UNMutableNotificationContent? {
        guard let call = event["call"] as? [String: Any], call["state"] as? String == "ringing",
              let conv = event["conversation"] as? [String: Any] else { return nil }
        let network = conv["network"] as? String ?? ""
        let label = labels[network] ?? network.capitalized
        let kind = call["type"] as? String == "video" ? "video call" : "voice call"
        let content = UNMutableNotificationContent()
        let caller = (call["caller_name"] as? String).flatMap { $0.isEmpty ? nil : $0 } ?? "Incoming call"
        content.title = caller
        content.body = ([label + " " + kind, call["account_label"] as? String ?? ""].filter { !$0.isEmpty })
            .joined(separator: " · ")
        content.categoryIdentifier = category
        content.userInfo = ["network": network]
        if event["delivery"] as? String != "silent" { content.sound = .default }
        return content
    }
}

final class MacNotificationCenter: NSObject, UNUserNotificationCenterDelegate {
    let permission: HostNotificationPermission

    init(permission: HostNotificationPermission) {
        self.permission = permission
        super.init()
    }

    @discardableResult
    func install() -> Bool {
        if permission.available { return true }
        guard Bundle.main.bundleIdentifier == "io.most.desktop",
              let center = muxNotificationCenter(self) else { return false }
        permission.install(HostNotificationBackend(center: center))
        center.setNotificationCategories([UNNotificationCategory(
            identifier: MacCalls.category,
            actions: [UNNotificationAction(identifier: MacCalls.answer, title: "Answer", options: [.foreground])],
            intentIdentifiers: [], options: [.customDismissAction]),
            UNNotificationCategory(identifier: MacMessageNotifications.matterCategory, actions: [], intentIdentifiers: [], options: [])])
        return true
    }

    func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse,
                                withCompletionHandler completionHandler: @escaping () -> Void) {
        let content = response.notification.request.content
        if content.categoryIdentifier == MacMessageNotifications.matterCategory,
           response.actionIdentifier == UNNotificationDefaultActionIdentifier,
           let url = MacMessageNotifications.matterURL(content.userInfo[MacMessageNotifications.matterLinkKey]) {
            NSWorkspace.shared.open([url], withApplicationAt: Bundle.main.bundleURL,
                                    configuration: NSWorkspace.OpenConfiguration())
        } else if content.categoryIdentifier == MacCalls.category,
           response.actionIdentifier == MacCalls.answer || response.actionIdentifier == UNNotificationDefaultActionIdentifier,
           let network = content.userInfo["network"] as? String, let app = MacCalls.appURL(network: network) {
            NSWorkspace.shared.openApplication(at: app, configuration: NSWorkspace.OpenConfiguration())
        } else if response.actionIdentifier != UNNotificationDismissActionIdentifier {
            NSWorkspace.shared.open(Bundle.main.bundleURL)
        }
        completionHandler()
    }

    func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification,
                                withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void) {
        permission.recordForegroundPresentationRequest()
        completionHandler(HostNotificationPermission.foregroundOptions(for: notification.request.content))
    }
}
