import SwiftUI

/// Where to open a shared book: a chapter (index into the book) and a
/// character offset into it (-1 for its title page).
struct ReaderStart: Identifiable {
    let chapter: Int
    let offset: Int
    var id: String { "\(chapter):\(offset)" }
}

/// A shared book, read like an e-reader: in Pages mode the book flows page by
/// page across chapters (tap or swipe the edges to turn, tap the middle for the
/// controls); in Scroll mode one chapter scrolls at a time. A long press
/// highlights a passage, with a note if the reader wants. Remembers where the
/// reader is, and marks chapters read as they're reached.
struct BookReaderView: View {
    let project: Project
    @ObservedObject var highlights: HighlightStore

    @Environment(\.dismiss) private var dismiss
    @AppStorage(ReaderSettings.sizeKey) private var textSize = ReaderSettings.defaultSize
    @AppStorage(ReaderSettings.themeKey) private var theme = ReaderTheme.dark
    @AppStorage(ReaderSettings.layoutKey) private var layout = ReaderLayout.pages
    @StateObject private var model: BookModel
    @State private var showControls = false
    @State private var showSettings = false
    @State private var selected: Highlight?
    @State private var noteFor: Highlight?
    @State private var noteDraft = ""

    init(project: Project, chapters: [BookChapter], start: ReaderStart, highlights: HighlightStore) {
        self.project = project
        self.highlights = highlights
        let defaults = UserDefaults.standard
        let size = defaults.object(forKey: ReaderSettings.sizeKey) as? Double ?? ReaderSettings.defaultSize
        let theme = ReaderTheme(rawValue: defaults.string(forKey: ReaderSettings.themeKey) ?? "") ?? .dark
        _model = StateObject(wrappedValue: BookModel(
            chapters: chapters, chapter: start.chapter, offset: start.offset,
            textSize: size, palette: .of(theme)
        ))
    }

    private var palette: ReaderPalette { .of(theme) }
    private var chapter: BookChapter { model.chapters[model.position.chapter] }

    var body: some View {
        ZStack(alignment: .top) {
            Color(palette.bg).ignoresSafeArea()
            switch layout {
            case .pages:
                GeometryReader { geo in
                    PagedReaderView(model: model) { position in page(position) }
                        .onAppear { model.setPageSize(geo.size) }
                        .onChange(of: geo.size) { _, size in model.setPageSize(size) }
                }
                if showControls { controls }
            case .scroll:
                scrollChapter
                controls
            }
        }
        .preferredColorScheme(palette.scheme)
        .statusBarHidden(layout == .pages && !showControls)
        .sheet(isPresented: $showSettings) {
            ReaderSettingsView()
                .presentationDetents([.height(330)])
        }
        .confirmationDialog(selected?.quote ?? "", isPresented: Binding(
            get: { selected != nil }, set: { if !$0 { selected = nil } }
        ), titleVisibility: .visible, presenting: selected) { h in
            Button(h.note.isEmpty ? "Add Note" : "Edit Note") { editNote(h) }
            Button("Remove Highlight", role: .destructive) { highlights.remove(h.id) }
        } message: { h in
            if !h.note.isEmpty { Text(h.note) }
        }
        .alert("Note", isPresented: Binding(
            get: { noteFor != nil }, set: { if !$0 { noteFor = nil } }
        ), presenting: noteFor) { h in
            TextField("Your note", text: $noteDraft, axis: .vertical)
            Button("Save") { highlights.setNote(noteDraft.trimmingCharacters(in: .whitespacesAndNewlines), for: h.id) }
            Button("Cancel", role: .cancel) {}
        } message: { h in
            Text("“\(h.quote.prefix(120))”")
        }
        .onChange(of: textSize) { configure() }
        .onChange(of: theme) { configure() }
        .onChange(of: model.position) { _, position in reached(position) }
        .onAppear { reached(model.position) }
    }

    // MARK: Pages

    @ViewBuilder
    private func page(_ position: PagePosition) -> some View {
        let insets = BookModel.pageInsets
        let book = model.chapters[position.chapter]
        GeometryReader { geo in
            ZStack(alignment: .topLeading) {
                // Taps in the margins (and on title pages) turn pages too.
                Color(palette.bg)
                    .contentShape(Rectangle())
                    .onTapGesture { location in tap(location.x / max(geo.size.width, 1)) }
                if position.page == 0 {
                    titlePage(book)
                        .frame(width: geo.size.width, height: geo.size.height)
                        .allowsHitTesting(false)
                } else if let range = model.range(of: position) {
                    prose(position.chapter, range: range, key: "\(position.page)")
                        .frame(width: geo.size.width - insets.left - insets.right,
                               height: geo.size.height - insets.top - insets.bottom + 2, alignment: .topLeading)
                        .offset(x: insets.left, y: insets.top)
                    Text("\(position.page) of \(model.pages(position.chapter).count)")
                        .font(.caption2.monospacedDigit())
                        .foregroundStyle(Color(palette.faint))
                        .frame(width: geo.size.width)
                        .offset(y: geo.size.height - insets.bottom + 18)
                        .allowsHitTesting(false)
                }
            }
        }
    }

