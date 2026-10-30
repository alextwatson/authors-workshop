import CryptoKit
import Foundation

/// An open project folder: the same flat-file layout the Mac app uses
/// (see project.go). The phone only touches project.json and manuscript/.
struct Project: Equatable {
    let url: URL
    let name: String
    /// A beta reader's copy of someone else's book: read-only, kept up to date
    /// from GitHub.
    let isReader: Bool

    var manuscriptURL: URL { url.appendingPathComponent("manuscript", isDirectory: true) }

    /// Reads project.json, failing if the folder isn't one of ours.
    static func load(_ url: URL) throws -> Project {
        let metaURL = url.appendingPathComponent("project.json")
        let text: String
        do {
            text = try FileAccess.read(metaURL)
        } catch {
            throw ProjectError("This folder isn’t an Author's Workshop project (no project.json found).")
        }
        struct Meta: Decodable { let name: String? }
        let meta = try? JSONDecoder().decode(Meta.self, from: Data(text.utf8))
        let name = meta?.name?.trimmingCharacters(in: .whitespaces) ?? ""
        return Project(url: url, name: name.isEmpty ? url.lastPathComponent : name, isReader: Core.isReaderCopy(url))
    }

    /// Creates a new project, scaffolded exactly like the Mac's scaffoldProject
    /// (project.go), inside `parent`.
    static func create(named name: String, in parent: URL) throws -> URL {
        let dir = parent.appendingPathComponent(slugify(name), isDirectory: true)
        let fm = FileManager.default
        if fm.fileExists(atPath: dir.path) {
            throw ProjectError("A project named “\(dir.lastPathComponent)” already exists.")
        }
        for sub in ["manuscript", "characters", "worldbuilding/codex"] {
            try fm.createDirectory(at: dir.appendingPathComponent(sub), withIntermediateDirectories: true)
        }
        let now = ISO8601DateFormatter().string(from: Date())
        let meta: [String: Any] = [
            "name": name,
            "author": "",
            "description": "",
            "wordCountGoal": 80000,
            "dailyWordGoal": 500,
            "createdAt": now,
            "updatedAt": now,
            "focus": [
                "dimSentences": true, "typewriter": true, "dimTitle": true, "hideWordCount": true,
                "dimSentencesAlways": false, "typewriterAlways": false,
                "dimTitleAlways": false, "hideWordCountAlways": false,
            ],
            "manuscriptFormat": "md",
        ]
        let json = try JSONSerialization.data(withJSONObject: meta, options: [.prettyPrinted, .sortedKeys, .withoutEscapingSlashes])
        let files: [String: String] = [
            "project.json": String(decoding: json, as: UTF8.self) + "\n",
            "outline.json": "{\n  \"version\": 1,\n  \"outlines\": []\n}\n",
            "noteboard.json": "{\n  \"version\": 1,\n  \"defaultColor\": \"#bfbfbf\",\n  \"notes\": [],\n  \"threads\": []\n}\n",
            "worldbuilding/locations.json": "{\n  \"locations\": []\n}\n",
            "worldbuilding/lore.json": "{\n  \"entries\": []\n}\n",
            "manuscript/chapter-01.md": "# Chapter 1\n\n",
        ]
        for (path, content) in files {
            try FileAccess.write(content, to: dir.appendingPathComponent(path))
        }
        return dir
    }

    /// Mirrors slugify in project.go.
    static func slugify(_ name: String) -> String {
        var slug = ""
        for ch in name.lowercased() {
            if ch.isASCII, ch.isLetter || ch.isNumber {
                slug.append(ch)
            } else if !slug.hasSuffix("-") {
                slug.append("-")
            }
        }
        slug = slug.trimmingCharacters(in: CharacterSet(charactersIn: "-"))
        return slug.isEmpty ? "untitled-project" : slug
    }
}

/// One chapter file in manuscript/.
struct Chapter: Identifiable, Hashable {
    let filename: String
    let title: String
    let wordCount: Int
    /// A fingerprint of the file, so a reader can tell when it has changed.
    let digest: String
    var id: String { filename }

    /// "md" or "txt", from the file's extension.
    var format: String { Core.format(forExtension: "." + (filename as NSString).pathExtension) }
}

/// Chapters grouped under the Part dividers saved in order.json. The first
/// section has no label when chapters come before any Part.
struct ChapterSection: Identifiable {
    let label: String?
    var chapters: [Chapter]
    var id: String { chapters.first?.id ?? label ?? "" }
}

extension Project {
    /// Lists the manuscript's chapters in the writer's order, like ListChapters
    /// (app.go). Call off the main thread.
    func chapterSections() throws -> [ChapterSection] {
        let names = try FileAccess.fileNames(in: manuscriptURL).filter {
            let ext = ($0 as NSString).pathExtension.lowercased()
            return ext == "md" || ext == "txt"
        }
        let orderJSON = try FileAccess.readIfPresent(manuscriptURL.appendingPathComponent("order.json"))
        let order = try Core.orderChapters(names, orderJSON: orderJSON)
        let partsByChapter = Dictionary(order.parts.map { ($0.before, $0.label) }, uniquingKeysWith: { first, _ in first })

        var sections: [ChapterSection] = []
        for name in order.chapters {
            let content = try FileAccess.read(manuscriptURL.appendingPathComponent(name))
            let (title, body) = Core.splitDoc(content, format: Core.format(forExtension: "." + (name as NSString).pathExtension))
            let chapter = Chapter(
                filename: name,
                title: title.isEmpty ? (name as NSString).deletingPathExtension : title,
                wordCount: Core.countWords(body),
                digest: SHA256.hash(data: Data(content.utf8)).prefix(8).map { String(format: "%02x", $0) }.joined()
            )
            if let label = partsByChapter[name] {
                sections.append(ChapterSection(label: label, chapters: [chapter]))
            } else if sections.isEmpty {
                sections.append(ChapterSection(label: nil, chapters: [chapter]))
            } else {
                sections[sections.count - 1].chapters.append(chapter)
            }
        }
        return sections
    }

    func chapterURL(_ chapter: Chapter) -> URL {
        manuscriptURL.appendingPathComponent(chapter.filename)
    }
}

struct ProjectError: LocalizedError {
    let message: String
    init(_ message: String) { self.message = message }
    var errorDescription: String? { message }
}
