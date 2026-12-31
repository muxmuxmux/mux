import AppKit
import AVFoundation
import Foundation
import IOKit.ps
import Network
import UserNotifications

/// The Mac's device facts and effects behind phone tools (phone-tools.md "Mac"). Tests use a fake.
protocol MacPhoneDevice {
    /// IOKit power source descriptions.
    func powerSources() -> [[String: Any]]
    /// The current network path, or nil if none was reported in time.
    func networkPath() -> MacNetworkPath?
    func osMajor() -> Int
    func appVersion() -> String?
    /// Whether the host may post notifications; nil if unknown.
    func notificationsAuthorized() -> Bool?
    /// Copies text marked concealed, so clipboard managers skip it.
    func copyConcealed(_ text: String) -> Bool
    func clockApp() -> URL?
    func open(_ app: URL) -> Bool
    /// Whether an installed voice exists for the language tag (or the default language).
    func hasLocalVoice(_ locale: String?) -> Bool
    /// Speaks and blocks until done or stopped; returns "spoken", "stopped" or nil without a voice.
    func speak(_ text: String, locale: String?) -> String?
    func stopSpeaking()
}

struct MacNetworkPath {
    var satisfied: Bool
    var expensive: Bool
    var wifi: Bool
    var wired: Bool
    var cellular: Bool
}

extension MacNetworkPath {
    init(_ path: NWPath) {
        self.init(satisfied: path.status == .satisfied, expensive: path.isExpensive,
                  wifi: path.usesInterfaceType(.wifi), wired: path.usesInterfaceType(.wiredEthernet),
                  cellular: path.usesInterfaceType(.cellular))
    }
}

/// Mac tools served by the Swift host. The desktop app adds paste and photo selection, and asks
/// for approval before any per-use call arrives here.
final class MacPhoneTools {
    static let hostTools = ["phone.battery.get", "phone.network.get", "phone.device.get",
                            "phone.notifications.status", "phone.clipboard.copy_text",
                            "phone.alarm.open_clock", "phone.tts.speak"]
    private let device: MacPhoneDevice

    init(device: MacPhoneDevice = SystemMacPhoneDevice()) { self.device = device }

    /// The host tools this Mac supports right now.
    var tools: [String] {
        Self.hostTools.filter { tool in
            switch tool {
            case "phone.alarm.open_clock": return device.clockApp() != nil
            case "phone.tts.speak": return device.hasLocalVoice(nil)
            default: return true
            }
        }
    }

    /// Runs one tool and returns `{"outcome": ..., "result": {...}}`.
    func run(_ tool: String, args: [String: Any]) -> [String: Any] {
        switch tool {
        case "phone.battery.get":
            return ok(Self.battery(device.powerSources()))
        case "phone.network.get":
            guard let path = device.networkPath() else { return outcome("timeout") }
            return ok(Self.network(path))
        case "phone.device.get":
            var r: [String: Any] = ["platform": "macos", "os_major": device.osMajor(), "form_factor": "desktop"]
            if let v = device.appVersion() { r["app_version"] = v }
            return ok(r)
        case "phone.notifications.status":
            guard let enabled = device.notificationsAuthorized() else { return outcome("unavailable") }
            return ok(["enabled": enabled])
        case "phone.clipboard.copy_text":
            guard let text = args["text"] as? String, !text.isEmpty, text.count <= 1024 else { return outcome("unavailable") }
            return device.copyConcealed(text) ? ok(["copied": true]) : outcome("unavailable")
        case "phone.alarm.open_clock":
            guard let app = device.clockApp() else { return outcome("unavailable") }
            return device.open(app) ? ok(["opened": true]) : outcome("unavailable")
        case "phone.tts.speak":
            guard let text = args["text"] as? String, !text.isEmpty, text.count <= 500 else { return outcome("unavailable") }
            let locale = args["locale"] as? String
            guard let status = device.speak(text, locale: locale) else { return outcome("unavailable") }
            return ok(["status": status])
        default:
            return outcome("unavailable")
        }
    }

    func stop() { device.stopSpeaking() }

