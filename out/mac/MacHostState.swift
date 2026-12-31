import AppKit
import CoreGraphics
import Foundation
import IOKit.ps
import Network

/// Decides when a helper without the desktop app stops (apps.md "macOS app"). Every schedule
/// replaces the one before it, so a timer from an earlier disconnect never cuts a later grace short.
/// Not thread-safe: the owner calls it on one queue. Times are uptime seconds.
struct HostIdleStop {
    enum Action: Equatable {
        case none, stop
        case again(after: Int)
    }

    static let grace = 15
    private var current = 0
    private var recoveries = 0
    private var lastRecovery: TimeInterval?

    /// The desktop app subscribed: any scheduled check is void.
    mutating func connected() { current += 1 }

    /// The app is gone or not there yet; the answer names the check to make later.
    mutating func schedule() -> Int {
        current += 1
        return current
    }

    /// The app asked something while the saved logins wait for the user's decision. It cannot
    /// subscribe then, so its requests are what shows it is there.
    mutating func recoveryBegan() { recoveries += 1 }

    mutating func recoveryEnded(at uptime: TimeInterval) {
        recoveries -= 1
        lastRecovery = uptime
    }

    func check(_ scheduled: Int, at uptime: TimeInterval) -> Action {
        guard scheduled == current else { return .none }
        if recoveries > 0 { return .again(after: Self.grace) }
        if let lastRecovery, uptime - lastRecovery < TimeInterval(Self.grace) { return .again(after: Self.grace) }
        return .stop
    }
}

/// What the Mac reports with device.state (battery.md "Inputs").
struct MacDeviceSignals: Equatable {
    var screenOn = true
    var powerSave = false
    var charging = true
    /// Empty until the system reported a path.
    var network = ""
    var metered = false
    var batteryPct: Int?

    /// Whether Core should hear about this. A slow drain is reported in steps of 5 %, and when it
    /// crosses the 20 % and 15 % limits Core compares with.
    func changed(since last: MacDeviceSignals) -> Bool {
        var same = last
        same.batteryPct = batteryPct
        guard self == same, let now = batteryPct, let before = last.batteryPct else {
            return self != same || (batteryPct == nil) != (last.batteryPct == nil)
        }
        return abs(now - before) >= 5 || [15, 20].contains { (now <= $0) != (before <= $0) }
    }

    func params(reason: String, wake: Bool) -> [String: Any] {
        var params: [String: Any] = [
            "screen_on": screenOn, "power_save": powerSave, "charging": charging,
            "network": network, "metered": metered, "reason": reason, "wake": wake,
        ]
        if let batteryPct { params["battery_pct"] = batteryPct }
        return params
    }
}

/// Turns notices into as few device reports as possible: notices that arrive together become one
/// report, and a report that says nothing new is dropped.
final class MacDeviceReporter {
    let queue = DispatchQueue(label: "io.most.desktop.device", qos: .utility)
    private let delay: DispatchTimeInterval
    private let read: () -> MacDeviceSignals
    private let send: ([String: Any]) -> Void
    private var last: MacDeviceSignals?
    private var reason: String?
    private var wake = false
    private var scheduled = false

    /// `read` and `send` run on the queue.
    init(delay: DispatchTimeInterval = .milliseconds(1_500), read: @escaping () -> MacDeviceSignals,
         send: @escaping ([String: Any]) -> Void) {
        self.delay = delay
        self.read = read
        self.send = send
    }

    /// Something may have changed. A `reason` makes the report go out even when nothing did, and
    /// `wake` also asks Core to check its connections.
    func note(_ reason: String? = nil, wake: Bool = false) {
        queue.async { [self] in
            // Core records the last unlock from this reason alone.
            if let reason, self.reason != "unlock" { self.reason = reason }
            self.wake = self.wake || wake
            guard !scheduled else { return }
            scheduled = true
            queue.asyncAfter(deadline: .now() + delay) { [self] in
                scheduled = false
                report()
            }
        }
    }

    /// Looks for changes the system does not announce, such as the battery level.
    func sample() {
        queue.async { [self] in
            if !scheduled { report() }
        }
    }

    private func report() {
        let now = read()
        let noted = reason
        var wake = self.wake
        reason = nil
        self.wake = false
        var derived = "power"
        if let last {
            if now.network != last.network || now.metered != last.metered {
                derived = "network"
                // A first path is no change, and an offline Mac has nothing to check.
                if now.network != last.network, !last.network.isEmpty, !["", "none"].contains(now.network) { wake = true }
            }
            if now.screenOn != last.screenOn {
                derived = now.screenOn ? "screen_on" : "screen_off"
                if now.screenOn { wake = true }
            }
            guard wake || noted != nil || now.changed(since: last) else { return }
        }
        last = now
        send(now.params(reason: noted ?? derived, wake: wake))
    }
}

/// Watches the Mac's display, network and power, and reports them (battery.md "Inputs").
final class MacDeviceWatch {
    private let device = SystemMacPhoneDevice()
    private let monitor = NWPathMonitor()
    private let send: ([String: Any]) -> Void
    // On the reporter's queue.
    private var path: MacNetworkPath?
    private var observers: [(NotificationCenter, NSObjectProtocol)] = []
    private lazy var reporter = MacDeviceReporter(read: { [unowned self] in self.signals() }, send: send)

    init(send: @escaping ([String: Any]) -> Void) {
        self.send = send
        let reporter = self.reporter
        monitor.pathUpdateHandler = { [weak self] path in
            self?.path = MacNetworkPath(path)
            reporter.note()
        }
        monitor.start(queue: reporter.queue)
        for (center, name) in [
            (NSWorkspace.shared.notificationCenter, NSWorkspace.screensDidSleepNotification),
            (NSWorkspace.shared.notificationCenter, NSWorkspace.screensDidWakeNotification),
            (NotificationCenter.default, Notification.Name.NSProcessInfoPowerStateDidChange),
        ] {
            observers.append((center, center.addObserver(forName: name, object: nil, queue: nil) { _ in reporter.note() }))
        }
        reporter.note("service_start")
    }

    deinit {
        monitor.cancel()
        for (center, observer) in observers { center.removeObserver(observer) }
    }

    func note(_ reason: String, wake: Bool = false) { reporter.note(reason, wake: wake) }
    func sample() { reporter.sample() }

    private func signals() -> MacDeviceSignals {
        let network = path.map(MacPhoneTools.network)
        return MacDeviceSignals(
            screenOn: Self.anyDisplayAwake(), powerSave: ProcessInfo.processInfo.isLowPowerModeEnabled,
            charging: Self.onACPower(),
            network: network?["transport"] as? String ?? "", metered: network?["metered"] as? Bool ?? false,
            batteryPct: MacPhoneTools.battery(device.powerSources())["percent"] as? Int)
    }

    /// A Mac without power source information, such as a desktop, counts as plugged in.
    private static func onACPower() -> Bool {
        guard let sources = IOPSCopyPowerSourcesInfo()?.takeRetainedValue(),
              let supply = IOPSGetProvidingPowerSourceType(sources)?.takeUnretainedValue() else { return true }
        return (supply as String) == kIOPSACPowerValue
    }

    /// A Mac that reports no display counts as in use, like one whose state is unknown.
    private static func anyDisplayAwake() -> Bool {
        var displays = [CGDirectDisplayID](repeating: 0, count: 16)
        var count: UInt32 = 0
        guard CGGetOnlineDisplayList(UInt32(displays.count), &displays, &count) == .success, count > 0 else { return true }
        return displays.prefix(Int(count)).contains { CGDisplayIsAsleep($0) == 0 }
    }
}
