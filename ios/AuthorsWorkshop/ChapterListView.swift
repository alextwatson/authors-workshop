import SwiftUI

/// Every chapter in the open project, in the writer's order, under its Part
/// dividers. Tapping one opens it full screen. A shared book (a beta reader's
/// copy) fetches the author's latest on opening, on returning to the app, and
/// on pull-to-refresh, marks chapters that are new or changed, and opens them
/// read-only.
struct ChapterListView: View {
    let project: Project

    @EnvironmentObject private var store: ProjectStore
    @Environment(\.scenePhase) private var scenePhase
    @State private var sections: [ChapterSection] = []
    @State private var loaded = false
    @State private var error: String?
    @State private var updateError: String?
    @State private var open: Chapter?
    @State private var confirmingRemove = false

    var body: some View {
        NavigationStack {
            List {
                if let error {
                    note(error, color: Theme.danger)
                } else if loaded && sections.isEmpty {
                    note(project.isReader
                         ? "The author hasn’t shared any chapters yet."
                         : "No chapters yet. Add one in Author's Workshop on your Mac.")
                }
                if let updateError {
                    note(updateError, color: Theme.danger)
                }
                ForEach(sections) { section in
                    Section {
                        ForEach(section.chapters) { chapter in
                            Button {
                                if project.isReader { ReadMarkers.markRead(chapter, in: project) }
                                open = chapter
                            } label: { row(chapter) }
                                .listRowBackground(Theme.bg)
                                .listRowSeparatorTint(Theme.border)
                        }
                    } header: {
                        if let label = section.label {
                            Text(label)
                                .font(Theme.serif(15, relativeTo: .subheadline))
                                .foregroundStyle(Theme.textDim)
                                .textCase(nil)
                        }
                    }
                }
            }
            .listStyle(.plain)
            .scrollContentBackground(.hidden)
            .background(Theme.bg)
            .refreshable { await load() }
            .navigationTitle(project.name)
            .toolbarBackground(Theme.bg, for: .navigationBar)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Menu {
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
                Text("You can open it again from the author’s link.")
            }
        }
        .task(id: project.url) { await load() }
        .onChange(of: scenePhase) { _, phase in
            if phase == .active, project.isReader { Task { await load() } }
        }
        .fullScreenCover(item: $open, onDismiss: { Task { await load() } }) { chapter in
            if project.isReader {
                ChapterReaderView(url: project.chapterURL(chapter), format: chapter.format, fallbackTitle: chapter.title)
            } else {
                ChapterEditorView(url: project.chapterURL(chapter), format: chapter.format, fallbackTitle: chapter.title)
            }
        }
    }

    private func note(_ text: String, color: Color = Theme.textDim) -> some View {
        Text(text)
            .font(.footnote)
            .foregroundStyle(color)
            .listRowBackground(Theme.bg)
    }

    private func row(_ chapter: Chapter) -> some View {
        HStack(alignment: .firstTextBaseline) {
            Text(chapter.title)
                .font(Theme.serif(18))
                .foregroundStyle(Theme.text)
            Spacer()
            if project.isReader, let badge = badge(chapter) {
                Text(badge)
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(Theme.accent)
            }
            Text(chapter.wordCount == 1 ? "1 word" : "\(chapter.wordCount.formatted()) words")
                .font(.caption)
                .foregroundStyle(Theme.textFaint)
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
            sections = try await Task.detached { try project.chapterSections() }.value
            error = nil
        } catch {
            self.error = error.localizedDescription
        }
        loaded = true
    }
}
