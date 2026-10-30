import Foundation

/// Reads and writes through NSFileCoordinator, so a project in iCloud Drive is
/// downloaded before it's read and never written mid-sync. Coordinated access
/// can wait on the network, so call these off the main thread.
enum FileAccess {
    static func read(_ url: URL) throws -> String {
        var result: Result<String, Error> = .failure(CocoaError(.fileReadUnknown))
        var coordError: NSError?
        NSFileCoordinator().coordinate(readingItemAt: url, options: [], error: &coordError) { url in
            result = Result { try String(contentsOf: url, encoding: .utf8) }
        }
        if let coordError { throw coordError }
        return try result.get()
    }

    /// Like `read`, but a missing file is "" rather than an error.
    static func readIfPresent(_ url: URL) throws -> String {
        do {
            return try read(url)
        } catch let error as CocoaError where error.code == .fileReadNoSuchFile {
            return ""
        } catch let error as NSError where error.domain == NSPOSIXErrorDomain && error.code == Int(ENOENT) {
            return ""
        }
    }

    /// Writes atomically (temp file + rename), like the Mac's writeFileAtomic,
    /// so an interrupted auto-save never truncates a chapter.
    static func write(_ text: String, to url: URL) throws {
        var result: Result<Void, Error> = .success(())
        var coordError: NSError?
        NSFileCoordinator().coordinate(writingItemAt: url, options: .forReplacing, error: &coordError) { url in
            result = Result { try Data(text.utf8).write(to: url, options: .atomic) }
        }
        if let coordError { throw coordError }
        try result.get()
    }

    /// The names of the files in a folder. Files iCloud hasn't downloaded yet
    /// show up as hidden ".name.icloud" placeholders; those are reported under
    /// their real name and asked to download, so the coordinated read that
    /// follows doesn't wait as long.
    static func fileNames(in dir: URL) throws -> [String] {
        var result: Result<[String], Error> = .success([])
        var coordError: NSError?
        NSFileCoordinator().coordinate(readingItemAt: dir, options: [], error: &coordError) { dir in
            result = Result {
                let fm = FileManager.default
                guard fm.fileExists(atPath: dir.path) else { return [] }
                return try fm.contentsOfDirectory(atPath: dir.path).compactMap { name in
                    if name.hasPrefix("."), name.hasSuffix(".icloud") {
                        let real = String(name.dropFirst().dropLast(".icloud".count))
                        try? fm.startDownloadingUbiquitousItem(at: dir.appendingPathComponent(real))
                        return real
                    }
                    return name.hasPrefix(".") ? nil : name
                }
            }
        }
        if let coordError { throw coordError }
        return try result.get()
    }
}
