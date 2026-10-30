import SwiftUI

@main
struct AuthorsWorkshopApp: App {
    @StateObject private var store = ProjectStore()

    var body: some Scene {
        WindowGroup {
            RootView()
                .environmentObject(store)
                .preferredColorScheme(.dark)
                .tint(Theme.accent)
        }
    }
}

/// The start screen until a project is open, then that project's chapters.
/// On launch it reopens the last project, like picking up a notebook.
struct RootView: View {
    @EnvironmentObject private var store: ProjectStore

    var body: some View {
        ZStack {
            Theme.bg.ignoresSafeArea()
            if let project = store.project {
                ChapterListView(project: project)
            } else if store.restored {
                StartView()
            }
        }
        .task { await store.restore() }
    }
}
