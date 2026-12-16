import SwiftUI
import WorkshopCore

/// A writer's book settings. For now, GitHub: back up the phone's edits, and get
/// the latest version, which only fast-forwards and refuses while the phone has
/// edits GitHub doesn't (like Get latest on the Mac). When the phone and GitHub
/// have each moved on without the other, Combine both joins them.
struct ProjectSettingsView: View {
    let project: Project
    let onUpdated: () -> Void

    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL
    @State private var account = Keychain.read()
    @State private var login: MobileLogin?
    @State private var changes = 0
    @State private var needsCombine = false
    @State private var busy = false
    @State private var done: String?
    @State private var error: String?

    @State private var repo: String?
    private var inICloud: Bool {
        (try? project.url.resourceValues(forKeys: [.isUbiquitousItemKey]))?.isUbiquitousItem == true
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    Text("GitHub")
                        .font(.headline)
                        .foregroundStyle(Theme.text)
                    if inICloud {
                        note("Books in iCloud Drive can’t sync with GitHub on iPhone. To get the latest from GitHub, open the book with Open from GitHub instead.")
                    } else if repo == "" {
                        note("This book isn’t backed up to GitHub. Back it up from Project Settings on your Mac, then open it here with Open from GitHub.")
                    } else if let login {
                        GitHubCodePrompt(login: login)
                    } else if let repo {
                        github(repo)
                    }
                }
                .padding(24)
            }
            .background(Theme.bg.ignoresSafeArea())
            .navigationTitle("Settings")
            .navigationBarTitleDisplayMode(.inline)
            .toolbarBackground(Theme.bg, for: .navigationBar)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }
                }
            }
        }
        .tint(Theme.accent)
        .task {
            let dir = project.url
            repo = await Task.detached { Core.githubRepo(dir) }.value
            changes = await Task.detached { Core.localChanges(dir) }.value
            needsCombine = await Task.detached { Core.needsCombine(dir) }.value
        }
    }

    private func github(_ repo: String) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(repo)
                .font(Theme.serif(18))
                .foregroundStyle(Theme.text)
            if let account {
                let who = account.login.isEmpty || account.login == "x-access-token" ? "" : " as \(account.login)"
                note("Signed in to GitHub\(who).")
            } else {
                note("Not signed in to GitHub. A private book needs you to sign in first.")
                Button("Sign in to GitHub", action: signIn)
                    .buttonStyle(SecondaryButtonStyle())
                    .disabled(busy)
            }
            if changes > 0 {
                note(changes == 1 ? "1 file edited on this iPhone isn’t backed up yet." : "\(changes) files edited on this iPhone aren’t backed up yet.")
            }
            if needsCombine {
                note("This book changed both on this iPhone and on GitHub since it was last synced. Combine both keeps the work from each and backs up the result.")
                Button("Combine both") {
                    run("Combined with GitHub and backed up.") { try Core.combine($0, login: $1, token: $2) }
                }
                    .buttonStyle(PrimaryButtonStyle())
                    .disabled(busy)
            }
            Button("Back up to GitHub") { run("Backed up to GitHub.") { try Core.backUp($0, login: $1, token: $2); return "" } }
                .buttonStyle(PrimaryButtonStyle())
                .disabled(busy)
            Button("Get latest from GitHub") { run("You have the latest version.") { try Core.pull($0, login: $1, token: $2); return "" } }
                .buttonStyle(SecondaryButtonStyle())
                .disabled(busy)
            if busy && login == nil {
                ProgressView()
                    .frame(maxWidth: .infinity)
            }
            if let done {
                note(done)
            }
            if let error {
                Text(error)
                    .font(.footnote)
                    .foregroundStyle(Theme.danger)
            }
        }
    }

    private func note(_ text: String) -> some View {
        Text(text)
            .font(.footnote)
            .foregroundStyle(Theme.textDim)
            .fixedSize(horizontal: false, vertical: true)
    }

    /// Runs a GitHub action off the main thread, then refreshes the chapter list.
    /// The action may return a further note for the writer, or "".
    private func run(_ success: String, _ action: @escaping @Sendable (URL, String, String) throws -> String) {
        busy = true
        done = nil
        error = nil
        let dir = project.url
        let credentials = account
        Task {
            do {
                let extra = try await Task.detached {
                    try action(dir, credentials?.login ?? "", credentials?.token ?? "")
                }.value
                done = extra.isEmpty ? success : "\(success) \(extra)"
                onUpdated()
            } catch {
                self.error = error.localizedDescription
            }
            changes = await Task.detached { Core.localChanges(dir) }.value
            needsCombine = await Task.detached { Core.needsCombine(dir) }.value
            busy = false
        }
    }

    private func signIn() {
        busy = true
        error = nil
        Task {
            do {
                account = try await GitHubSignIn.run(openURL: openURL) { login = $0 }
            } catch {
                self.error = error.localizedDescription
            }
            login = nil
            busy = false
        }
    }
}
