import SwiftUI
import Testing

@testable import Kinji

@MainActor struct ReviewViewTests {
    // With no cards, the page once shrank to the width of its title.
    @Test(arguments: [[], [payment()]]) func thePageFillsTheScreen(payments: [Payment]) async throws {
        let api = FakeAPI(payments)
        let session = Session(api: api, store: MemoryTokenStore("t"))
        let scene = try #require(UIApplication.shared.connectedScenes.first as? UIWindowScene)
        let window = UIWindow(windowScene: scene)
        window.backgroundColor = .red
        window.rootViewController = UIHostingController(rootView: ReviewView(session: session))
        window.makeKeyAndVisible()
        defer { window.isHidden = true }
        try await Task.sleep(for: .milliseconds(800))
        #expect(api.sent.contains("review"))

        let scrolls = descendants(of: window).compactMap { $0 as? UIScrollView }
        let page = try #require(scrolls.max { $0.bounds.height < $1.bounds.height })
        #expect(page.bounds.width == window.bounds.width)
    }

    private func descendants(of view: UIView) -> [UIView] {
        view.subviews + view.subviews.flatMap(descendants)
    }
}