    static func battery(_ sources: [[String: Any]]) -> [String: Any] {
        guard let cell = sources.first(where: { $0[kIOPSTypeKey] as? String == kIOPSInternalBatteryType }),
              let current = cell[kIOPSCurrentCapacityKey] as? Int,
              let max = cell[kIOPSMaxCapacityKey] as? Int, max > 0 else {
            return ["present": false, "charging": false, "saver": ProcessInfo.processInfo.isLowPowerModeEnabled]
        }
        let state = cell[kIOPSPowerSourceStateKey] as? String
        let charging = cell[kIOPSIsChargingKey] as? Bool ?? (state == kIOPSACPowerValue)
        return ["present": true, "percent": Swift.max(0, Swift.min(100, current * 100 / max)), "charging": charging,
                "saver": ProcessInfo.processInfo.isLowPowerModeEnabled]
    }

    static func network(_ p: MacNetworkPath) -> [String: Any] {
        let transport: String
        if !p.satisfied { transport = "none" }
        else if p.wifi { transport = "wifi" }
        else if p.wired { transport = "ethernet" }
        else if p.cellular { transport = "cellular" }
        else { transport = "other" }
        // NWPath reports reachability, not a validated internet check.
        return ["connected": p.satisfied, "validated": false, "metered": p.expensive, "transport": transport]
    }

    private func ok(_ result: [String: Any]) -> [String: Any] { ["outcome": "ok", "result": result] }
    private func outcome(_ o: String) -> [String: Any] { ["outcome": o] }
}

/// The real Mac device.
final class SystemMacPhoneDevice: MacPhoneDevice {
    private let speech = MacSpeech()

    func powerSources() -> [[String: Any]] {
        guard let info = IOPSCopyPowerSourcesInfo()?.takeRetainedValue(),
              let list = IOPSCopyPowerSourcesList(info)?.takeRetainedValue() as? [CFTypeRef] else { return [] }
        return list.compactMap { IOPSGetPowerSourceDescription(info, $0)?.takeUnretainedValue() as? [String: Any] }
    }

    func networkPath() -> MacNetworkPath? {
        let monitor = NWPathMonitor()
        let done = DispatchSemaphore(value: 0)
        var result: MacNetworkPath?
        let lock = NSLock()
        monitor.pathUpdateHandler = { path in
            lock.lock()
            if result == nil {
                result = MacNetworkPath(path)
                done.signal()
            }
            lock.unlock()
        }
        monitor.start(queue: DispatchQueue(label: "io.most.phone.network"))
        _ = done.wait(timeout: .now() + 2)
        monitor.cancel()
        lock.lock()
        defer { lock.unlock() }
        return result
    }

    func osMajor() -> Int { ProcessInfo.processInfo.operatingSystemVersion.majorVersion }

    func appVersion() -> String? {
        Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String
    }

    func notificationsAuthorized() -> Bool? {
        guard Bundle.main.bundleIdentifier != nil else { return nil }
        let done = DispatchSemaphore(value: 0)
        var status: UNAuthorizationStatus?
        UNUserNotificationCenter.current().getNotificationSettings { settings in
            status = settings.authorizationStatus
            done.signal()
        }
        guard done.wait(timeout: .now() + 2) == .success, let s = status else { return nil }
        return s == .authorized || s == .provisional
    }

    func copyConcealed(_ text: String) -> Bool {
        DispatchQueue.main.sync {
            Self.writeConcealed(text, to: .general)
        }
    }

    static func copyOneTimeCode(_ code: String?, expiresAt: Int64?, now: Int64, write: (String) -> Bool) -> Bool {
        guard let code, let expiresAt, expiresAt > now, (4...10).contains(code.utf8.count),
              code.utf8.allSatisfy({ (48...57).contains($0) || (65...90).contains($0) }) else { return false }
        return write(code)
    }

    static func writeConcealed(_ text: String, to board: NSPasteboard, localOnly: Bool = false) -> Bool {
        let item = NSPasteboardItem()
        item.setString(text, forType: .string)
        // The nspasteboard.org markers that clipboard managers honour.
        item.setString("", forType: NSPasteboard.PasteboardType("org.nspasteboard.ConcealedType"))
        item.setString("", forType: NSPasteboard.PasteboardType("org.nspasteboard.TransientType"))
        if localOnly {
            board.prepareForNewContents(with: .currentHostOnly)
        } else {
            board.clearContents()
        }
        return board.writeObjects([item])
    }

    func clockApp() -> URL? { NSWorkspace.shared.urlForApplication(withBundleIdentifier: "com.apple.clock") }

