import Foundation

/// Which project is open. It's remembered as a bookmark so the app reopens it
/// on the next launch, including a folder the writer picked in Files, which the
/// app may only reach through that bookmark.
@MainActor
final class ProjectStore: ObservableObject {
    @Published private(set) var project: Project?
    @Published private(set) var restored = false

    private static let bookmarkKey = "lastProjectBookmark"
    private var scopedURL: URL?

    /// Where New Project puts books: the app's folder in iCloud Drive, so the
    /// Mac can open them too. Falls back to the phone when iCloud is off.
    nonisolated static func newProjectsFolder() -> URL {
        if let icloud = FileManager.default.url(forUbiquityContainerIdentifier: nil) {
            let docs = icloud.appendingPathComponent("Documents", isDirectory: true)
            try? FileManager.default.createDirectory(at: docs, withIntermediateDirectories: true)
            return docs
        }
        return localFolder()
    }

    /// The app's own folder on the phone ("On My iPhone" in Files). Cloned
    /// books live here rather than in iCloud, since iCloud syncing a .git
    /// folder can corrupt it.
    nonisolated static func localFolder() -> URL {
        FileManager.default.urls(for: .documentDirectory, in: .userDomainMask)[0]
    }

    /// Books shared with this reader live here, on the phone like clones.
    nonisolated static func readingFolder() -> URL {
        localFolder().appendingPathComponent("Reading", isDirectory: true)
    }

    /// Every shared book on this phone, by name. Call off the main thread.
    nonisolated static func sharedBooks() -> [Project] {
        let dir = readingFolder()
        let names = (try? FileManager.default.contentsOfDirectory(atPath: dir.path)) ?? []
        return names.compactMap { name in
            try? Project.load(dir.appendingPathComponent(name, isDirectory: true))
        }
        .sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
    }

    @Published private(set) var openingShared = false
    @Published var sharedError: String?

    /// Opens the book a beta reader link points to, downloading it the first time.
    func openShared(_ link: String) async {
        openingShared = true
        sharedError = nil
        defer { openingShared = false }
        do {
            let dir = try await Task.detached { try Core.readerClone(link, into: Self.readingFolder()) }.value
            try await open(dir)
        } catch {
            sharedError = error.localizedDescription
        }
    }

    /// Deletes the open shared book from this phone.
    func removeShared() {
        guard let project, project.isReader else { return }
        close()
        try? FileManager.default.removeItem(at: project.url)
    }

    func restore() async {
        defer { restored = true }
        guard !openingShared else { return } // launched from a share link, which opens its own book
        guard let data = UserDefaults.standard.data(forKey: Self.bookmarkKey) else { return }
        var stale = false
        guard let url = try? URL(resolvingBookmarkData: data, bookmarkDataIsStale: &stale) else {
            UserDefaults.standard.removeObject(forKey: Self.bookmarkKey)
            return
        }
        try? await open(url)
    }

    /// Opens a project folder: from the picker, or one just created or cloned.
    func open(_ url: URL) async throws {
        release()
        let scoped = url.startAccessingSecurityScopedResource()
        do {
            let project = try await Task.detached { try Project.load(url) }.value
            if scoped { scopedURL = url }
            if let bookmark = try? url.bookmarkData() {
                UserDefaults.standard.set(bookmark, forKey: Self.bookmarkKey)
            }
            self.project = project
        } catch {
            if scoped { url.stopAccessingSecurityScopedResource() }
            throw error
        }
    }

    func close() {
        release()
        UserDefaults.standard.removeObject(forKey: Self.bookmarkKey)
    }

    private func release() {
        scopedURL?.stopAccessingSecurityScopedResource()
        scopedURL = nil
        project = nil
    }
}
