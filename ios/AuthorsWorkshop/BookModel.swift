import SwiftUI
import UIKit

/// One chapter of a shared book, ready to read: its prose with markdown
/// emphasis resolved, and where that emphasis falls.
struct BookChapter: Identifiable {
    let chapter: Chapter
    let part: String?
    /// The prose as shown. Highlight and position offsets index into this.
    let text: String
    let emphasis: [(range: NSRange, traits: UIFontDescriptor.SymbolicTraits)]
    var id: String { chapter.filename }
    var title: String { chapter.title }

    /// Reads every chapter in `sections` (Project.chapterSections). Call off
    /// the main thread.
    static func load(_ project: Project, sections: [ChapterSection]) -> [BookChapter] {
        sections.flatMap { section in
            section.chapters.enumerated().map { i, chapter in
                let file = (try? FileAccess.read(project.chapterURL(chapter))) ?? ""
                let body = Core.splitDoc(file, format: chapter.format).body
                return render(chapter, part: i == 0 ? section.label : nil, body: body)
            }
        }
    }

    private static func render(_ chapter: Chapter, part: String?, body: String) -> BookChapter {
        guard chapter.format == "md",
              let md = try? AttributedString(markdown: body, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace))
        else { return BookChapter(chapter: chapter, part: part, text: body, emphasis: []) }
        var emphasis: [(NSRange, UIFontDescriptor.SymbolicTraits)] = []
        var at = 0
        for run in md.runs {
            let length = String(md[run.range].characters).utf16.count
            if let intent = run.inlinePresentationIntent {
                var traits: UIFontDescriptor.SymbolicTraits = []
                if intent.contains(.emphasized) { traits.insert(.traitItalic) }
                if intent.contains(.stronglyEmphasized) { traits.insert(.traitBold) }
                if !traits.isEmpty { emphasis.append((NSRange(location: at, length: length), traits)) }
            }
            at += length
        }
        return BookChapter(chapter: chapter, part: part, text: String(md.characters), emphasis: emphasis)
    }
}

/// A place in the book in Pages mode: page 0 is a chapter's title page, and
/// page n its nth page of prose.
struct PagePosition: Hashable, Comparable {
    let chapter: Int
    let page: Int

    static func < (a: Self, b: Self) -> Bool {
        (a.chapter, a.page) < (b.chapter, b.page)
    }
}

/// The open shared book: its chapters, how they're set for the current text
/// size, theme and page size, and where the reader is.
@MainActor
final class BookModel: ObservableObject {
    let chapters: [BookChapter]
    @Published var position: PagePosition
    /// Bumped whenever pages must be laid out again (text size, page size).
    @Published private(set) var layoutVersion = 0

    private(set) var textSize: Double
    private(set) var palette: ReaderPalette
    private(set) var pageSize: CGSize = .zero
    private var pageRanges: [Int: [NSRange]] = [:]
    /// Where to open once the page size is known (-1 = the title page).
    private var startOffset: Int?
    private var setText: [Int: NSAttributedString] = [:]

    /// Room around the prose on a page, leaving space for the controls.
    static let pageInsets = UIEdgeInsets(top: 64, left: 28, bottom: 52, right: 28)

    init(chapters: [BookChapter], chapter: Int, offset: Int, textSize: Double, palette: ReaderPalette) {
        self.chapters = chapters
        self.position = PagePosition(chapter: chapter, page: 0)
        self.startOffset = offset
        self.textSize = textSize
        self.palette = palette
    }

    func configure(textSize: Double, palette: ReaderPalette) {
        guard textSize != self.textSize || palette.text != self.palette.text else { return }
        let offset = currentOffset
        self.textSize = textSize
        self.palette = palette
        relayout(keeping: offset)
    }

    func setPageSize(_ size: CGSize) {
        guard size != pageSize, size.width > 0, size.height > 0 else { return }
        let offset = startOffset ?? currentOffset
        startOffset = nil
        pageSize = size
        relayout(keeping: offset)
    }