    func open(_ app: URL) -> Bool {
        let done = DispatchSemaphore(value: 0)
        var opened = false
        NSWorkspace.shared.openApplication(at: app, configuration: NSWorkspace.OpenConfiguration()) { running, _ in
            opened = running != nil
            done.signal()
        }
        return done.wait(timeout: .now() + 10) == .success && opened
    }

    private func voice(_ locale: String?) -> AVSpeechSynthesisVoice? {
        let language = locale ?? AVSpeechSynthesisVoice.currentLanguageCode()
        let prefix = String(language.split(separator: "-").first ?? "")
        // Installed system voices synthesize locally.
        let voices = AVSpeechSynthesisVoice.speechVoices().filter { $0.language == language || $0.language.hasPrefix(prefix + "-") }
        return voices.first { $0.language == language } ?? voices.first
    }

    func hasLocalVoice(_ locale: String?) -> Bool { voice(locale) != nil }

    func speak(_ text: String, locale: String?) -> String? {
        speech.speak { turn in
            guard let voice = self.voice(locale) else { return nil }
            let synth = AVSpeechSynthesizer()
            let delegate = SpeechDelegate { stopped in turn.finish(stopped ? "stopped" : "spoken") }
            synth.delegate = delegate
            let utterance = AVSpeechUtterance(string: text)
            utterance.voice = voice
            return (begin: { synth.speak(utterance) },
                    // Held until the turn ends, this also keeps the synthesizer's weak delegate alive.
                    silence: { withExtendedLifetime(delegate) { _ = synth.stopSpeaking(at: .immediate) } })
        }
    }

    func stopSpeaking() { speech.stop() }
}

/// One spoken text. The first end wins, so a stop counts from the moment the turn exists, also
/// before its voice starts.
final class MacSpeechTurn {
    private let lock = NSLock()
    private let done = DispatchSemaphore(value: 0)
    private var status: String?
    private var silence: (() -> Void)?

    /// Starts the voice unless the turn already ended. Runs on the queue that owns the voice.
    fileprivate func start(_ begin: () -> Void, silence: @escaping () -> Void) {
        let ended = lock.withLock { () -> Bool in
            if status == nil { self.silence = silence }
            return status != nil
        }
        if !ended { begin() }
    }

    /// Ends the turn once and answers what silences its voice, if that started.
    @discardableResult
    func finish(_ status: String) -> (() -> Void)? {
        lock.withLock {
            guard self.status == nil else { return nil }
            self.status = status
            let silence = self.silence
            self.silence = nil
            done.signal()
            return silence
        }
    }

    fileprivate func wait(_ timeout: DispatchTimeInterval) -> String? {
        done.wait(timeout: .now() + timeout) == .success ? lock.withLock { status } : nil
    }
}

/// Every turn that is starting or speaking. A stop ends them all.
final class MacSpeech {
    typealias Voice = (begin: () -> Void, silence: () -> Void)
    private let queue: DispatchQueue
    private let lock = NSLock()
    private var turns: [MacSpeechTurn] = []

    init(queue: DispatchQueue = .main) { self.queue = queue }

    /// Blocks until the voice ends, a stop, or the timeout; nil when `voice` has none to offer.
    func speak(timeout: DispatchTimeInterval = .seconds(120), voice: (MacSpeechTurn) -> Voice?) -> String? {
        let turn = MacSpeechTurn()
        lock.withLock { turns.append(turn) }
        defer { lock.withLock { turns.removeAll { $0 === turn } } }
        guard let offered = voice(turn) else { return nil }
        queue.async { turn.start(offered.begin, silence: offered.silence) }
        if let status = turn.wait(timeout) { return status }
        end(turn)
        return "stopped"
    }

    func stop() {
        for turn in lock.withLock({ turns }) { end(turn) }
    }

    private func end(_ turn: MacSpeechTurn) {
        if let silence = turn.finish("stopped") { queue.async(execute: silence) }
    }
}

private final class SpeechDelegate: NSObject, AVSpeechSynthesizerDelegate {
    private let finished: (Bool) -> Void
    init(_ finished: @escaping (Bool) -> Void) { self.finished = finished }
    func speechSynthesizer(_ s: AVSpeechSynthesizer, didFinish u: AVSpeechUtterance) { finished(false) }
    func speechSynthesizer(_ s: AVSpeechSynthesizer, didCancel u: AVSpeechUtterance) { finished(true) }
}
