import SwiftUI

/// One chapter of a shared book, full screen and read-only: the beta reader's
/// counterpart to ChapterEditorView, set the same way.
struct ChapterReaderView: View {
    let url: URL
    let format: String
    let fallbackTitle: String

    @Environment(\.dismiss) private var dismiss
    @State private var title = ""
    @State private var prose = AttributedString()
    @State private var error: String?

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Spacer()
                Button("Done") { dismiss() }
                    .font(.body.weight(.semibold))
            }
            .padding(.horizontal, 24)
            .padding(.vertical, 10)

            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    Text(title.isEmpty ? fallbackTitle : title)
                        .font(Theme.serif(28, relativeTo: .title))
                        .foregroundStyle(Theme.text)
                        .padding(.top, 12)
                        .padding(.bottom, 16)
                    if let error {
                        Text(error)
                            .font(.footnote)
                            .foregroundStyle(Theme.danger)
                    }
                    Text(prose)
                        .font(Theme.serif(19))
                        .foregroundStyle(Theme.text)
                        .lineSpacing(7)
                        .textSelection(.enabled)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 24)
                .padding(.bottom, 48)
            }
        }
        .background(Theme.bg.ignoresSafeArea())
        .statusBarHidden()
        .task { await load() }
    }

    private func load() async {
        let url = url
        do {
            let file = try await Task.detached { try FileAccess.read(url) }.value
            let doc = Core.splitDoc(file, format: format)
            title = doc.title
            // Markdown chapters keep their *emphasis*; everything else shows as written.
            let options = AttributedString.MarkdownParsingOptions(interpretedSyntax: .inlineOnlyPreservingWhitespace)
            prose = format == "md"
                ? (try? AttributedString(markdown: doc.body, options: options)) ?? AttributedString(doc.body)
                : AttributedString(doc.body)
        } catch {
            self.error = "Couldn’t open this chapter."
        }
    }
}
