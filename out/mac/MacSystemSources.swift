import AppKit
import Foundation

final class MacSystemSources {
    private lazy var contacts = MacContactsSource()
    private var contactsFreshness = MacContactsFreshness()
    private lazy var calendar = MacCalendarSource()
    private lazy var photos = MacPhotosSource()
    private var photoCursor: String?
    private var photoScanID: UUID?
    private var photoOffset = 0
    private var lastPhotoScan: Date?
    private let messages = MacMessagesSource(database: FileManager.default.homeDirectoryForCurrentUser
        .appendingPathComponent("Library/Messages/chat.db"))
    private let queue = DispatchQueue(label: "io.most.desktop.system-sources", qos: .utility)
    private let core: (String, [String: Any]) throws -> Any
    private var pendingPermission: [String: UUID] = [:]
    private var permissionErrors: Set<String> = []
    // What the app may read while the queue is busy with a source, guarded by the lock.
    private let published = NSLock()
    private var cachedCalendar: [String: Any]?
    private var photoBrowsing = false
    private var photoStops = 0
    private let calendarAccess: () -> String
    private var nextCalendarHistoryAttempt: TimeInterval = 0
    private lazy var historyDevice = SystemMacPhoneDevice()

    init(calendarAccess: @escaping () -> String = MacCalendarSource.currentAccess,
         core: @escaping (String, [String: Any]) throws -> Any) {
        self.calendarAccess = calendarAccess
        self.core = core
    }

    /// Saves to Contacts (contacts.md "Saving and editing phone contacts"), on the sources queue.
    func contactsWrite(_ method: String, _ params: [String: Any]) throws -> Any {
        try queue.sync {
            func text(_ key: String) -> String { params[key] as? String ?? "" }
            if !["desktop.contacts.capabilities", "desktop.contacts.containers", "desktop.contacts.name"].contains(method) {
                contactsFreshness.note(nil, uptime: 0)
            }
            switch method {
            case "desktop.contacts.capabilities":
                return ["notes": contacts.notesAllowed]
            case "desktop.contacts.containers":
                return try contacts.writableContainers()
            case "desktop.contacts.create":
                var photo: Data?
                let path = text("photo_path")
                if !path.isEmpty { photo = try? Data(contentsOf: URL(fileURLWithPath: path)) }
                return try contacts.createContact(container: text("container"), given: text("given"), family: text("family"),
                    phones: params["phones"] as? [String] ?? [], emails: params["emails"] as? [String] ?? [],
                    note: text("note"), photo: photo)
            case "desktop.contacts.name":
                return try contacts.name(of: text("id"))
            case "desktop.contacts.edit_name":
                try contacts.editName(of: text("id"), oldGiven: text("old_given"), oldFamily: text("old_family"),
                    given: text("given"), family: text("family"))
                return NSNull()
            case "desktop.contacts.edit_note":
                try contacts.writeNote(to: text("id"), old: text("old"), value: text("value"))
                return NSNull()
            case "desktop.contacts.add":
                try contacts.addDetail(to: text("id"), kind: text("kind"), value: text("value"))
                return NSNull()
            default:
                throw MacSourceError.provider
            }
        }
    }

