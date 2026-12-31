import SwiftUI
import Testing

@testable import Kinji

@MainActor struct ScreenTests {
    // With no cards, the review page once shrank to the width of its title.
    @Test(arguments: [[], [payment()]]) func reviewFillsTheScreen(payments: [Payment]) async throws {
        let model = ReviewModel(session: Session(api: FakeAPI(payments), store: MemoryTokenStore("t")))
        await model.load()
        try await fills(ReviewView(model: model, onLogOut: {}, onEdit: { _ in }))
    }

    @Test(arguments: [true, false]) func theDashboardFillsTheScreen(isOnline: Bool) async throws {
        let api = FakeAPI([])
        if isOnline { api.dashboard = .success(dashboardPage()) }
        let model = DashboardModel(session: Session(api: api, store: MemoryTokenStore("t")))
        await model.load()
        try await fills(DashboardView(model: model, onLogOut: {}, onReview: {}, onOpen: { _, _ in }))
    }

    @Test(arguments: [[], ["hi"]]) func theChatFillsTheScreen(questions: [String]) async throws {
        let api = FakeAPI([])
        let model = ChatModel(session: Session(api: api, store: MemoryTokenStore("t")))
        for question in questions {
            model.text = question
            await model.send()
        }
        try await fills(ChatView(model: model, onLogOut: {}, onOpen: { _ in }))
    }

    @Test func theAppLoadsTheDashboardAndTheBadge() async throws {
        let api = FakeAPI([])
        try await fills(MainTabs(session: Session(api: api, store: MemoryTokenStore("t"))))
        #expect(Set(api.sent) == ["dashboard -", "review"])
        #expect(api.sent.count == 2)
    }

    private func fills(_ view: some View) async throws {
        let scene = try #require(UIApplication.shared.connectedScenes.first as? UIWindowScene)
        let window = UIWindow(windowScene: scene)
        window.backgroundColor = .red
        window.rootViewController = UIHostingController(rootView: view)
        window.makeKeyAndVisible()
        defer { window.isHidden = true }
        try await Task.sleep(for: .milliseconds(500))

        let scrolls = descendants(of: window).compactMap { $0 as? UIScrollView }
        let page = try #require(scrolls.max { $0.bounds.height < $1.bounds.height })
        #expect(page.bounds.width == window.bounds.width)
    }

    private func descendants(of view: UIView) -> [UIView] {
        view.subviews + view.subviews.flatMap(descendants)
    }
}
