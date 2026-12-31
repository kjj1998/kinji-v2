import Foundation
import Synchronization
import Testing

@testable import Kinji

/// Answers from closures, and can hold a request until the test lets it go.
@MainActor final class FakeAPI: KinjiAPI {
    var page: Result<ReviewPage, APIError>
    var result: Result<SaveResult, APIError> = .success(.saved)
    var beforeReview: (() async -> Void)?
    var beforeResult: (() async -> Void)?
    private(set) var sent: [String] = []
    private(set) var changes: [Change] = []

    init(_ payments: [Payment]) { page = .success(Self.page(payments)) }

    static func page(_ payments: [Payment], categories: [String] = ["Food", "Travel"]) -> ReviewPage {
        ReviewPage(payments: payments, categories: categories.map { Category(name: $0, type: "expense") })
    }
    var month: Result<TransactionsPage, APIError> = .failure(.unreachable)
    var found: Result<SearchPage, APIError> = .failure(.unreachable)
    var latest: Result<Payment?, APIError> = .success(nil)
    var answer: Result<FormAnswer, APIError> = .success(FormAnswer(result: .saved))
    var deleted: Result<FormResult, APIError> = .success(.deleted)
    var dashboard: Result<DashboardPage, APIError> = .failure(.unreachable)
    private(set) var forms: [TransactionForm] = []
    private(set) var remembered: [Bool] = []
    private(set) var ids: [String] = []

    /// In order. The last one repeats.
    var chat: [Result<ChatAnswer, APIError>] = [.failure(.unreachable)]
    var categories: Result<[Kinji.Category], APIError> = .failure(.unreachable)
    var beforeChat: (() async -> Void)?
    private(set) var histories: [[JSONValue]] = []
    private(set) var currencies: [String?] = []

    func ask(token: String, text: String, history: [JSONValue]) async throws -> ChatAnswer {
        sent.append("chat \(text) \(history.count)")
        histories.append(history)
        let answer = chat.count > 1 ? chat.removeFirst() : chat[0]
        await beforeChat?()
        return try answer.get()
    }
    func categories(token: String) async throws -> [Kinji.Category] {
        sent.append("categories")
        return try categories.get()
    }
    func dashboard(token: String, month text: String?) async throws -> DashboardPage {
        sent.append("dashboard \(text ?? "-")")
        let page = dashboard
        await beforeReview?()
        return try page.get()
    }
    func transactions(token: String, month text: String?, category: String?) async throws -> TransactionsPage {
        sent.append("month \(text ?? "-") \(category ?? "-")")
        let page = month
        await beforeReview?()
        return try page.get()
    }
    func search(token: String, text: String) async throws -> SearchPage {
        sent.append("search \(text)")
        let page = found
        await beforeReview?()
        return try page.get()
    }
    func transaction(token: String, id: String) async throws -> Payment? {
        sent.append("latest \(id)")
        return try latest.get()
    }
    func add(token: String, id: String, form: TransactionForm, currency: String?) async throws -> FormAnswer {
        sent.append("add")
        ids.append(id)
        currencies.append(currency)
        forms.append(form)
        await beforeResult?()
        return try answer.get()
    }
    func saveTransaction(
        token: String, id: String, version: String, form: TransactionForm, remember: Bool
    ) async throws -> FormAnswer {
        sent.append("edit \(id) \(version)")
        forms.append(form)
        remembered.append(remember)
        await beforeResult?()
        return try answer.get()
    }
    func delete(token: String, id: String, version: String) async throws -> FormResult {
        sent.append("delete \(id) \(version)")
        await beforeResult?()
        return try deleted.get()
    }
    func signIn(username: String, password: String) async throws -> String { "t" }
    func signOut(token: String) async throws {}
    func review(token: String) async throws -> ReviewPage {
        sent.append("review")
        let page = page
        await beforeReview?()
        return try page.get()
    }
    func approve(token: String, id: String, version: String) async throws -> SaveResult {
        sent.append("approve \(id) \(version)")
        await beforeResult?()
        return try result.get()
    }
    func save(token: String, id: String, change: Change) async throws -> SaveResult {
        sent.append("save \(id)")
        changes.append(change)
        await beforeResult?()
        return try result.get()
    }
}

@MainActor final class Gate {
    private var waiting: CheckedContinuation<Void, Never>?
    private var isOpen = false
    func wait() async { if !isOpen { await withCheckedContinuation { waiting = $0 } } }
    func open() { isOpen = true; waiting?.resume(); waiting = nil }
    func reached() async { while waiting == nil { await Task.yield() } }
}

@MainActor struct ReviewModelTests {
    let two = [payment(id: "p1"), payment(id: "p2", version: "v2", merchant: "Alex Tan")]