    func run(_ source: String, request: Bool) -> String {
        queue.sync {
            if source == "imessage" {
                do {
                    var after = try number(core("imessage.cursor", [:]))
                    // One timer tick can catch up several pages without monopolizing the helper.
                    for _ in 0..<5 {
                        let page = try messages.page(after: after)
                        let next = try number(core("imessage.ingest", page))
                        if next == after {
                            // Historical caption repair has its own checkpoint.
                            // A repair failure cannot hold or reset regular ingestion.
                            try? repairMessageCaptions()
                            return "ready"
                        }
                        after = next
                    }
                    return "catching_up"
                } catch MacMessagesError.historyMissing {
                    return "messages_missing"
                } catch MacSourceError.denied {
                    return "denied"
                } catch {
                    return "error"
                }
            }
            guard ["maccontacts", "maccalendar", "macphotos"].contains(source) else { return "error" }
            let isContacts = source == "maccontacts"
            let isPhotos = source == "macphotos"
            let method = isContacts ? "contacts" : "calendar"
            let access = isContacts ? contacts.access() : (isPhotos ? photos.access() : calendar.access())
            if access == "needs_access" && request && pendingPermission[source] == nil {
                let attempt = UUID()
                pendingPermission[source] = attempt
                permissionErrors.remove(source)
                queue.asyncAfter(deadline: .now() + 120) { [self] in
                    guard pendingPermission[source] == attempt else { return }
                    pendingPermission.removeValue(forKey: source)
                    permissionErrors.insert(source)
                }
                DispatchQueue.main.async { [self] in
                    let completed: (String) -> Void = { [self] result in
                        queue.async { [self] in
                            guard pendingPermission[source] == attempt else { return }
                            pendingPermission.removeValue(forKey: source)
                            if result == "permission_error" { permissionErrors.insert(source) }
                        }
                    }
                    if isContacts { contacts.requestAccess(completion: completed) }
                    else if isPhotos { photos.requestAccess(completion: completed) }
                    else { calendar.requestAccess(completion: completed) }
                }
            }
            if isPhotos {
                if access == "ready" || access == "limited" {
                    permissionErrors.remove(source)
                    return syncPhotos(access: access, refresh: request)
                }
                published.withLock { photoBrowsing = false }
                resetPhotoScan()
                lastPhotoScan = nil
                if pendingPermission[source] != nil { return "waiting" }
                return permissionErrors.contains(source) && access == "needs_access" ? "permission_error" : access
            }
            if access != "ready" {
                if isContacts { contactsFreshness.note(nil, uptime: 0) } else { publishCalendar(nil) }
                if access == "denied" {
                    _ = try? core(method + ".device_state", ["network": source, "state": "off"])
                }
                if pendingPermission[source] != nil { return "waiting" }
                if access == "needs_access" && permissionErrors.contains(source) { return "permission_error" }
                return access
            }
            permissionErrors.remove(source)
            let uptime = ProcessInfo.processInfo.systemUptime
            let mark = isContacts ? contacts.mark() : nil
            // A read the user asked for always runs.
            if isContacts, !request, contactsFreshness.isCurrent(mark, uptime: uptime) { return "ready" }
            do {
                let snapshot = try isContacts ? contacts.snapshot() : calendar.snapshot(now: Date())
                _ = try core(method + ".device_sync", snapshot)
                if isContacts {
                    contactsFreshness.note(mark, uptime: uptime)
                } else {
                    publishCalendar(snapshot)
                    syncCalendarHistory()
                }
                return "ready"
            } catch {
                if isContacts { contactsFreshness.note(nil, uptime: 0) }
                _ = try? core(method + ".device_state", [
                    "network": source, "state": "error", "message": "Could not complete the Mac source read",
                ])
                return "error"
            }
        }
    }

    private func syncCalendarHistory() {
        let uptime = ProcessInfo.processInfo.systemUptime
        guard uptime >= nextCalendarHistoryAttempt else { return }
        do {
            guard let window = try core("calendar.history_next", ["network": "maccalendar"]) as? [String: Any],
                  let start = window["window_start"] as? NSNumber, let end = window["window_end"] as? NSNumber,
                  !ProcessInfo.processInfo.isLowPowerModeEnabled,
                  let path = historyDevice.networkPath(), path.satisfied, !path.expensive else { return }
            nextCalendarHistoryAttempt = uptime + 1_800
            let page = try calendar.history(start: start.int64Value, end: end.int64Value)
            _ = try core("calendar.device_history", page)
        } catch {
            // A failed history page keeps its cursor. It cannot invalidate the live calendar snapshot.
            nextCalendarHistoryAttempt = uptime + 1_800
        }
    }

    private func syncPhotos(access: String, refresh: Bool) -> String {
        if refresh {
            resetPhotoScan()
            lastPhotoScan = nil
        }
        if photoCursor == nil, !Self.photoScanDue(last: lastPhotoScan, now: Date()) { return access }
        let stops = published.withLock { photoStops }
        do {
            if photoScanID == nil { photoScanID = UUID() }
            let page = try photos.page(after: photoCursor, limit: 500)
            guard let assets = page["assets"] as? [[String: Any]],
                  let scan = photoScanID, let coverage = page["coverage"] as? String else {
                throw MacSourceError.provider
            }
            _ = try core("macphotos.ingest", [
                "assets": assets, "scan_id": scan.uuidString.lowercased(),
                "offset": photoOffset, "coverage": coverage,
            ])
            // A stop during this page keeps browsing off.
            published.withLock { photoBrowsing = access == "ready" && photoStops == stops }
            photoCursor = page["next_cursor"] as? String
            photoOffset += assets.count
            if photoCursor != nil { return access == "limited" ? "limited_catching_up" : "catching_up" }
            resetPhotoScan()
            lastPhotoScan = Date()
            return access
        } catch {
            resetPhotoScan()
            return "error"
        }
    }

