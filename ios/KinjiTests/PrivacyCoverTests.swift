import SwiftUI
import Testing

@testable import Kinji

@MainActor struct PrivacyCoverTests {
    @Test func coversEverythingWhileInTheBackground() throws {
        let scene = try #require(UIApplication.shared.connectedScenes.first as? UIWindowScene)
        func covers() -> [UIWindow] { scene.windows.filter { $0.windowLevel > .alert && !$0.isHidden } }
        let cover = PrivacyCover()
        defer { withExtendedLifetime(cover) {} }
        #expect(covers().isEmpty)
        NotificationCenter.default.post(name: UIScene.didEnterBackgroundNotification, object: scene)
        #expect(!covers().isEmpty)
        #expect(covers().allSatisfy { $0.frame == scene.screen.bounds })
        NotificationCenter.default.post(name: UIScene.willEnterForegroundNotification, object: scene)
        #expect(covers().isEmpty)
    }
}
