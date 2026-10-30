import SwiftUI

/// Mirrors the Mac app's tokens in frontend/src/style.css. Dark only, like the Mac.
enum Theme {
    static let bg = Color(hex: 0x111113)
    static let bgRaised = Color(hex: 0x18181B)
    static let border = Color(hex: 0x293121)
    static let text = Color(hex: 0xD8D5CE)
    static let textDim = Color(hex: 0x8D8A82)
    static let textFaint = Color(hex: 0x5C5A54)
    static let accent = Color(hex: 0xB37B22)
    static let accentDim = Color(hex: 0x5E6342)
    static let danger = Color(hex: 0xC97A6A)

    /// Iowan Old Style, scaled with the reader's Dynamic Type setting.
    static func serif(_ size: CGFloat, relativeTo style: Font.TextStyle = .body) -> Font {
        .custom("IowanOldStyle-Roman", size: size, relativeTo: style)
    }
}

extension Color {
    init(hex: UInt32) {
        self.init(
            red: Double((hex >> 16) & 0xFF) / 255,
            green: Double((hex >> 8) & 0xFF) / 255,
            blue: Double(hex & 0xFF) / 255
        )
    }
}

/// The Mac's `button.primary`: amber, dark text.
struct PrimaryButtonStyle: ButtonStyle {
    @Environment(\.isEnabled) private var isEnabled

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.body.weight(.semibold))
            .foregroundStyle(Color(hex: 0x16120A))
            .frame(maxWidth: .infinity)
            .padding(.vertical, 13)
            .background(Theme.accent.opacity(configuration.isPressed ? 0.8 : 1), in: RoundedRectangle(cornerRadius: 8))
            .opacity(isEnabled ? 1 : 0.5)
    }
}

/// The Mac's plain `button`: raised, with a hairline border.
struct SecondaryButtonStyle: ButtonStyle {
    @Environment(\.isEnabled) private var isEnabled

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.body)
            .foregroundStyle(Theme.text)
            .frame(maxWidth: .infinity)
            .padding(.vertical, 13)
            .background(configuration.isPressed ? Theme.border : Theme.bgRaised, in: RoundedRectangle(cornerRadius: 8))
            .overlay(RoundedRectangle(cornerRadius: 8).stroke(Theme.border))
            .opacity(isEnabled ? 1 : 0.5)
    }
}

/// A text field styled like the Mac's inputs.
struct FieldStyle: ViewModifier {
    func body(content: Content) -> some View {
        content
            .foregroundStyle(Theme.text)
            .padding(.horizontal, 12)
            .padding(.vertical, 11)
            .background(Theme.bg, in: RoundedRectangle(cornerRadius: 8))
            .overlay(RoundedRectangle(cornerRadius: 8).stroke(Theme.border))
    }
}

extension View {
    func fieldStyle() -> some View { modifier(FieldStyle()) }
}
