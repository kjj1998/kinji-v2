import Foundation
import Security

protocol TokenStoring: Sendable {
    func read() -> String?
    func save(_ token: String) throws
    func delete()
}

/// Keeps the login token in the Keychain. It can be read only while the phone is unlocked, and is
/// never copied to another device or a backup.
struct KeychainTokenStore: TokenStoring {
    struct SaveFailed: Error { let status: OSStatus }

    var service = "dev.kinji.app"

    private var item: [CFString: Any] {
        [
            kSecClass: kSecClassGenericPassword, kSecAttrService: service,
            kSecAttrAccount: "login-token",
        ]
    }

    func read() -> String? {
        (find()?[kSecValueData] as? Data).map { String(decoding: $0, as: UTF8.self) }
    }

    /// When the saved token can be read.
    func accessibility() -> String? { find()?[kSecAttrAccessible] as? String }

    func save(_ token: String) throws {
        delete()
        var new = item
        new[kSecValueData] = Data(token.utf8)
        new[kSecAttrAccessible] = kSecAttrAccessibleWhenUnlockedThisDeviceOnly
        let status = SecItemAdd(new as CFDictionary, nil)
        guard status == errSecSuccess else { throw SaveFailed(status: status) }
    }

    func delete() { SecItemDelete(item as CFDictionary) }

    private func find() -> [CFString: Any]? {
        var query = item
        query[kSecReturnData] = true
        query[kSecReturnAttributes] = true
        var found: CFTypeRef?
        guard SecItemCopyMatching(query as CFDictionary, &found) == errSecSuccess else { return nil }
        return found as? [CFString: Any]
    }
}
