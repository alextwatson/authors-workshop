import SwiftUI

/// The classic start screen from the Mac app (StartupScreen.tsx): New Project,
/// Open Project, Open from GitHub, plus Open a Shared Book for beta readers and
/// the books already shared with this phone.
struct StartView: View {
    @EnvironmentObject private var store: ProjectStore

    private enum Mode { case start, naming, github, shared }
    @State private var mode = Mode.start
    @State private var name = ""
    @State private var link = ""
    @State private var sharedBooks: [Project] = []
    @State private var picking = false
    @State private var busy = false
    @State private var error: String?
    @FocusState private var nameFocused: Bool

    var body: some View {
        VStack(spacing: 8) {
            Spacer()
            Text("Author's Workshop")
                .font(Theme.serif(34, relativeTo: .largeTitle))
                .foregroundStyle(Theme.text)
            Text("Write, outline, and build your story world.")
                .font(.subheadline)
                .foregroundStyle(Theme.textDim)
                .padding(.bottom, 36)

            switch mode {
            case .start: actions
            case .naming: naming
            case .shared: sharedForm
            case .github:
                GitHubCloneView(onCancel: { mode = .start }, onCloned: openFolder)
            }

            if let error {
                Text(error)
                    .font(.footnote)
                    .foregroundStyle(Theme.danger)
                    .multilineTextAlignment(.center)
                    .padding(.top, 20)
            }
            Spacer()
            Spacer()
        }
        .padding(.horizontal, 28)
        .disabled(busy)
        .fileImporter(isPresented: $picking, allowedContentTypes: [.folder]) { result in
            switch result {
            case .success(let url): openFolder(url)
            case .failure(let err): error = err.localizedDescription
            }
        }
        .task { sharedBooks = await Task.detached { ProjectStore.sharedBooks() }.value }
    }

    private var actions: some View {
        VStack(spacing: 12) {
            Button("New Project") {
                error = nil
                mode = .naming
                nameFocused = true
            }
            .buttonStyle(PrimaryButtonStyle())
            Button("Open Project") {
                error = nil
                picking = true
            }
            .buttonStyle(SecondaryButtonStyle())
            Button("Open from GitHub") {
                error = nil
                mode = .github
            }
            .buttonStyle(SecondaryButtonStyle())
            Button("Open a Shared Book") {
                error = nil
                mode = .shared
            }
            .buttonStyle(SecondaryButtonStyle())

            if !sharedBooks.isEmpty {
                Text("Shared with you")
                    .font(.footnote)
                    .foregroundStyle(Theme.textDim)
                    .padding(.top, 20)
                ForEach(sharedBooks, id: \.url) { book in
                    Button(book.name) { openFolder(book.url) }
                        .font(Theme.serif(18))
                        .foregroundStyle(Theme.text)
                }
            }
        }
    }

    private var sharedForm: some View {
        VStack(spacing: 12) {
            Text("Copy the link the author sent you, then tap Paste.")
                .font(.footnote)
                .foregroundStyle(Theme.textDim)
            // The system Paste button reads the clipboard without iOS asking
            // the reader for permission first.
            PasteButton(payloadType: String.self) { strings in
                Task { @MainActor in
                    link = strings.first ?? ""
                    openLink()
                }
            }
            .buttonBorderShape(.roundedRectangle(radius: 8))
            .tint(Theme.accent)
            .labelStyle(.titleAndIcon)
            TextField("", text: $link, prompt: Text("https://authorsworkshop.app/read#…").foregroundStyle(Theme.textFaint))
                .keyboardType(.URL)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .submitLabel(.go)
                .onSubmit(openLink)
                .fieldStyle()
            Button("Open", action: openLink)
                .buttonStyle(PrimaryButtonStyle())
                .disabled(link.trimmingCharacters(in: .whitespaces).isEmpty)
            Button("Cancel") { mode = .start }
                .buttonStyle(SecondaryButtonStyle())
        }
    }

    private func openLink() {
        let link = link.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !link.isEmpty else { return }
        Task { await store.openShared(link) }
    }

    private var naming: some View {
        VStack(spacing: 12) {
            TextField("", text: $name, prompt: Text("Project name, e.g. My Novel").foregroundStyle(Theme.textFaint))
                .focused($nameFocused)
                .submitLabel(.done)
                .onSubmit(create)
                .fieldStyle()
            Button("Create", action: create)
                .buttonStyle(PrimaryButtonStyle())
                .disabled(name.trimmingCharacters(in: .whitespaces).isEmpty)
            Button("Cancel") { mode = .start }
                .buttonStyle(SecondaryButtonStyle())
        }
    }

    private func create() {
        let trimmed = name.trimmingCharacters(in: .whitespaces)
        guard !trimmed.isEmpty else { return }
        busy = true
        error = nil
        Task {
            do {
                let dir = try await Task.detached {
                    try Project.create(named: trimmed, in: ProjectStore.newProjectsFolder())
                }.value
                try await store.open(dir)
            } catch {
                self.error = error.localizedDescription
            }
            busy = false
        }
    }

    private func openFolder(_ url: URL) {
        busy = true
        error = nil
        Task {
            do {
                try await store.open(url)
            } catch {
                self.error = error.localizedDescription
            }
            busy = false
        }
    }
}