    /// Whether 5 minutes passed since the last whole scan. A clock set back since then ends the wait.
    static func photoScanDue(last: Date?, now: Date) -> Bool {
        guard let last else { return true }
        return !(0..<300).contains(now.timeIntervalSince(last))
    }

    private func resetPhotoScan() {
        photoCursor = nil
        photoScanID = nil
        photoOffset = 0
    }

    func stopPhotoBrowsing() {
        published.withLock {
            photoBrowsing = false
            photoStops += 1
        }
        queue.sync {
            // A scan that was already waiting for the queue started after the stop above.
            published.withLock { photoBrowsing = false }
            resetPhotoScan()
            lastPhotoScan = nil
        }
    }

    func canBrowsePhotos() -> Bool {
        guard MacPhotosSource.currentAccess() == "ready" else { return false }
        if published.withLock({ photoBrowsing }) { return true }
        // The first page may be on its way.
        queue.sync {}
        return published.withLock { photoBrowsing } && MacPhotosSource.currentAccess() == "ready"
    }

    func photoThumbnail(id: String, size: Int) -> String? {
        guard canBrowsePhotos() else { return nil }
        let finished = DispatchSemaphore(value: 0)
        let result = PhotoThumbnailResult()
        photos.thumbnail(id: id, maxSize: size) { data in
            result.set(data)
            finished.signal()
        }
        guard finished.wait(timeout: .now() + 9) == .success, canBrowsePhotos() else { return nil }
        return result.base64()
    }

    /// Replaces the calendar the app reads; nil without access.
    func publishCalendar(_ snapshot: [String: Any]?) {
        published.withLock { cachedCalendar = snapshot }
    }

    /// The last complete calendar read. Only the first one is waited for: the queue may be busy with
    /// another source for a long time.
    private func currentCalendar() throws -> [String: Any] {
        guard calendarAccess() == "ready" else { throw MacSourceError.denied }
        if let snapshot = published.withLock({ cachedCalendar }) { return snapshot }
        queue.sync {}
        guard calendarAccess() == "ready", let snapshot = published.withLock({ cachedCalendar }) else {
            throw MacSourceError.denied
        }
        return snapshot
    }

    func calendarOccurrences(ids: Set<String>, start: Int64, end: Int64) throws -> [[String: Any]] {
        guard let instances = try currentCalendar()["instances"] as? [[String: Any]] else { throw MacSourceError.denied }
        return instances.filter { row in
            guard let id = row["calendar_id"] as? String, ids.contains(id),
                  let begin = row["begin"] as? NSNumber, let finish = row["end"] as? NSNumber else { return false }
            return begin.int64Value < end && max(begin.int64Value + 1, finish.int64Value) > start
        }
    }

    func calendarDetails(id: String) throws -> [String: Any] {
        let snapshot = try currentCalendar()
        guard let instances = snapshot["instances"] as? [[String: Any]],
              let instance = instances.first(where: { $0["event_id"] as? String == id }) else {
            throw MacSourceError.denied
        }
        let attendees = snapshot["attendees"] as? [String: [[String: Any]]] ?? [:]
        let reminders = snapshot["reminders"] as? [String: [Int]] ?? [:]
        return [
            "attendees": attendees[id] ?? [],
            "reminders": reminders[id] ?? [],
            "self_status": instance["self_status"] as? Int ?? 0,
        ]
    }

    private func number(_ result: Any) throws -> Int64 {
        guard let value = result as? NSNumber else { throw MacSourceError.provider }
        return value.int64Value
    }

    private func repairMessageCaptions() throws {
        guard let plan = try core("imessage.caption_plan", [:]) as? [String: Any],
              let after = plan["after"] as? NSNumber, let until = plan["until"] as? NSNumber,
              after.int64Value < until.int64Value else { return }
        var page = try messages.page(after: after.int64Value, through: until.int64Value)
        page["until"] = until
        _ = try core("imessage.caption_page", page)
    }
}

private final class PhotoThumbnailResult: @unchecked Sendable {
    private let lock = NSLock()
    private var bytes: Data?

    func set(_ bytes: Data?) { lock.withLock { self.bytes = bytes } }
    func base64() -> String? { lock.withLock { bytes?.base64EncodedString() } }
}