    func start(_ payments: [Payment]) async -> (ReviewModel, FakeAPI, Session) {
        let api = FakeAPI(payments)
        let session = Session(api: api, store: MemoryTokenStore("t"))
        let model = ReviewModel(session: session, settle: .zero)
        await model.load()
        return (model, api, session)
    }

    @Test func everySaveIsCountedOnceItEnds() async {
        let api = FakeAPI([payment(id: "a"), payment(id: "b")])
        let model = ReviewModel(session: Session(api: api, store: MemoryTokenStore("t")), settle: .zero)
        await model.load()
        #expect(model.savesEnded == 0)
        await model.submit("a")
        #expect(model.savesEnded == 1)
        api.result = .failure(.unreachable)
        await model.submit("b")
        #expect(model.savesEnded == 2, "it may have been saved")
    }

    @Test func approving() async {
        let (model, api, _) = await start(two)
        await model.submit("p1")
        #expect(api.sent == ["review", "approve p1 v1"])
        #expect(model.payments.map(\.id) == ["p2"])
        #expect(model.notice == nil)
    }

    @Test func savingSendsOnlyWhatChanged() async {
        let (model, api, _) = await start(two)
        model.pick("Travel", for: "p1")
        await model.submit("p1")
        model.rename("  Alex ", for: "p2")
        model.remember(true, for: "p2")
        await model.submit("p2")
        #expect(
            api.changes == [
                Change(version: "v1", category: "Travel", merchant: nil, remember: false),
                Change(version: "v2", category: "Food", merchant: "Alex", remember: true),
            ])
        #expect(model.payments.isEmpty)
    }

    @Test func rememberIsNotSentWhenItIsNotOffered() async {
        let (model, api, _) = await start([payment(canRemember: false)])
        model.pick("Travel", for: "p1")
        model.remember(true, for: "p1")
        await model.submit("p1")
        #expect(api.changes.map(\.remember) == [false])
    }

    @Test func aLongNameIsCutToWhatTheServerAccepts() async {
        let (model, _, _) = await start(two)
        model.rename(String(repeating: "😀", count: 150), for: "p1")
        #expect(model.draft("p1").merchant?.utf16.count == 200)
    }

    @Test func aBlockedPaymentSendsNothing() async {
        let (model, api, _) = await start([payment(category: nil), payment(id: "p2", cents: 0)])
        await model.submit("p1")
        await model.submit("p2")
        #expect(api.sent == ["review"])
    }

    @Test(arguments: [
        (SaveResult.reviewed, "Already reviewed: Toast Box."),
        (.gone, "This payment was deleted: Toast Box."),
    ])
    func handledSomewhereElse(result: SaveResult, text: String) async {
        let (model, api, _) = await start(two)
        api.result = .success(result)
        await model.submit("p1")
        #expect(model.payments.map(\.id) == ["p2"])
        #expect(model.notice == .message(text))
        model.dismissNotice()
        #expect(model.notice == nil)
    }

    @Test(arguments: [
        (SaveResult.changed, "Not saved: this changed somewhere else."),
        (.uncategorized, "Not saved: this changed somewhere else."),
        (.unknown, "Not saved."),
    ])
    func notSavedReloadsAndKeepsTheCard(result: SaveResult, text: String) async {
        let (model, api, _) = await start(two)
        model.rename("TB", for: "p1")
        model.remember(true, for: "p1")
        api.result = .success(result)
        api.page = .success(FakeAPI.page([payment(id: "p1", version: "v9")]))
        await model.submit("p1")
        #expect(model.payments.map(\.version) == ["v9"])
        #expect(model.cardNotice("p1") == text)
        #expect(model.draft("p1") == Draft(merchant: "TB"))
        api.result = .success(.saved)
        await model.submit("p1")
        #expect(api.changes.last?.version == "v9")
    }

    @Test func notSavedAndNoLongerInTheListIsStillSaid() async {
        let (model, api, _) = await start(two)
        api.result = .success(.unknown)
        api.page = .success(FakeAPI.page([]))
        await model.submit("p1")
        #expect(model.notice == .message("Not saved: Toast Box."))
    }

    @Test func aDeletedCategoryIsUnpicked() async {
        let (model, api, _) = await start(two)
        model.pick("Travel", for: "p1")
        model.rename("TB", for: "p1")
        api.result = .success(.invalid)
        api.page = .success(FakeAPI.page(two, categories: ["Food"]))
        await model.submit("p1")
        #expect(model.cardNotice("p1") == "That category no longer exists. Pick another.")
        #expect(model.draft("p1") == Draft(merchant: "TB"))
    }

    @Test func noConnectionKeepsTheCardAndTheChange() async {
        let (model, api, _) = await start(two)
        model.pick("Travel", for: "p1")
        api.result = .failure(.unreachable)
        await model.submit("p1")
        #expect(model.payments.count == 2)
        #expect(model.notice == .unreachable)
        #expect(!model.isSaving("p1"))
        #expect(model.draft("p1").category == "Travel")
        await model.load()
        #expect(model.notice == nil)
    }

    @Test func aSecondTapWhileSavingSendsNothing() async {
        let (model, api, _) = await start(two)
        let gate = Gate()
        api.beforeResult = { await gate.wait() }
        let first = Task { await model.submit("p1") }
        await gate.reached()
        #expect(model.isSaving("p1"))
        await model.submit("p1")
        gate.open()
        await first.value
        #expect(api.sent == ["review", "approve p1 v1"])
    }

    @Test func aTapAsTheNextCardSlidesUpSendsNothing() async {
        let api = FakeAPI(two)
        let session = Session(api: api, store: MemoryTokenStore("t"))
        let model = ReviewModel(session: session, settle: .seconds(60))
        await model.load()
        await model.submit("p1")
        await model.submit("p2")
        #expect(api.sent == ["review", "approve p1 v1"])
    }

    @Test func anExpiredLoginGoesToLogIn() async {
        let (model, api, session) = await start(two)
        api.result = .failure(.signedOut)
        await model.submit("p1")
        #expect(!session.isSignedIn)
        #expect(model.notice == nil)

        let (other, api2, session2) = await start(two)
        api2.page = .failure(.signedOut)
        await other.load()
        #expect(!session2.isSignedIn)
        #expect(other.notice == nil)
    }

    @Test func aReloadKeepsUnsavedChanges() async {
        let (model, api, _) = await start(two)
        model.pick("Travel", for: "p1")
        model.rename("Alex", for: "p2")
        api.page = .success(FakeAPI.page([payment(id: "p0")] + two))
        await model.load()
        #expect(model.payments.map(\.id) == ["p0", "p1", "p2"])
        #expect(model.draft("p1").category == "Travel")
        #expect(model.draft("p2").merchant == "Alex")
    }

    @Test func aFailedReloadKeepsTheList() async {
        let (model, api, _) = await start(two)
        api.page = .failure(.unreachable)
        await model.load()
        #expect(model.payments.count == 2)
        #expect(model.notice == .unreachable)
    }

    @Test func aFailedFirstLoadIsNotAnEmptyList() async {
        let api = FakeAPI([])
        api.page = .failure(.unreachable)
        let model = ReviewModel(session: Session(api: api, store: MemoryTokenStore("t")), settle: .zero)
        await model.load()
        #expect(!model.hasLoaded)
        #expect(model.notice == .unreachable)
    }

    @Test func aSavedPaymentDoesNotComeBackFromAnOlderReload() async {
        let (model, api, _) = await start(two)
        let gate = Gate()
        api.beforeReview = { await gate.wait() }
        let reload = Task { await model.load() }
        await gate.reached()
        await model.submit("p1")
        gate.open()
        await reload.value
        #expect(model.payments.map(\.id) == ["p2"])
        // Sent back for review later: a new reload shows it again.
        await model.load()
        #expect(model.payments.map(\.id) == ["p1", "p2"])
    }

    @Test func anOlderReloadDoesNotReplaceANewerOne() async {
        let (model, api, _) = await start(two)
        let gate = Gate()
        api.beforeReview = { await gate.wait() }
        let old = Task { await model.load() }
        await gate.reached()
        api.beforeReview = nil
        api.page = .success(FakeAPI.page([payment(id: "p3")]))
        await model.load()
        gate.open()
        await old.value
        #expect(model.payments.map(\.id) == ["p3"])
    }

    @Test func aSaveThatWorksClearsTheConnectionError() async {
        let (model, api, _) = await start(two)
        api.result = .failure(.unreachable)
        await model.submit("p1")
        api.result = .success(.saved)
        await model.submit("p1")
        #expect(model.notice == nil)
    }

    @Test func anOldNoticeDoesNotHideNotSaved() async {
        let (model, api, _) = await start(two)
        api.result = .success(.reviewed)
        await model.submit("p1")
        api.result = .success(.unknown)
        api.page = .success(FakeAPI.page([]))
        await model.submit("p2")
        #expect(model.notice == .message("Not saved: Alex Tan."))
    }

    @Test func rememberTurnsOffWhenThereIsNothingLeftToRemember() async {
        let (model, _, _) = await start(two)
        model.pick("Travel", for: "p1")
        model.remember(true, for: "p1")
        model.pick("Food", for: "p1")
        #expect(!model.draft("p1").remember)
        model.rename("TB", for: "p1")
        model.remember(true, for: "p1")
        model.rename("", for: "p1")
        #expect(model.draft("p1").remember, "still typing")
        model.rename(nil, for: "p1")
        #expect(!model.draft("p1").remember)
    }
}
