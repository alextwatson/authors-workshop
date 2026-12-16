import Foundation

/// Which version of each chapter a beta reader last opened, so the chapter list
/// can mark what's new or changed since. Kept per book (by folder name, which
/// stays put when the app's container moves) in UserDefaults.
enum ReadMarkers {
    enum Status { case read, new, updated }

    private static let key = "readMarkers"

    static func status(of chapter: Chapter, in project: Project) -> Status {
        switch book(project)[chapter.filename] {
        case nil: .new
        case chapter.digest: .read
        default: .updated
        }
    }

    static func markRead(_ chapter: Chapter, in project: Project) {
        var all = UserDefaults.standard.dictionary(forKey: key) as? [String: [String: String]] ?? [:]
        all[project.url.lastPathComponent, default: [:]][chapter.filename] = chapter.digest
        UserDefaults.standard.set(all, forKey: key)
    }

    // MARK: Reading position

    /// Where the reader left off: a chapter and a character offset into its
    /// prose (-1 for the chapter's title page).
    struct Position: Equatable {
        let chapter: String
        let offset: Int
    }

    private static let positionKey = "readingPositions"

    static func position(in project: Project) -> Position? {
        let all = UserDefaults.standard.dictionary(forKey: positionKey) as? [String: [String: Any]]
        guard let saved = all?[project.url.lastPathComponent],
              let chapter = saved["chapter"] as? String, let offset = saved["offset"] as? Int else { return nil }
        return Position(chapter: chapter, offset: offset)
    }

    static func save(_ position: Position, in project: Project) {
        var all = UserDefaults.standard.dictionary(forKey: positionKey) as? [String: [String: Any]] ?? [:]
        all[project.url.lastPathComponent] = ["chapter": position.chapter, "offset": position.offset]
        UserDefaults.standard.set(all, forKey: positionKey)
    }

    private static func book(_ project: Project) -> [String: String] {
        let all = UserDefaults.standard.dictionary(forKey: key) as? [String: [String: String]]
        return all?[project.url.lastPathComponent] ?? [:]
    }
}
