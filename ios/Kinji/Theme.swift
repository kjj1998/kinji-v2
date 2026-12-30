import SwiftUI

// The web app's look (web/src/theme.ts). The colours are in Assets.xcassets.

extension Font {
    /// Schibsted Grotesk. It grows with the phone's text size setting.
    static func kinji(
        _ size: CGFloat, _ weight: KinjiWeight = .regular, relativeTo style: TextStyle = .body
    ) -> Font {
        .custom("SchibstedGrotesk-\(weight.rawValue)", size: size, relativeTo: style)
    }

    enum KinjiWeight: String { case regular = "Regular", medium = "Medium", semibold = "SemiBold", bold = "Bold" }
}

/// Kintarō's gold bib with 金.
struct KinjiMark: View {
    var width: CGFloat = 42

    var body: some View {
        Bib()
            .fill(.gold)
            .frame(width: width, height: width * 1.143)
            .overlay(alignment: .top) {
                Text(verbatim: "金")
                    .font(.custom("HiraMinProN-W6", fixedSize: width * 0.6))
                    .foregroundStyle(.indigoInk)
                    .padding(.top, width * 0.08)
            }
            .accessibilityHidden(true)
    }

    private struct Bib: Shape {
        func path(in r: CGRect) -> Path {
            Path { p in
                p.addLines([
                    CGPoint(x: r.minX, y: r.minY), CGPoint(x: r.maxX, y: r.minY),
                    CGPoint(x: r.maxX, y: r.minY + r.height * 0.62),
                    CGPoint(x: r.midX, y: r.maxY),
                    CGPoint(x: r.minX, y: r.minY + r.height * 0.62),
                ])
                p.closeSubpath()
            }
        }
    }
}

/// The gold button: one per card or screen.
struct MainButtonStyle: ButtonStyle {
    @Environment(\.isEnabled) private var isEnabled

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.kinji(17, .semibold))
            .foregroundStyle(isEnabled ? .indigoInk : .slateLight)
            .multilineTextAlignment(.center)
            .padding(.horizontal, 14)
            .padding(.vertical, 12)
            .frame(maxWidth: .infinity, minHeight: 48)
            .background(isEnabled ? .gold : .line, in: .rect(cornerRadius: 12))
            .opacity(configuration.isPressed ? 0.75 : 1)
            .contentShape(.rect)
    }
}
