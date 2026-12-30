import SwiftUI
import Testing

@testable import Kinji

@MainActor struct NameFieldTests {
    // The card picks its layout by width. If the field grew with its text, the layout would change
    // while typing, and close the field.
    @Test func theFieldDoesNotGrowWithItsText() {
        func width(_ text: String) -> CGFloat {
            let field = NameField(text: .constant(text)).fixedSize()
            return UIHostingController(rootView: field).sizeThatFits(in: CGSize(width: 5000, height: 500)).width
        }
        #expect(width("COS") == width(String(repeating: "Toast Box ", count: 20)))
    }
}
