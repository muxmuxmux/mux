import Foundation

@main
enum MacSystemSourcesTests {
    static func main() throws {
        try calendarReadsDoNotWaitForAnotherSource()
        print("Mac calendar reads during another source's sync passed.")
        photoScansWaitFiveMinutesWhateverTheClockDoes()
        print("Mac photo scan pause passed.")
    }

    static func photoScansWaitFiveMinutesWhateverTheClockDoes() {
        let last = Date(timeIntervalSince1970: 1_000_000)
        precondition(MacSystemSources.photoScanDue(last: nil, now: last))
        precondition(!MacSystemSources.photoScanDue(last: last, now: last))
        precondition(!MacSystemSources.photoScanDue(last: last, now: last + 299))
        precondition(MacSystemSources.photoScanDue(last: last, now: last + 300))
        precondition(MacSystemSources.photoScanDue(last: last, now: last - 3_600), "a clock set back held up the scan")
    }

    static func calendarReadsDoNotWaitForAnotherSource() throws {
        let entered = DispatchSemaphore(value: 0)
        let release = DispatchSemaphore(value: 0)
        var access = "ready"
        // Core holds the Messages read, before any history file is opened, and then fails it.
        let sources = MacSystemSources(calendarAccess: { access }) { method, _ in
            precondition(method == "imessage.cursor")
            entered.signal()
            release.wait()
            throw MacSourceError.provider
        }
        sources.publishCalendar([
            "instances": [
                ["event_id": "fixture-1", "calendar_id": "fixture-calendar", "begin": 1_000, "end": 2_000, "self_status": 1],
                ["event_id": "fixture-2", "calendar_id": "other-calendar", "begin": 1_000, "end": 2_000],
            ] as [[String: Any]],
            "attendees": ["fixture-1": [["name": "Alice"]]] as [String: [[String: Any]]],
            "reminders": ["fixture-1": [10]] as [String: [Int]],
        ])
        let synced = DispatchSemaphore(value: 0)
        DispatchQueue.global().async {
            precondition(sources.run("imessage", request: false) == "error")
            synced.signal()
        }
        precondition(entered.wait(timeout: .now() + 5) == .success)

        let read = DispatchSemaphore(value: 0)
        var rows: [[String: Any]] = []
        var details: [String: Any] = [:]
        DispatchQueue.global().async {
            rows = (try? sources.calendarOccurrences(ids: ["fixture-calendar"], start: 500, end: 1_500)) ?? []
            details = (try? sources.calendarDetails(id: "fixture-1")) ?? [:]
            read.signal()
        }
        precondition(read.wait(timeout: .now() + 5) == .success, "a calendar read waited for Messages")
        precondition(rows.map { $0["event_id"] as? String } == ["fixture-1"])
        precondition(details["self_status"] as? Int == 1 && details["reminders"] as? [Int] == [10])
        precondition((details["attendees"] as? [[String: Any]])?.count == 1)

        // Lost access hides the last read at once.
        access = "denied"
        do {
            _ = try sources.calendarOccurrences(ids: ["fixture-calendar"], start: 500, end: 1_500)
            preconditionFailure("calendar rows without access")
        } catch MacSourceError.denied {}

        release.signal()
        precondition(synced.wait(timeout: .now() + 5) == .success)

        // Without a completed read there is nothing to answer.
        access = "ready"
        sources.publishCalendar(nil)
        do {
            _ = try sources.calendarDetails(id: "fixture-1")
            preconditionFailure("calendar details without a read")
        } catch MacSourceError.denied {}
    }
}