    private func titlePage(_ book: BookChapter) -> some View {
        VStack(spacing: 14) {
            if let part = book.part {
                Text(part.uppercased())
                    .font(.footnote.weight(.medium))
                    .tracking(2)
                    .foregroundStyle(Color(palette.accent))
            }
            Text(book.title)
                .font(Theme.serif(model.textSize * 1.6, relativeTo: .largeTitle))
                .foregroundStyle(Color(palette.text))
                .multilineTextAlignment(.center)
        }
        .padding(.horizontal, 36)
    }

    private func tap(_ x: CGFloat) {
        tapped(x < 0.3 ? .left : x > 0.7 ? .right : .center)
    }

    private func tapped(_ zone: TapZone) {
        switch zone {
        case .center:
            withAnimation(.easeOut(duration: 0.15)) { showControls.toggle() }
        case .left:
            if let p = model.previous(before: model.position) { model.position = p }
        case .right:
            if let p = model.next(after: model.position) { model.position = p }
        }
    }

    // MARK: Scroll

    private var scrollChapter: some View {
        let index = model.position.chapter
        return ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                if index > 0 {
                    chapterButton("Previous chapter", to: index - 1)
                        .padding(.bottom, 28)
                }
                if let part = chapter.part {
                    Text(part.uppercased())
                        .font(.footnote.weight(.medium))
                        .tracking(2)
                        .foregroundStyle(Color(palette.accent))
                        .padding(.bottom, 8)
                }
                Text(chapter.title)
                    .font(Theme.serif(model.textSize * 1.5, relativeTo: .title))
                    .foregroundStyle(Color(palette.text))
                    .padding(.bottom, 20)
                prose(index, range: NSRange(location: 0, length: (chapter.text as NSString).length), key: "scroll")
                if index + 1 < model.chapters.count {
                    chapterButton("Next chapter", to: index + 1)
                        .padding(.top, 36)
                }
            }
            .padding(.horizontal, 28)
            .padding(.top, 72)
            .padding(.bottom, 56)
        }
        .id(index) // start each chapter at its top
    }

    private func chapterButton(_ title: String, to index: Int) -> some View {
        Button {
            model.position = PagePosition(chapter: index, page: 0)
        } label: {
            Text(title)
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(Color(palette.accent))
                .frame(maxWidth: .infinity)
                .padding(.vertical, 12)
                .overlay(RoundedRectangle(cornerRadius: 8).stroke(Color(palette.border)))
        }
    }

    // MARK: Shared

    private func prose(_ index: Int, range: NSRange, key: String) -> some View {
        let book = model.chapters[index]
        let text = book.text as NSString
        let marks = highlights.inChapter(book.id).compactMap { h in h.locate(in: text).map { (id: h.id, range: $0) } }
        return ReaderTextView(
            text: model.attributedText(index).attributedSubstring(from: range),
            base: range.location,
            highlights: marks,
            highlightColor: palette.highlight,
            styleKey: "\(model.layoutVersion)-\(theme.rawValue)-\(index)-\(key)",
            onTap: { zone in if layout == .pages { tapped(zone) } },
            onHighlight: { range, withNote in
                let h = highlights.add(chapter: book.id, range: range, in: text)
                if withNote { editNote(h) }
            },
            onSelectHighlight: { id in selected = highlights.all.first { $0.id == id } }
        )
    }

    private var controls: some View {
        HStack {
            Button("Done") { dismiss() }
                .font(.body.weight(.semibold))
            Spacer()
            Text(chapter.title)
                .font(.subheadline)
                .foregroundStyle(Color(palette.dim))
                .lineLimit(1)
            Spacer()
            Button { showSettings = true } label: {
                Text("Aa").font(.body.weight(.semibold))
            }
        }
        .tint(Color(palette.accent))
        .padding(.horizontal, 20)
        .padding(.vertical, 12)
        .background(Color(palette.bg).opacity(0.97).ignoresSafeArea(edges: .top))
        .overlay(alignment: .bottom) { Rectangle().fill(Color(palette.border)).frame(height: 0.5) }
    }

    private func editNote(_ h: Highlight) {
        noteDraft = h.note
        noteFor = h
    }

    private func configure() {
        model.configure(textSize: textSize, palette: palette)
    }

    /// Records the reader's place and marks the chapter as read.
    private func reached(_ position: PagePosition) {
        let book = model.chapters[position.chapter]
        ReadMarkers.markRead(book.chapter, in: project)
        ReadMarkers.save(.init(chapter: book.id, offset: layout == .pages ? model.currentOffset : -1), in: project)
    }
}
