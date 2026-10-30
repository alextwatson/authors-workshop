import SwiftUI

/// Every chapter in the open project, in the writer's order, under its Part
/// dividers. Tapping one opens it full screen.
struct ChapterListView: View {
    let project: Project

    @EnvironmentObject private var store: ProjectStore
    @State private var sections: [ChapterSection] = []
    @State private var loaded = false
    @State private var error: String?
    @State private var open: Chapter?

    var body: some View {
        NavigationStack {
            List {
                if let error {
                    Text(error)
                        .font(.footnote)
                        .foregroundStyle(Theme.danger)
                        .listRowBackground(Theme.bg)
                } else if loaded && sections.isEmpty {
                    Text("No chapters yet. Add one in Author's Workshop on your Mac.")
                        .font(.footnote)
                        .foregroundStyle(Theme.textDim)
                        .listRowBackground(Theme.bg)
                }
                ForEach(sections) { section in
                    Section {
                        ForEach(section.chapters) { chapter in
                            Button { open = chapter } label: { row(chapter) }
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
                    } label: {
                        Image(systemName: "ellipsis.circle")
                    }
                }
            }
        }
        .task(id: project.url) { await load() }
        .fullScreenCover(item: $open, onDismiss: { Task { await load() } }) { chapter in
            ChapterEditorView(url: project.chapterURL(chapter), format: chapter.format, fallbackTitle: chapter.title)
        }
    }

    private func row(_ chapter: Chapter) -> some View {
        HStack(alignment: .firstTextBaseline) {
            Text(chapter.title)
                .font(Theme.serif(18))
                .foregroundStyle(Theme.text)
            Spacer()
            Text(chapter.wordCount == 1 ? "1 word" : "\(chapter.wordCount.formatted()) words")
                .font(.caption)
                .foregroundStyle(Theme.textFaint)
        }
        .padding(.vertical, 6)
        .contentShape(Rectangle())
    }

    private func load() async {
        let project = project
        do {
            sections = try await Task.detached { try project.chapterSections() }.value
            error = nil
        } catch {
            self.error = error.localizedDescription
        }
        loaded = true
    }
}
