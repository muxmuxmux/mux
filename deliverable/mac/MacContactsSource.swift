import Contacts
import Foundation

enum MacSourceError: Error {
    case denied, incomplete, provider
}

final class MacContactsSource {
    private let store = CNContactStore()

    func access() -> String {
        switch CNContactStore.authorizationStatus(for: .contacts) {
        case .authorized: return "ready"
        case .notDetermined: return "needs_access"
        default: return "denied"
        }
    }

    func requestAccess(completion: @escaping (String) -> Void) {
        guard access() == "needs_access" else { completion(access()); return }
        store.requestAccess(for: .contacts) { [self] _, _ in completion(access()) }
    }

    func snapshot(isCancelled: () -> Bool = { false }) throws -> [String: Any] {
        guard access() == "ready" else { throw MacSourceError.denied }
        let keys: [CNKeyDescriptor] = [
            CNContactFormatter.descriptorForRequiredKeys(for: .fullName),
            CNContactIdentifierKey as NSString,
            CNContactPhoneNumbersKey as NSString,
            CNContactEmailAddressesKey as NSString,
        ]
        let request = CNContactFetchRequest(keysToFetch: keys)
        var rows: [[String: Any]] = []
        var complete = true
        var bytes = 0
        try withoutActuallyEscaping(isCancelled) { cancelled in
            try store.enumerateContacts(with: request) { contact, stop in
                let name = CNContactFormatter.string(from: contact, style: .fullName) ?? ""
                let phones = contact.phoneNumbers.map { $0.value.stringValue }
                let emails = contact.emailAddresses.map { $0.value as String }
                bytes += name.utf8.count + contact.identifier.utf8.count
                    + phones.reduce(0) { $0 + $1.utf8.count }
                    + emails.reduce(0) { $0 + $1.utf8.count }
                if cancelled() || rows.count >= 20_000 || bytes > 4_000_000 || !((1...512).contains(contact.identifier.utf8.count)) {
                    complete = false
                    stop.pointee = true
                    return
                }
                rows.append(["key": contact.identifier, "name": name, "phones": phones, "emails": emails])
            }
        }
        guard complete && !isCancelled() && access() == "ready" else { throw MacSourceError.incomplete }
        return ["network": "maccontacts", "region": Locale.current.regionCode ?? "", "contacts": rows]
    }
}
