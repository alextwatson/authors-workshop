import SwiftUI

/// The classic start screen from the Mac app (StartupScreen.tsx): New Project,
/// Open Project, Open from GitHub.
struct StartView: View {
    @EnvironmentObject private var store: ProjectStore

    private enum Mode { case start, naming, github }
    @State private var mode = Mode.start
    @State private var name = ""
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
        }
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
