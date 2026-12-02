// Run with xcrun swiftc -swift-version 5 -target arm64-apple-macos13.0 -warnings-as-errors
// deliverable/mac/SecretStoreKey.swift deliverable/mac/tests/SecretStoreKeyTests.swift -o /tmp/mux-secret-key-tests
// The tests use fakes and never touch the real Keychain.
import Foundation
import Security

@main
enum SecretStoreKeyTests {
    static func main() throws {
        let stored = Data(repeating: 7, count: 32)
        let fresh = Data(repeating: 9, count: 32)

        precondition(secretStoreKeyAction(.found(stored), storeExists: true) == .use(stored))
        precondition(secretStoreKeyAction(.found(Data(repeating: 7, count: 16)), storeExists: true) == .refuse(errSecDecode))
        precondition(secretStoreKeyAction(.absent, storeExists: false) == .create(storeExists: false))
        precondition(secretStoreKeyAction(.absent, storeExists: true) == .create(storeExists: true))
        precondition(secretStoreKeyAction(.unavailable(errSecInteractionNotAllowed), storeExists: true)
            == .refuse(errSecInteractionNotAllowed))

        func run(_ lookup: SecretStoreKeyLookup, addStatus: OSStatus = errSecSuccess, storeExists: Bool)
            -> (key: Data?, added: [Data], notes: [String]) {
            var added: [Data] = []
            var notes: [String] = []
            let key = try? secretStoreKey(
                lookup: { lookup }, add: { added.append($0); return addStatus }, random: { fresh },
                storeExists: storeExists, note: { notes.append($0) })
            return (key, added, notes)
        }

        // An existing item is used and never rewritten.
        var result = run(.found(stored), storeExists: true)
        precondition(result.key == stored && result.added.isEmpty && result.notes.isEmpty)

        // First start: a new key is created and saved before the Core sees it.
        result = run(.absent, storeExists: false)
        precondition(result.key == fresh && result.added == [fresh] && result.notes.isEmpty)

        // A missing item with an existing store: a new key, and a note that the old store is kept aside.
        result = run(.absent, storeExists: true)
        precondition(result.key == fresh && result.added == [fresh] && result.notes.count == 1)
        precondition(!result.notes[0].contains(fresh.base64EncodedString()))

        // A locked or denied Keychain neither creates nor replaces anything.
        for status in [errSecInteractionNotAllowed, errSecAuthFailed, errSecUserCanceled] {
            result = run(.unavailable(status), storeExists: true)
            precondition(result.key == nil && result.added.isEmpty)
        }

        // A malformed item is left in place.
        result = run(.found(Data(repeating: 7, count: 31)), storeExists: true)
        precondition(result.key == nil && result.added.isEmpty)

        // If the item reappeared before the add, the add fails and the start stops.
        result = run(.absent, addStatus: errSecDuplicateItem, storeExists: true)
        precondition(result.key == nil && result.notes.isEmpty)

        // Errors carry the status only.
        let message = String(describing: SecretStoreKeyError.keychain(errSecInteractionNotAllowed))
        precondition(message.contains("\(errSecInteractionNotAllowed)"))

        let generated = try secureRandomKey()
        precondition(generated.count == 32 && generated != Data(count: 32))
        print("SecretStoreKeyTests passed")
    }
}
