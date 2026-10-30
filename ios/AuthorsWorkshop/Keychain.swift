import Foundation
import Security

/// The GitHub sign-in, kept in the app's own keychain item like the Mac's
/// keychain_darwin.go. The account name is the GitHub login.
enum Keychain {
    private static let service = "com.authorsworkshop.ios.github"

    static func read() -> (login: String, token: String)? {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecReturnAttributes as String: true,
            kSecReturnData as String: true,
        ]
        var item: CFTypeRef?
        guard SecItemCopyMatching(query as CFDictionary, &item) == errSecSuccess,
              let dict = item as? [String: Any],
              let data = dict[kSecValueData as String] as? Data,
              let token = String(data: data, encoding: .utf8), !token.isEmpty
        else { return nil }
        return (dict[kSecAttrAccount as String] as? String ?? "", token)
    }

    static func write(login: String, token: String) {
        erase()
        let item: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: login,
            kSecValueData as String: Data(token.utf8),
            kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlock,
        ]
        SecItemAdd(item as CFDictionary, nil)
    }

    static func erase() {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
        ]
        SecItemDelete(query as CFDictionary)
    }
}
