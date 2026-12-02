import Foundation
import Security

// The data key of the Core's encrypted secret store (data-model.md, "Secrets"). The random 32-byte
// key is a generic-password item in the login Keychain and is handed to the Core in memory only.

enum SecretStoreKeyLookup: Equatable {
    case found(Data), absent, unavailable(OSStatus)
}

enum SecretStoreKeyAction: Equatable {
    case use(Data)
    /// The item is absent. An existing store cannot be read without the old key; the Core keeps it aside.
    case create(storeExists: Bool)
    /// A locked Keychain, denied access or a malformed item: never replace the item, try again later.
    case refuse(OSStatus)
}

enum SecretStoreKeyError: Error, CustomStringConvertible {
    case keychain(OSStatus), random(OSStatus)

    var description: String {
        switch self {
        case .keychain(let status): return "secret store key unavailable from the Keychain (\(status))"
        case .random(let status): return "secret store key could not be generated (\(status))"
        }
    }
}

func secretStoreKeyAction(_ lookup: SecretStoreKeyLookup, storeExists: Bool) -> SecretStoreKeyAction {
    switch lookup {
    case .found(let key) where key.count == 32: return .use(key)
    case .found: return .refuse(errSecDecode)
    case .absent: return .create(storeExists: storeExists)
    case .unavailable(let status): return .refuse(status)
    }
}

/// Returns the data key, creating it only when the Keychain reports the item absent. `add` must fail
/// rather than replace an item that exists, so a key that reappears is never overwritten.
func secretStoreKey(lookup: () -> SecretStoreKeyLookup, add: (Data) -> OSStatus,
                    random: () throws -> Data, storeExists: Bool, note: (String) -> Void) throws -> Data {
    switch secretStoreKeyAction(lookup(), storeExists: storeExists) {
    case .use(let key):
        return key
    case .refuse(let status):
        throw SecretStoreKeyError.keychain(status)
    case .create(let existing):
        let key = try random()
        guard key.count == 32 else { throw SecretStoreKeyError.random(errSecParam) }
        let status = add(key)
        guard status == errSecSuccess else { throw SecretStoreKeyError.keychain(status) }
        if existing {
            note("The Keychain item for the secret store key was missing; created a new key. "
                + "The Core keeps the old store aside.")
        }
        return key
    }
}

/// The login Keychain item that holds the key; the identifiers are kept from the first Mac release.
struct SecretStoreKeychainItem {
    let service: String
    let account = "core-wrapping-key"

    private var query: [String: Any] {
        [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: account,
        ]
    }

    func lookup() -> SecretStoreKeyLookup {
        var item: CFTypeRef?
        let status = SecItemCopyMatching(
            query.merging([kSecReturnData as String: true]) { _, new in new } as CFDictionary, &item)
        switch status {
        case errSecSuccess:
            guard let key = item as? Data else { return .unavailable(errSecDecode) }
            return .found(key)
        case errSecItemNotFound:
            return .absent
        default:
            return .unavailable(status)
        }
    }

    func add(_ key: Data) -> OSStatus {
        SecItemAdd(query.merging([kSecValueData as String: key]) { _, new in new } as CFDictionary, nil)
    }
}

func secureRandomKey() throws -> Data {
    var bytes = [UInt8](repeating: 0, count: 32)
    let status = SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes)
    guard status == errSecSuccess else { throw SecretStoreKeyError.random(status) }
    return Data(bytes)
}
