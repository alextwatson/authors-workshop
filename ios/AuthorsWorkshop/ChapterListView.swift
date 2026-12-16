import SwiftUI

/// Every chapter in the open project, in the writer's order, under its Part
/// dividers. Tapping one opens it full screen. A shared book (a beta reader's
/// copy) fetches the author's latest on opening, on returning to the app, and
/// on pull-to-refresh, marks chapters that are new or changed, wears the
/// reader's chosen theme, and opens chapters in the book reader.
struct ChapterListView: View {
    let project: Project

    @EnvironmentObject private var store: ProjectStore
    @Environment(\.scenePhase) private var scenePhase
    @AppStorage(ReaderSettings.themeKey) private var theme = ReaderTheme.dark
    @StateObject private var highlights: HighlightStore
    @State private var sections: [ChapterSection] = []
    @State private var book: [BookChapter] = []
    @State private var loaded = false
    @State private var error: String?
    @State private var updateError: String?
    @State private var open: Chapter?
    @State private var reading: ReaderStart?
    @State private var showSettings = false
    @State private var showProjectSettings = false
    @State private var showNotes = false
    @State private var openAfterNotes: ReaderStart?
    @State private var confirmingRemove = false

    init(project: Project) {
        self.project = project
        _highlights = StateObject(wrappedValue: HighlightStore(project: project))
    }

    /// A shared book wears the reader's theme; the writer's own books stay dark.
    private var palette: ReaderPalette { .of(project.isReader ? theme : .dark) }

    var body: some View {
        NavigationStack {
            List {
                if let error {
                    note(error, color: Color(palette.accent))
                } else if loaded && sections.isEmpty {
                    note(project.isReader
                         ? "The author hasn’t shared any chapters yet."
                         : "No chapters yet. Add one in Author's Workshop on your Mac.")
                }
                if let updateError {
                    note(updateError, color: Color(palette.accent))
                }
                if project.isReader, let resume { continueRow(resume) }
                ForEach(sections) { section in
                    Section {
                        ForEach(section.chapters) { chapter in
                            Button { openChapter(chapter) } label: { row(chapter) }
                                .listRowBackground(Color(palette.bg))
                                .listRowSeparatorTint(Color(palette.border))
                        }
                    } header: {
                        if let label = section.label {
                            Text(label)
                                .font(Theme.serif(15, relativeTo: .subheadline))
                                .foregroundStyle(Color(palette.dim))
                                .textCase(nil)
                        }
                    }
                }
            }
            .listStyle(.plain)
            .scrollContentBackground(.hidden)
            .background(Color(palette.bg))
            .refreshable { await load() }
            .navigationTitle(project.name)
            .toolbarBackground(Color(palette.bg), for: .navigationBar)
            .toolbar {
                if project.isReader {
                    ToolbarItem(placement: .topBarTrailing) {
                        Button { showSettings = true } label: { Text("Aa").font(.body.weight(.semibold)) }
                    }
                } else {
                    ToolbarItem(placement: .topBarTrailing) {
                        Button { showProjectSettings = true } label: { Image(systemName: "gearshape") }
                            .accessibilityLabel("Settings")
                    }
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Menu {
                        if project.isReader {
                            Button("Highlights & Notes", systemImage: "highlighter") { showNotes = true }
                        }
                        Button("Close Project", systemImage: "xmark") { store.close() }
                        if project.isReader {
                            Button("Remove from This iPhone", systemImage: "trash", role: .destructive) {
                                confirmingRemove = true
                            }
                        }
                    } label: {
                        Image(systemName: "ellipsis.circle")
                    }
                }
            }
            .confirmationDialog("Remove “\(project.name)” from this iPhone?", isPresented: $confirmingRemove, titleVisibility: .visible) {
                Button("Remove", role: .destructive) { store.removeShared() }
            } message: {
                Text("You can open it again from the author’s link. Your highlights and notes are kept.")
            }
            .sheet(isPresented: $showSettings) {
                ReaderSettingsView()
                    .presentationDetents([.height(330)])
            }
            .sheet(isPresented: $showProjectSettings) {
                ProjectSettingsView(project: project) { Task { await load() } }
            }
            // Open a note's passage only once its sheet has gone, since the
            // reader can't be presented over a sheet that's still closing.
            .sheet(isPresented: $showNotes, onDismiss: {
                reading = openAfterNotes
                openAfterNotes = nil
            }) {
                NotesView(chapters: book, highlights: highlights, palette: palette) { start in
                    openAfterNotes = start
                }
            }
        }
        .tint(Color(palette.accent))
        .task(id: project.url) { await load() }
        .onChange(of: scenePhase) { _, phase in
            if phase == .active, project.isReader, reading == nil { Task { await load() } }
        }
        .fullScreenCover(item: $open, onDismiss: { Task { await load() } }) { chapter in
            ChapterEditorView(url: project.chapterURL(chapter), format: chapter.format, fallbackTitle: chapter.title)
        }
        .fullScreenCover(item: $reading, onDismiss: { Task { await load() } }) { start in
            BookReaderView(project: project, chapters: book, start: start, highlights: highlights)
        }
    }

