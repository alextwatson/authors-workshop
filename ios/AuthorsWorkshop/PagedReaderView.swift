import SwiftUI
import UIKit

/// Pages mode: the whole book as pages, turned by swiping or by tapping the
/// edges, with each chapter opening on a title page of its own. Built on
/// UIPageViewController; `model.position` is the page showing.
struct PagedReaderView<Page: View>: UIViewControllerRepresentable {
    @ObservedObject var model: BookModel
    let page: (PagePosition) -> Page

    func makeUIViewController(context: Context) -> UIPageViewController {
        let controller = UIPageViewController(transitionStyle: .scroll, navigationOrientation: .horizontal)
        controller.dataSource = context.coordinator
        controller.delegate = context.coordinator
        controller.view.backgroundColor = .clear
        return controller
    }

    func updateUIViewController(_ controller: UIPageViewController, context: Context) {
        let coordinator = context.coordinator
        coordinator.parent = self
        let current = controller.viewControllers?.first as? PageHost
        let showing = current?.position
        guard showing != model.position || coordinator.layoutVersion != model.layoutVersion else {
            // Same page: redraw it in place (say, for a new highlight).
            if let current { current.rootView = AnyView(page(current.position)) }
            return
        }
        let direction: UIPageViewController.NavigationDirection = (showing ?? model.position) <= model.position ? .forward : .reverse
        // Animate a turn to a neighboring page (an edge tap); jump otherwise.
        let neighbor = showing.map { model.next(after: $0) == model.position || model.previous(before: $0) == model.position } ?? false
        let animate = neighbor && coordinator.layoutVersion == model.layoutVersion
        coordinator.layoutVersion = model.layoutVersion
        controller.setViewControllers([coordinator.host(model.position)], direction: direction, animated: animate)
    }

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    final class PageHost: UIHostingController<AnyView> {
        var position = PagePosition(chapter: 0, page: 0)
    }

    final class Coordinator: NSObject, UIPageViewControllerDataSource, UIPageViewControllerDelegate {
        var parent: PagedReaderView
        var layoutVersion = -1

        init(_ parent: PagedReaderView) { self.parent = parent }

        @MainActor func host(_ position: PagePosition) -> PageHost {
            let host = PageHost(rootView: AnyView(parent.page(position)))
            host.position = position
            host.view.backgroundColor = .clear
            return host
        }

        @MainActor func pageViewController(_ pvc: UIPageViewController, viewControllerAfter vc: UIViewController) -> UIViewController? {
            guard let at = (vc as? PageHost)?.position, let next = parent.model.next(after: at) else { return nil }
            return host(next)
        }

        @MainActor func pageViewController(_ pvc: UIPageViewController, viewControllerBefore vc: UIViewController) -> UIViewController? {
            guard let at = (vc as? PageHost)?.position, let previous = parent.model.previous(before: at) else { return nil }
            return host(previous)
        }

        @MainActor func pageViewController(_ pvc: UIPageViewController, didFinishAnimating finished: Bool,
                                           previousViewControllers: [UIViewController], transitionCompleted completed: Bool) {
            guard completed, let at = (pvc.viewControllers?.first as? PageHost)?.position else { return }
            parent.model.position = at
        }
    }
}
