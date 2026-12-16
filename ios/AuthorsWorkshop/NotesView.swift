import SwiftUI

/// Every highlight in a shared book, in reading order, with its note. Tapping
/// one opens the book at that passage; a passage the author has since changed
/// is kept, but says so.
struct NotesView: View {
    let chapters: [BookChapter]
    @ObservedObject var highlights: HighlightStore
    let palette: ReaderPalette
    let onOpen: (ReaderStart) -> Void

    @Environment(\.dismiss) private var dismiss

    private struct Row: Identifiable {
        let highlight: Highlight
        let chapter: Int
        let at: NSRange?
        var id: UUID { highlight.id }
    }

    private var groups: [(chapter: BookChapter, rows: [Row])] {
        chapters.enumerated().compactMap { index, chapter in
            let text = chapter.text as NSString
            let rows = highlights.inChapter(chapter.id)
                .map { Row(highlight: $0, chapter: index, at: $0.locate(in: text)) }
                .sorted { ($0.at?.location ?? .max) < ($1.at?.location ?? .max) }
            return rows.isEmpty ? nil : (chapter, rows)
        }
    }

    var body: some View {
        NavigationStack {
            List {
                if groups.isEmpty {
                    Text("Press and hold on a passage while reading to highlight it or add a note.")
                        .font(.footnote)
                        .foregroundStyle(Color(palette.dim))
                        .listRowBackground(Color(palette.bg))
                }
                ForEach(groups, id: \.chapter.id) { group in
                    Section {
                        ForEach(group.rows) { row in
                            Button {
                                guard let at = row.at else { return }
                                dismiss()
                                onOpen(ReaderStart(chapter: row.chapter, offset: at.location))
                            } label: { rowLabel(row) }
                                .listRowBackground(Color(palette.bg))
                                .listRowSeparatorTint(Color(palette.border))
                        }
                        .onDelete { offsets in
                            for i in offsets { highlights.remove(group.rows[i].id) }
                        }
                    } header: {
                        Text(group.chapter.title)
                            .font(Theme.serif(15, relativeTo: .subheadline))
                            .foregroundStyle(Color(palette.dim))
                            .textCase(nil)
                    }
                }
            }
            .listStyle(.plain)
            .scrollContentBackground(.hidden)
            .background(Color(palette.bg))
            .navigationTitle("Highlights & Notes")
            .navigationBarTitleDisplayMode(.inline)
            .toolbarBackground(Color(palette.bg), for: .navigationBar)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }
                }
            }
        }
        .tint(Color(palette.accent))
        .preferredColorScheme(palette.scheme)
    }

    private func rowLabel(_ row: Row) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(row.highlight.quote)
                .font(Theme.serif(17))
                .foregroundStyle(Color(palette.text))
                .lineLimit(4)
                .padding(.horizontal, 4)
                .background(Color(palette.highlight))
            if !row.highlight.note.isEmpty {
                Text(row.highlight.note)
                    .font(.subheadline)
                    .foregroundStyle(Color(palette.dim))
            }
            if row.at == nil {
                Text("The author has changed this passage since you highlighted it.")
                    .font(.caption)
                    .foregroundStyle(Color(palette.faint))
            }
        }
        .padding(.vertical, 6)
        .frame(maxWidth: .infinity, alignment: .leading)
        .contentShape(Rectangle())
    }
}
