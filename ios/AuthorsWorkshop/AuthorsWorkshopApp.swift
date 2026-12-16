import SwiftUI

@main
struct AuthorsWorkshopApp: App {
    @StateObject private var store = ProjectStore()

    var body: some Scene {
        WindowGroup {
            RootView()
                .environmentObject(store)
                .tint(Theme.accent)
        }
    }
}

/// The start screen until a project is open, then that project's chapters.
/// On launch it reopens the last project, like picking up a notebook. A beta
/// reader link (https://authorsworkshop.app/read#…) opens the shared book.
struct RootView: View {
    @EnvironmentObject private var store: ProjectStore
    @AppStorage(ReaderSettings.themeKey) private var readerTheme = ReaderTheme.dark

    var body: some View {
        ZStack {
            Theme.bg.ignoresSafeArea()
            if let project = store.project {
                ChapterListView(project: project)
                    .id(project.url) // a fresh list (and highlight store) per book
            } else if store.restored {
                StartView()
            }
            if store.openingShared {
                VStack(spacing: 12) {
                    ProgressView()
                    Text("Opening the shared book…")
                        .font(.footnote)
                        .foregroundStyle(Theme.textDim)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(Theme.bg.opacity(0.92).ignoresSafeArea())
            }
        }
        // Dark, like the Mac, except a shared book read on paper.
        .preferredColorScheme(store.project?.isReader == true ? ReaderPalette.of(readerTheme).scheme : .dark)
        .task { await store.restore() }
        .onOpenURL { url in
            guard url.host() == "authorsworkshop.app", url.path().hasPrefix("/read") else { return }
            Task { await store.openShared(url.absoluteString) }
        }
        .alert("Couldn’t open the shared book", isPresented: Binding(
            get: { store.sharedError != nil },
            set: { if !$0 { store.sharedError = nil } }
        )) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(store.sharedError ?? "")
        }
    }
}