    private func relayout(keeping offset: Int) {
        pageRanges = [:]
        setText = [:]
        position = pagePosition(chapter: position.chapter, offset: offset)
        layoutVersion += 1
    }

    // MARK: Text

    var bodyFont: UIFont { Self.font(size: textSize, traits: []) }

    static func font(size: Double, traits: UIFontDescriptor.SymbolicTraits) -> UIFont {
        let base = UIFont(name: "IowanOldStyle-Roman", size: size) ?? .systemFont(ofSize: size)
        guard !traits.isEmpty, let descriptor = base.fontDescriptor.withSymbolicTraits(traits) else { return base }
        return UIFont(descriptor: descriptor, size: size)
    }

    /// A chapter's prose, set in the reader's size and colors (no highlights).
    func attributedText(_ index: Int) -> NSAttributedString {
        if let cached = setText[index] { return cached }
        let chapter = chapters[index]
        let paragraph = NSMutableParagraphStyle()
        paragraph.lineSpacing = textSize * 0.37
        let text = NSMutableAttributedString(string: chapter.text, attributes: [
            .font: bodyFont,
            .foregroundColor: palette.text,
            .paragraphStyle: paragraph,
        ])
        for (range, traits) in chapter.emphasis where NSMaxRange(range) <= text.length {
            text.addAttribute(.font, value: Self.font(size: textSize, traits: traits), range: range)
        }
        setText[index] = text
        return text
    }

    // MARK: Pages

    private var textArea: CGSize {
        CGSize(width: pageSize.width - Self.pageInsets.left - Self.pageInsets.right,
               height: pageSize.height - Self.pageInsets.top - Self.pageInsets.bottom)
    }

    /// The character range of each prose page of a chapter, laid out lazily.
    func pages(_ index: Int) -> [NSRange] {
        if let cached = pageRanges[index] { return cached }
        let area = textArea
        guard area.width > 0, area.height > 0 else { return [] }
        let storage = NSTextStorage(attributedString: attributedText(index))
        let layout = NSLayoutManager()
        storage.addLayoutManager(layout)
        var ranges: [NSRange] = []
        while ranges.last.map(NSMaxRange) ?? 0 < storage.length {
            let container = NSTextContainer(size: area)
            container.lineFragmentPadding = 0
            layout.addTextContainer(container)
            let glyphs = layout.glyphRange(for: container)
            if glyphs.length == 0 { break }
            ranges.append(layout.characterRange(forGlyphRange: glyphs, actualGlyphRange: nil))
        }
        pageRanges[index] = ranges
        return ranges
    }

    func range(of position: PagePosition) -> NSRange? {
        guard position.page > 0 else { return nil }
        let ranges = pages(position.chapter)
        return position.page <= ranges.count ? ranges[position.page - 1] : nil
    }

    func next(after p: PagePosition) -> PagePosition? {
        if p.page < pages(p.chapter).count { return PagePosition(chapter: p.chapter, page: p.page + 1) }
        return p.chapter + 1 < chapters.count ? PagePosition(chapter: p.chapter + 1, page: 0) : nil
    }

    func previous(before p: PagePosition) -> PagePosition? {
        if p.page > 0 { return PagePosition(chapter: p.chapter, page: p.page - 1) }
        guard p.chapter > 0 else { return nil }
        return PagePosition(chapter: p.chapter - 1, page: pages(p.chapter - 1).count)
    }

    /// The page holding `offset` (-1 = the title page).
    func pagePosition(chapter: Int, offset: Int) -> PagePosition {
        guard offset >= 0 else { return PagePosition(chapter: chapter, page: 0) }
        let ranges = pages(chapter)
        let page = ranges.firstIndex { NSLocationInRange(offset, $0) } ?? (ranges.isEmpty ? -1 : ranges.count - 1)
        return PagePosition(chapter: chapter, page: page + 1)
    }

    /// The first character on the current page, or -1 on a title page.
    var currentOffset: Int {
        range(of: position)?.location ?? -1
    }
}
