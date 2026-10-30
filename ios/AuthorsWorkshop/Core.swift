import Foundation
import WorkshopCore

/// Swift-shaped wrappers around the shared Go code (../../mobile, built into
/// WorkshopCore.xcframework by ../build-core.sh), so chapter files parse
/// exactly as they do on the Mac. gomobile reports errors through an NSError
/// pointer; these turn that into `throws`.
enum Core {
    static func splitDoc(_ content: String, format: String) -> (title: String, body: String) {
        let doc = MobileSplitDoc(content, format)
        return (doc?.title ?? "", doc?.body ?? content)
    }

    static func serializeDoc(title: String, body: String, format: String) -> String {
        MobileSerializeDoc(title, body, format)
    }

    static func countWords(_ text: String) -> Int {
        MobileCountWords(text)
    }

    static func format(forExtension ext: String) -> String {
        MobileFormatForExt(ext)
    }

    struct ChapterOrder: Decodable {
        struct Part: Decodable {
            let label: String
            let before: String
        }
        let chapters: [String]
        let parts: [Part]
    }

    /// Sorts chapter filenames into the order in manuscript/order.json.
    static func orderChapters(_ filenames: [String], orderJSON: String) throws -> ChapterOrder {
        let names = String(decoding: try JSONEncoder().encode(filenames), as: UTF8.self)
        var error: NSError?
        let result = MobileOrderChapters(names, orderJSON, &error)
        if let error { throw error }
        return try JSONDecoder().decode(ChapterOrder.self, from: Data(result.utf8))
    }

    // MARK: GitHub

    struct Repo: Decodable, Identifiable {
        let name: String
        let fullName: String
        let `private`: Bool
        let cloneUrl: String
        var id: String { fullName }
    }

    static func startLogin() throws -> MobileLogin {
        var error: NSError?
        let login = MobileStartLogin(&error)
        if let error { throw error }
        return login!
    }

    /// Blocks until the writer confirms the code on github.com; call off the main thread.
    static func finishLogin(_ login: MobileLogin) throws -> (login: String, token: String) {
        var error: NSError?
        let account = MobileFinishLogin(login.deviceCode, login.interval, &error)
        if let error { throw error }
        return (account!.login, account!.token)
    }

    /// The account's repositories, or nil if GitHub says the sign-in has expired.
    static func listRepos(token: String) throws -> [Repo]? {
        var error: NSError?
        let list = MobileListRepos(token, &error)
        if let error { throw error }
        if list!.expired { return nil }
        return try JSONDecoder().decode([Repo].self, from: Data(list!.json.utf8))
    }

    /// Clones into a new folder inside `parent`; blocks, so call off the main thread.
    static func clone(_ remoteURL: String, into parent: URL, login: String, token: String) throws -> URL {
        var error: NSError?
        let path = MobileClone(parent.path, remoteURL, login, token, &error)
        if let error { throw error }
        return URL(fileURLWithPath: path, isDirectory: true)
    }

    // MARK: Beta readers

    /// Downloads the book a beta reader link points to into a new folder inside
    /// `parent` (or updates it, if it's already there); blocks, so call off the
    /// main thread.
    static func readerClone(_ link: String, into parent: URL) throws -> URL {
        var error: NSError?
        let path = MobileReaderClone(parent.path, link, &error)
        if let error { throw error }
        return URL(fileURLWithPath: path, isDirectory: true)
    }

    /// Fetches the author's latest backup into a reader copy, returning whether
    /// anything changed. Blocks, so call off the main thread.
    @discardableResult
    static func readerUpdate(_ dir: URL) throws -> Bool {
        var changed = ObjCBool(false)
        var error: NSError?
        MobileReaderUpdate(dir.path, &changed, &error)
        if let error { throw error }
        return changed.boolValue
    }

    static func isReaderCopy(_ dir: URL) -> Bool {
        MobileIsReaderCopy(dir.path)
    }
}