    /// Where the reader left off, if that chapter is still in the book.
    private var resume: (start: ReaderStart, title: String)? {
        guard let saved = ReadMarkers.position(in: project),
              let index = book.firstIndex(where: { $0.id == saved.chapter }) else { return nil }
        return (ReaderStart(chapter: index, offset: saved.offset), book[index].title)
    }

    private func continueRow(_ resume: (start: ReaderStart, title: String)) -> some View {
        Button { reading = resume.start } label: {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Continue reading")
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(Color(palette.accent))
                    Text(resume.title)
                        .font(Theme.serif(16))
                        .foregroundStyle(Color(palette.dim))
                }
                Spacer()
                Image(systemName: "chevron.right")
                    .font(.footnote)
                    .foregroundStyle(Color(palette.faint))
            }
            .padding(.vertical, 6)
            .contentShape(Rectangle())
        }
        .listRowBackground(Color(palette.raised))
        .listRowSeparator(.hidden)
    }

    private func openChapter(_ chapter: Chapter) {
        guard project.isReader else {
            open = chapter
            return
        }
        if let index = book.firstIndex(where: { $0.id == chapter.id }) {
            reading = ReaderStart(chapter: index, offset: -1)
        }
    }

    private func note(_ text: String, color: Color? = nil) -> some View {
        Text(text)
            .font(.footnote)
            .foregroundStyle(color ?? Color(palette.dim))
            .listRowBackground(Color(palette.bg))
    }

    private func row(_ chapter: Chapter) -> some View {
        HStack(alignment: .firstTextBaseline) {
            Text(chapter.title)
                .font(Theme.serif(18))
                .foregroundStyle(Color(palette.text))
            Spacer()
            if project.isReader, let badge = badge(chapter) {
                Text(badge)
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(Color(palette.accent))
            }
            Text(chapter.wordCount == 1 ? "1 word" : "\(chapter.wordCount.formatted()) words")
                .font(.caption)
                .foregroundStyle(Color(palette.faint))
        }
        .padding(.vertical, 6)
        .contentShape(Rectangle())
    }

    private func badge(_ chapter: Chapter) -> String? {
        switch ReadMarkers.status(of: chapter, in: project) {
        case .new: "New"
        case .updated: "Updated"
        case .read: nil
        }
    }

    private func load() async {
        let project = project
        if project.isReader {
            // Offline or no longer shared: say so, but keep showing what's here.
            do {
                try await Task.detached { try Core.readerUpdate(project.url) }.value
                updateError = nil
            } catch {
                updateError = error.localizedDescription
            }
        }
        do {
            let sections = try await Task.detached { try project.chapterSections() }.value
            if project.isReader {
                book = await Task.detached { BookChapter.load(project, sections: sections) }.value
            }
            self.sections = sections
            error = nil
        } catch {
            self.error = error.localizedDescription
        }
        loaded = true
    }
}
