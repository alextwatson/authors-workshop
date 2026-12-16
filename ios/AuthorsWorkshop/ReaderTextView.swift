import SwiftUI
import UIKit

/// Where on the page a tap landed: the edges turn pages, the middle shows or
/// hides the controls.
enum TapZone { case left, center, right }

/// A run of a shared book's prose, read-only but selectable, so a long press
/// can highlight it. Used for one page in Pages mode and a whole chapter in
/// Scroll mode (inside a ScrollView). `text` starts `base` characters into the
/// chapter; highlight ranges are in chapter offsets.
struct ReaderTextView: UIViewRepresentable {
    let text: NSAttributedString
    let base: Int
    let highlights: [(id: UUID, range: NSRange)]
    let highlightColor: UIColor
    /// Changes whenever `text` is set differently (layout, size, theme, page),
    /// so highlights alone can be redrawn without resetting the view.
    let styleKey: String
    var onTap: (TapZone) -> Void
    var onHighlight: (_ range: NSRange, _ withNote: Bool) -> Void
    var onSelectHighlight: (UUID) -> Void

    func makeUIView(context: Context) -> UITextView {
        let view = UITextView()
        view.isEditable = false
        view.isSelectable = true
        view.isScrollEnabled = false
        view.backgroundColor = .clear
        view.textContainerInset = .zero
        view.textContainer.lineFragmentPadding = 0
        view.delegate = context.coordinator
        view.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
        let tap = UITapGestureRecognizer(target: context.coordinator, action: #selector(Coordinator.tapped(_:)))
        tap.delegate = context.coordinator
        view.addGestureRecognizer(tap)
        return view
    }

    func updateUIView(_ view: UITextView, context: Context) {
        context.coordinator.parent = self
        if context.coordinator.styleKey != styleKey {
            context.coordinator.styleKey = styleKey
            view.attributedText = text
        }
        // Redraw highlights in place, so adding one doesn't reset the view.
        let storage = view.textStorage
        storage.beginEditing()
        storage.removeAttribute(.backgroundColor, range: NSRange(location: 0, length: storage.length))
        for (_, range) in highlights {
            let local = NSIntersectionRange(NSRange(location: range.location - base, length: range.length),
                                            NSRange(location: 0, length: storage.length))
            if local.length > 0 { storage.addAttribute(.backgroundColor, value: highlightColor, range: local) }
        }
        storage.endEditing()
    }

    func sizeThatFits(_ proposal: ProposedViewSize, uiView: UITextView, context: Context) -> CGSize? {
        let width = proposal.width ?? UIScreen.main.bounds.width
        if let height = proposal.height, height.isFinite { return CGSize(width: width, height: height) }
        return CGSize(width: width, height: uiView.sizeThatFits(CGSize(width: width, height: .greatestFiniteMagnitude)).height)
    }

    func makeCoordinator() -> Coordinator { Coordinator(self) }

    final class Coordinator: NSObject, UITextViewDelegate, UIGestureRecognizerDelegate {
        var parent: ReaderTextView
        var styleKey = ""

        init(_ parent: ReaderTextView) { self.parent = parent }

        func textView(_ textView: UITextView, editMenuForTextIn range: NSRange, suggestedActions: [UIMenuElement]) -> UIMenu? {
            let global = NSRange(location: range.location + parent.base, length: range.length)
            let finish = { textView.selectedTextRange = nil }
            return UIMenu(children: [
                UIAction(title: "Highlight") { [parent] _ in finish(); parent.onHighlight(global, false) },
                UIAction(title: "Add Note…") { [parent] _ in finish(); parent.onHighlight(global, true) },
            ] + suggestedActions)
        }

        func gestureRecognizer(_ g: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool {
            true
        }

        @objc func tapped(_ tap: UITapGestureRecognizer) {
            guard let view = tap.view as? UITextView else { return }
            if view.selectedRange.length > 0 { return } // this tap just clears the selection
            let point = tap.location(in: view)
            if let id = highlight(at: point, in: view) {
                parent.onSelectHighlight(id)
                return
            }
            let x = point.x / max(view.bounds.width, 1)
            parent.onTap(x < 0.3 ? .left : x > 0.7 ? .right : .center)
        }

        private func highlight(at point: CGPoint, in view: UITextView) -> UUID? {
            let layout = view.layoutManager
            let glyph = layout.glyphIndex(for: point, in: view.textContainer)
            guard glyph < layout.numberOfGlyphs,
                  layout.boundingRect(forGlyphRange: NSRange(location: glyph, length: 1), in: view.textContainer).contains(point)
            else { return nil }
            let offset = layout.characterIndexForGlyph(at: glyph) + parent.base
            return parent.highlights.first { NSLocationInRange(offset, $0.range) }?.id
        }
    }
}
