import SwiftUI

/// One chapter, full screen: its title and prose, nothing else. Saves itself
/// shortly after each pause in typing (like DocEditor.tsx's auto-save), when
/// closed, and when the app goes to the background.
struct ChapterEditorView: View {
    let url: URL
    let format: String
    let fallbackTitle: String

    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var scenePhase
    @State private var title = ""
    @State private var text = ""
    @State private var loaded = false
    @State private var saved = ""
    @State private var status: Status = .idle
    @State private var pendingSave: Task<Void, Never>?
    @State private var lastWrite: Task<Void, Never>?

    private enum Status { case idle, saving, saved, failed }

    /// Matches AUTOSAVE_DELAY_MS in DocEditor.tsx.
    private static let autosaveDelay: Duration = .milliseconds(800)

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Text(statusText)
                    .font(.caption)
                    .foregroundStyle(status == .failed ? Theme.danger : Theme.textFaint)
                Spacer()
                Button("Done") {
                    save()
                    dismiss()
                }
                .font(.body.weight(.semibold))
            }
            .padding(.horizontal, 24)
            .padding(.vertical, 10)

            if loaded {
                TextField("", text: $title, prompt: Text(fallbackTitle).foregroundStyle(Theme.textFaint), axis: .vertical)
                    .font(Theme.serif(28, relativeTo: .title))
                    .foregroundStyle(Theme.text)
                    .padding(.horizontal, 24)
                    .padding(.top, 12)
                    .padding(.bottom, 4)
                TextEditor(text: $text)
                    .font(Theme.serif(19))
                    .foregroundStyle(Theme.text)
                    .lineSpacing(7)
                    .scrollContentBackground(.hidden)
                    .padding(.horizontal, 19) // TextEditor insets its text ~5pt, so this lines up with the title
            } else {
                Spacer()
            }
        }
        .background(Theme.bg.ignoresSafeArea())
        .statusBarHidden()
        .task { await load() }
        .onChange(of: title) { scheduleSave() }
        .onChange(of: text) { scheduleSave() }
        .onChange(of: scenePhase) { _, phase in
            if phase != .active { save() }
        }
        .onDisappear { save() }
    }

    private var statusText: String {
        switch status {
        case .idle: ""
        case .saving: "Saving…"
        case .saved: "Saved"
        case .failed: "Could not save"
        }
    }

    private var content: String {
        Core.serializeDoc(title: title, body: text, format: format)
    }

    private func load() async {
        let url = url, format = format
        do {
            let file = try await Task.detached { try FileAccess.read(url) }.value
            let doc = Core.splitDoc(file, format: format)
            title = doc.title
            text = doc.body
            saved = content
            loaded = true
        } catch {
            status = .failed
        }
    }

    private func scheduleSave() {
        guard loaded, content != saved else { return }
        pendingSave?.cancel()
        pendingSave = Task {
            try? await Task.sleep(for: Self.autosaveDelay)
            if !Task.isCancelled { save() }
        }
    }

    private func save() {
        pendingSave?.cancel()
        pendingSave = nil
        guard loaded else { return }
        let content = content
        guard content != saved else { return }
        saved = content
        status = .saving
        let url = url
        // Each write waits for the one before, so an older save can never land
        // on top of a newer one.
        let previous = lastWrite
        lastWrite = Task {
            await previous?.value
            do {
                try await Task.detached { try FileAccess.write(content, to: url) }.value
                if saved == content { status = .saved }
            } catch {
                saved = "" // try again on the next change
                status = .failed
            }
        }
    }
}
