import Foundation

/// A passage a beta reader highlighted, maybe with a note. Offsets are UTF-16
/// positions in the chapter's rendered prose (BookChapter.text); the quote is
/// kept too, so a highlight can find its passage again after the author edits
/// the chapter.
struct Highlight: Codable, Identifiable, Equatable {
    var id = UUID()
    var chapter: String // chapter filename
    var start: Int
    var length: Int
    var quote: String
    var note: String
    var created = Date()

    /// Where this highlight's passage is now in `text`: where it was if it's
    /// unchanged, else the nearest copy of the quote, else nil (the passage
    /// was rewritten or cut).
    func locate(in text: NSString) -> NSRange? {
        let saved = NSRange(location: start, length: length)
        if NSMaxRange(saved) <= text.length, text.substring(with: saved) == quote {
            return saved
        }
        var best: NSRange?
        var search = NSRange(location: 0, length: text.length)
        while true {
            let found = text.range(of: quote, options: [], range: search)
            if found.location == NSNotFound { break }
            if best == nil || abs(found.location - start) < abs(best!.location - start) { best = found }
            search = NSRange(location: found.location + 1, length: text.length - found.location - 1)
        }
        return best
    }
}

/// One shared book's highlights, saved as JSON in Application Support — outside
/// the book's folder, so updates from the author never touch them.
@MainActor
final class HighlightStore: ObservableObject {
    @Published private(set) var all: [Highlight] = []
    private let url: URL

    init(project: Project) {
        let dir = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("Highlights", isDirectory: true)
        url = dir.appendingPathComponent(project.url.lastPathComponent + ".json")
        if let data = try? Data(contentsOf: url) {
            all = (try? JSONDecoder().decode([Highlight].self, from: data)) ?? []
        }
    }

    func inChapter(_ filename: String) -> [Highlight] {
        all.filter { $0.chapter == filename }
    }

    @discardableResult
    func add(chapter: String, range: NSRange, in text: NSString, note: String = "") -> Highlight {
        let h = Highlight(chapter: chapter, start: range.location, length: range.length,
                          quote: text.substring(with: range), note: note)
        all.append(h)
        save()
        return h
    }

    func setNote(_ note: String, for id: UUID) {
        guard let i = all.firstIndex(where: { $0.id == id }) else { return }
        all[i].note = note
        save()
    }

    func remove(_ id: UUID) {
        all.removeAll { $0.id == id }
        save()
    }

    private func save() {
        try? FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        if let data = try? JSONEncoder().encode(all) {
            try? data.write(to: url, options: .atomic)
        }
    }
}
