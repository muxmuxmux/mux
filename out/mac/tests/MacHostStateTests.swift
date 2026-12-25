import Foundation

@main
enum MacHostStateTests {
    static func main() {
        idleStopKeepsItsGrace()
        signalsReportOnlyWhatMatters()
        reportsFollowTheMac()
        print("MacHostStateTests passed")
    }

    static func idleStopKeepsItsGrace() {
        // A window that never comes back.
        var idle = HostIdleStop()
        let only = idle.schedule()
        precondition(idle.check(only, at: 15) == .stop)

        // The window reconnects at 5 s and disconnects at 14 s: the first timer is void, the second counts.
        idle = HostIdleStop()
        let first = idle.schedule()
        idle.connected()
        precondition(idle.check(first, at: 15) == .none)
        let second = idle.schedule()
        precondition(idle.check(first, at: 15) == .none && idle.check(second, at: 29) == .stop)

        // The window asks about the saved logins every second, then goes away.
        idle = HostIdleStop()
        let start = idle.schedule()
        for uptime in 1...60 {
            idle.recoveryBegan()
            idle.recoveryEnded(at: TimeInterval(uptime))
        }
        precondition(idle.check(start, at: 60) == .again(after: 15))
        precondition(idle.check(start, at: 75) == .stop)

        // A Keychain question can stay open for longer than the grace.
        idle.recoveryBegan()
        precondition(idle.check(start, at: 500) == .again(after: 15))
        idle.recoveryEnded(at: 510)
        precondition(idle.check(start, at: 515) == .again(after: 15) && idle.check(start, at: 530) == .stop)
    }

    static func signalsReportOnlyWhatMatters() {
        let full = MacDeviceSignals(charging: false, network: "wifi", batteryPct: 60)
        func at(_ pct: Int?) -> MacDeviceSignals { var s = full; s.batteryPct = pct; return s }
        precondition(!full.changed(since: full) && !at(56).changed(since: full) && at(55).changed(since: full))
        precondition(at(20).changed(since: at(21)) && at(15).changed(since: at(16)) && !at(14).changed(since: at(15)))
        precondition(at(nil).changed(since: full) && full.changed(since: at(nil)) && !at(nil).changed(since: at(nil)))
        var saver = full
        saver.powerSave = true
        precondition(saver.changed(since: full))
        let params = full.params(reason: "power", wake: false)
        precondition(Set(params.keys) == ["screen_on", "power_save", "charging", "network", "metered", "battery_pct", "reason", "wake"])
        precondition(params["battery_pct"] as? Int == 60 && params["charging"] as? Bool == false)
        precondition(at(nil).params(reason: "power", wake: false)["battery_pct"] == nil)
    }

    static func reportsFollowTheMac() {
        var signals = MacDeviceSignals(network: "wifi")
        var sent: [String] = []
        let reporter = MacDeviceReporter(delay: .milliseconds(50), read: { signals }, send: {
            sent.append("\($0["reason"]!) \($0["wake"]!) \($0["screen_on"]!) \($0["network"]!)")
        })
        // Changes the Mac as the reporter sees it, then answers what the notices led to.
        // Holding the queue makes the notices arrive together, and the later timer runs after the report's.
        func after(_ change: () -> Void = {}, _ notices: () -> Void) -> [String] {
            let settled = DispatchSemaphore(value: 0)
            reporter.queue.sync { change(); notices() }
            reporter.queue.async {
                reporter.queue.asyncAfter(deadline: .now() + .milliseconds(100)) { settled.signal() }
            }
            settled.wait()
            return reporter.queue.sync { defer { sent = [] }; return sent }
        }
        precondition(after { reporter.note("service_start") } == ["service_start false true wifi"])
        // Nothing new.
        precondition(after { reporter.note(); reporter.sample() }.isEmpty)
        precondition(after({ signals.screenOn = false }) { reporter.note() } == ["screen_off false false wifi"])
        // The display, the wake and the network arrive together: one report, one check.
        precondition(after({ signals.screenOn = true; signals.network = "ethernet" }) {
            reporter.note()
            reporter.note("mac_wake", wake: true)
            reporter.note()
        } == ["mac_wake true true ethernet"])
        // The unlock reaches Core whatever else happens at the same time.
        precondition(after { reporter.note("unlock"); reporter.note("mac_wake", wake: true) } == ["unlock true true ethernet"])
        // Losing the network needs no check; its return does.
        precondition(after({ signals.network = "none" }) { reporter.note() } == ["network false true none"])
        precondition(after({ signals.network = "wifi" }) { reporter.note() } == ["network true true wifi"])
        // The heartbeat finds what is not announced.
        precondition(after({ signals.charging = false }) { reporter.sample() } == ["power false true wifi"])
        // A display that wakes checks the connections, like a phone's screen.
        precondition(after({ signals.screenOn = false }) { reporter.sample() } == ["screen_off false false wifi"])
        precondition(after({ signals.screenOn = true }) { reporter.sample() } == ["screen_on true true wifi"])
    }
}
