import Foundation
import Testing

@testable import Kinji

func proposal(
    _ merchant: String = "Dinner", amount: String = "42.50", currency: String = "SGD",
    category: String? = "Food", notes: String? = "cash", replaces: String? = nil
) -> ProposedPayment {
    ProposedPayment(
        merchant: merchant, amount: amount, amountText: "$\(amount)", currency: currency, direction: "outflow",
        occurredAt: try! Date("2026-12-19T04:00:00Z", strategy: .iso8601), dateText: "Sat 19 Dec",
        category: category, notes: notes, similar: [], replaces: replaces)
}

func chatAnswer(
    _ text: String? = nil, cards: [ChatCard] = [], payments: [ProposedPayment] = [], turn: JSONValue? = .string("turn")
) -> ChatAnswer { ChatAnswer(text: text, cards: cards, payments: payments, turn: turn) }

@MainActor struct ChatModelTests {
    let card = ChatCard(
        title: "Food, 1–20 Dec 2026", totals: [.init(amount: "$22.00", note: "4 transactions")], sections: [], footer: nil)

    func start(_ answers: Result<ChatAnswer, APIError>...) -> (ChatModel, FakeAPI, Session) {
        let api = FakeAPI([])
        api.chat = answers
        api.categories = .success(["Food", "Travel"].map { Category(name: $0, type: "expense") })
        let session = Session(api: api, store: MemoryTokenStore("t"))
        return (ChatModel(session: session), api, session)
    }

    func ask(_ model: ChatModel, _ text: String) async {
        model.text = text
        await model.send()
    }

    func kinds(_ model: ChatModel) -> [String] {
        model.entries.map {
            switch $0.content {
            case .question(let text): "q \(text)"
            case .text(let text): "t \(text)"
            case .card(let card): "c \(card.title)"
            case .payment(let payment): "p \(payment.proposal.merchant) \(payment.proposal.amount) \(payment.state)"
            }
        }
    }

    func payments(_ model: ChatModel) -> [TypedPayment] {
        model.entries.compactMap { if case .payment(let payment) = $0.content { payment } else { nil } }
    }

    // MARK: Asking

    @Test func aQuestionAndItsAnswer() async {
        let (model, api, _) = start(.success(chatAnswer("Not much.", cards: [card])))
        await ask(model, " how much? ")
        #expect(api.sent == ["chat how much? 0"])
        #expect(kinds(model) == ["q how much?", "t Not much.", "c Food, 1–20 Dec 2026"])
        #expect(model.text == "")
        #expect(!model.isWaiting)
    }

    @Test func followUpsCarryTheLastFiveTurns() async {
        let (model, api, _) = start(
            .success(chatAnswer("a", turn: .int(1))), .success(chatAnswer("code", turn: nil)),
            .success(chatAnswer("b", turn: .int(2))))
        for number in 1...8 { await ask(model, "q\(number)") }
        #expect(api.histories[0] == [])
        #expect(api.histories[1] == [.int(1)])
        // The second answer had no turn: nothing to build on.
        #expect(api.histories[2] == [.int(1)])
        #expect(api.histories[7] == Array(repeating: .int(2), count: 5))
    }

    @Test func oneQuestionAtATime() async {
        let (model, api, _) = start(.success(chatAnswer("a")))
        let gate = Gate()
        api.beforeChat = { await gate.wait() }
        model.text = "first"
        let first = Task { await model.send() }
        await gate.reached()
        #expect(model.isWaiting)
        model.text = "second"
        #expect(!model.canSend)
        await model.send()
        gate.open()
        await first.value
        #expect(api.sent == ["chat first 0"])
        #expect(model.text == "second", "what you typed while waiting stays")
        #expect(model.canSend)
    }

    @Test func lengthLimit() async {
        let (model, api, _) = start(.success(chatAnswer("a")))
        model.text = "  \n "
        #expect(!model.canSend)
        #expect(!model.isTooLong)
        model.text = String(repeating: "é", count: 500)
        #expect(model.canSend)
        // The server counts this family as seven.
        model.text = String(repeating: "👨‍👩‍👧‍👦", count: 72)
        #expect(!model.canSend)
        #expect(model.isTooLong)
        await model.send()
        #expect(api.sent.isEmpty)
    }

    @Test func aLostQuestionCanBeTriedAgain() async {
        let (model, api, _) = start(.failure(.unreachable), .success(chatAnswer("a")))
        await ask(model, "how much?")
        #expect(kinds(model) == ["q how much?"])
        #expect(model.failure(model.entries[0].id) == .canRetry)
        await model.retry()
        #expect(api.sent == ["chat how much? 0", "chat how much? 0"])
        #expect(kinds(model) == ["q how much?", "t a"])
        #expect(model.failure(model.entries[0].id) == nil)
    }

    @Test func onlyTheLastQuestionCanBeTriedAgain() async {
        let (model, api, _) = start(.failure(.unreachable), .success(chatAnswer("a")))
        await ask(model, "one")
        await ask(model, "two")
        #expect(model.failure(model.entries[0].id) == .unanswered)
        await model.retry()
        #expect(api.sent.count == 2)
    }

    @Test func anExpiredLogin() async {
        let (model, _, session) = start(.failure(.signedOut))
        await ask(model, "hi")
        #expect(!session.isSignedIn)
    }

    // MARK: Adding

    @Test func adding() async throws {
        let (model, api, _) = start(.success(chatAnswer(payments: [proposal(currency: "MYR")])))
        await ask(model, "dinner 42.50")
        let id = try #require(payments(model).first?.id)
        await model.add(id)
        #expect(api.forms == [
            TransactionForm(
                merchant: "Dinner", category: "Food", amount: "42.50", direction: "outflow",
                occurredAt: "2026-12-19T12:00", notes: "cash")
        ])
        #expect(api.currencies == ["MYR"])
        #expect(payments(model)[0].state == .added)
        await model.add(id)
        #expect(api.forms.count == 1, "added once")
        model.cancel(id)
        #expect(payments(model)[0].state == .added)
    }

    @Test func tappingAddTwice() async throws {
        let (model, api, _) = start(.success(chatAnswer(payments: [proposal()])))
        await ask(model, "dinner 42.50")
        let id = try #require(payments(model).first?.id)
        let gate = Gate()
        api.beforeResult = { await gate.wait() }
        let first = Task { await model.add(id) }
        await gate.reached()
        await model.add(id)
        gate.open()
        await first.value
        #expect(api.forms.count == 1)
    }

    @Test func aLostAnswerIsSentAgainWithTheSameID() async throws {
        let (model, api, _) = start(.success(chatAnswer(payments: [proposal()])))
        await ask(model, "dinner 42.50")
        let id = try #require(payments(model).first?.id)
        api.answer = .failure(.unreachable)
        await model.add(id)
        #expect(payments(model)[0].state == .open)
        #expect(payments(model)[0].isUnsure)
        #expect(payments(model)[0].notice != nil)
        // It may be saved, so it can't be called off here.
        model.cancel(id)
        #expect(payments(model)[0].state == .open)
        // Saved the first time, and edited on the web since.
        api.answer = .success(FormAnswer(result: .changed))
        await model.add(id)
        #expect(payments(model)[0].state == .added)
        #expect(payments(model)[0].notice == "This changed somewhere else. Tap it to see the latest version.")
        #expect(Set(api.ids).count == 1)
    }

    @Test func aCategoryIsNeeded() async throws {
        let (model, api, _) = start(.success(chatAnswer(payments: [proposal(category: nil)])))
        await ask(model, "dinner 42.50")
        let id = try #require(payments(model).first?.id)
        #expect(!payments(model)[0].canAdd)
        await model.add(id)
        #expect(api.forms.isEmpty)
        #expect(await model.loadCategories())
        model.pick("Travel", for: id)
        await model.add(id)
        #expect(api.forms.map(\.category) == ["Travel"])
    }

    @Test func aDeletedCategory() async throws {
        let (model, api, _) = start(.success(chatAnswer(payments: [proposal()])))
        await ask(model, "dinner 42.50")
        let id = try #require(payments(model).first?.id)
        api.answer = .success(FormAnswer(result: .invalid, errors: ["category": "Pick a category"]))
        api.categories = .success([Category(name: "Travel", type: "expense")])
        await model.add(id)
        let payment = payments(model)[0]
        #expect(payment.state == .open && payment.category == nil && payment.notice == "Pick a category")
        for _ in 1...1000 where model.categories.count != 1 { await Task.yield() }
        #expect(model.categories.map(\.name) == ["Travel"])
        model.pick("Travel", for: id)
        #expect(payments(model)[0].notice == nil)
    }

    @Test func cancelling() async throws {
        let (model, api, _) = start(.success(chatAnswer(payments: [proposal()])))
        await ask(model, "dinner 42.50")
        let id = try #require(payments(model).first?.id)
        model.cancel(id)
        await model.add(id)
        #expect(payments(model)[0].state == .cancelled)
        #expect(api.forms.isEmpty)
    }

    // MARK: Correcting

    @Test func aCorrectionReplacesTheNewestCard() async {
        let (model, _, _) = start(
            .success(chatAnswer(payments: [proposal(), proposal("Taxi"), proposal()])),
            .success(chatAnswer(payments: [proposal(amount: "45.00", replaces: "dinner")])))
        await ask(model, "three")
        await ask(model, "make it 45")
        #expect(payments(model).map(\.state) == [.open, .open, .replaced, .open])
        #expect(Set(payments(model).map(\.id)).count == 4)
    }

    // The first try may have saved it. The same id makes the correction change that payment.
    @Test func correctingAPaymentThatMayBeSaved() async throws {
        let (model, api, _) = start(
            .success(chatAnswer(payments: [proposal()])),
            .success(chatAnswer(payments: [proposal(amount: "45.00", replaces: "Dinner")])))
        await ask(model, "dinner 42.50")
        api.answer = .failure(.unreachable)
        await model.add(payments(model)[0].id)
        await ask(model, "make it 45")
        #expect(payments(model).map { $0.notice == nil } == [true, false], "only the open card asks to try again")
        api.answer = .success(FormAnswer(result: .saved))
        await model.add(payments(model)[1].id)
        #expect(api.forms.map(\.amount) == ["42.50", "45.00"])
        #expect(Set(api.ids).count == 1)
    }

    // The server never changes a saved payment's currency, so the first try has to be settled first.
    @Test func correctingTheCurrencyOfAPaymentThatMayBeSaved() async {
        let (model, api, _) = start(
            .success(chatAnswer(payments: [proposal()])),
            .success(chatAnswer(payments: [proposal(currency: "MYR", replaces: "Dinner")])))
        await ask(model, "dinner 42.50")
        api.answer = .failure(.unreachable)
        await model.add(payments(model)[0].id)
        await ask(model, "it was ringgit")
        #expect(kinds(model) == [
            "q dinner 42.50", "p Dinner 42.50 open", "q it was ringgit",
            "t That one may already be saved. Tap Try again on it first.",
        ])
    }

    @Test func correctingASavedPayment() async {
        let (model, _, _) = start(
            .success(chatAnswer(payments: [proposal()])),
            .success(chatAnswer(payments: [proposal(amount: "45.00", replaces: "Dinner")])))
        await ask(model, "dinner 42.50")
        await model.add(payments(model)[0].id)
        await ask(model, "make it 45")
        #expect(kinds(model) == [
            "q dinner 42.50", "p Dinner 42.50 added", "q make it 45", "t That one is already saved. Tap it to change it.",
        ])
    }

    @Test func correctingACancelledCardMakesANewOne() async {
        let (model, _, _) = start(
            .success(chatAnswer(payments: [proposal()])),
            .success(chatAnswer(payments: [proposal(amount: "45.00", replaces: "Dinner")])))
        await ask(model, "dinner 42.50")
        model.cancel(payments(model)[0].id)
        await ask(model, "make it 45")
        #expect(payments(model).map(\.state) == [.cancelled, .open])
    }

    // MARK: Opening

    @Test func openingAPayment() async {
        let (model, api, _) = start()
        api.latest = .success(payment(id: "p9"))
        #expect(await model.open("p9")?.id == "p9")
        #expect(api.sent.contains("latest p9"))
        #expect(model.categories.count == 2, "the form needs them")
        #expect(model.notice == nil)
    }

    @Test func openingADeletedPayment() async {
        let (model, api, _) = start()
        api.latest = .success(nil)
        #expect(await model.open("p9") == nil)
        #expect(model.notice == .message("This payment was deleted."))
        model.dismissNotice()
        #expect(model.notice == nil)
    }

    @Test(arguments: [true, false]) func openingWithoutAConnection(onlyCategories: Bool) async {
        let (model, api, _) = start()
        api.latest = onlyCategories ? .success(payment()) : .failure(.unreachable)
        if onlyCategories { api.categories = .failure(.unreachable) }
        #expect(await model.open("p1") == nil)
        #expect(model.notice == .message("Couldn’t open this payment. Check your connection, then try again."))
    }

    @Test func whatVoiceOverSays() async {
        let list = ChatCard(
            title: "Highest", totals: [],
            sections: [.init(title: nil, rows: [
                .init(id: "a", name: "Uniqlo", note: "Sun 14 Dec", amount: "$89.90", tone: nil, share: nil)
            ])], footer: "and 2 more")
        let (model, _, _) = start(
            .success(chatAnswer("Yes.", cards: [card, list], payments: [proposal()])), .failure(.unreachable))
        await ask(model, "hi")
        #expect(model.spoken
            == "Yes. Food, 1–20 Dec 2026, $22.00, 4 transactions. Highest, Uniqlo, $89.90, and 2 more. Add this payment? Dinner, $42.50")
        await ask(model, "again")
        #expect(model.spoken == "Couldn’t reach kinji.")
    }

    // The payment is being saved when the correction arrives: wait and see whether it was.
    @Test(arguments: [true, false]) func correctingWhileAdding(isSaved: Bool) async {
        let (model, api, _) = start(
            .success(chatAnswer(payments: [proposal()])),
            .success(chatAnswer(payments: [proposal(amount: "45.00", replaces: "Dinner")])))
        await ask(model, "dinner 42.50")
        let gate = Gate()
        api.beforeResult = { await gate.wait() }
        if !isSaved { api.answer = .failure(.unreachable) }
        let adding = Task { await model.add(payments(model)[0].id) }
        await gate.reached()
        let asking = Task { await ask(model, "make it 45") }
        while api.sent.last != "chat make it 45 1" { await Task.yield() }
        for _ in 1...20 { await Task.yield() }
        #expect(payments(model).count == 1)
        gate.open()
        await adding.value
        await asking.value
        #expect(payments(model).map(\.state) == (isSaved ? [.added] : [.replaced, .open]))
    }

    @Test func anOldCardIsNotReplaced() async {
        let api = FakeAPI([])
        api.chat = [
            .success(chatAnswer(payments: [proposal()])),
            .success(chatAnswer(payments: [proposal(amount: "45.00", replaces: "Dinner")])),
        ]
        var now = Date.now
        let model = ChatModel(session: Session(api: api, store: MemoryTokenStore("t")), now: { now })
        await ask(model, "dinner 42.50")
        now += 31 * 60
        await ask(model, "make it 45")
        #expect(payments(model).map(\.state) == [.open, .open])
    }

    @Test func categoriesFitTheDirection() async {
        let (model, api, _) = start(.success(chatAnswer(payments: [proposal()])))
        api.categories = .success([("Food", "expense"), ("Salary", "income"), ("Transfer", "transfer")].map {
            Category(name: $0, type: $1)
        })
        await ask(model, "dinner 42.50")
        await model.loadCategories()
        #expect(model.choices(for: proposal()).map(\.name) == ["Food", "Transfer"])
    }

    @Test func everyAddIsCountedOnceItEnds() async {
        let (model, _, _) = start(.success(chatAnswer(payments: [proposal()])))
        await ask(model, "dinner 42.50")
        await model.add(payments(model)[0].id)
        #expect(model.savesEnded == 1, "the other tabs reload")
    }

    // MARK: Corrections, continued

    // The next correction would name a payment that has no card, and save a second one.
    @Test func aRefusedCorrectionIsNotRemembered() async {
        let (model, api, _) = start(
            .success(chatAnswer(payments: [proposal()], turn: .int(1))),
            .success(chatAnswer(payments: [proposal("Lunch", replaces: "Dinner")], turn: .int(2))),
            .success(chatAnswer("ok", turn: .int(3))))
        await ask(model, "dinner 42.50")
        await model.add(payments(model)[0].id)
        await ask(model, "it was lunch")
        await ask(model, "make it 45")
        #expect(api.histories.last == [.int(1)])
    }

    @Test func correctingTwoPaymentsWithTheSameName() async {
        let (model, _, _) = start(
            .success(chatAnswer(payments: [proposal(amount: "5.00"), proposal(amount: "6.00")])),
            .success(chatAnswer(payments: [
                proposal(amount: "5.50", replaces: "Dinner"), proposal(amount: "6.50", replaces: "Dinner"),
            ])))
        await ask(model, "5 and 6")
        await ask(model, "make them 5.50 and 6.50")
        #expect(payments(model).filter { $0.state == .open }.map(\.proposal.amount) == ["5.50", "6.50"])
    }

    @Test(arguments: [("Food", "Travel"), ("Groceries", "Groceries")])
    func aCorrectionKeepsTheCategoryYouPicked(answered: String, expected: String) async {
        let (model, _, _) = start(
            .success(chatAnswer(payments: [proposal()])),
            .success(chatAnswer(payments: [proposal(amount: "45.00", category: answered, replaces: "Dinner")])))
        await ask(model, "dinner 42.50")
        model.pick("Travel", for: payments(model)[0].id)
        await ask(model, "make it 45")
        #expect(payments(model)[1].category == expected)
    }

    @Test func aCorrectionTheServerRefused() async {
        let (model, api, _) = start(
            .success(chatAnswer(payments: [proposal()])),
            .success(chatAnswer(payments: [proposal(amount: "45.00", replaces: "Dinner")])))
        await ask(model, "dinner 42.50")
        api.answer = .failure(.unreachable)
        await model.add(payments(model)[0].id)
        await ask(model, "make it 45")
        api.answer = .success(FormAnswer(result: .changed))
        await model.add(payments(model)[1].id)
        #expect(payments(model)[1].notice == "Already saved, without this correction. Tap it to change it.")
    }

    @Test func pickingACategoryClearsTheRequestForOne() async {
        let (model, api, _) = start(.success(chatAnswer(payments: [proposal()])))
        await ask(model, "dinner 42.50")
        let id = payments(model)[0].id
        api.answer = .failure(.unreachable)
        await model.add(id)
        let unsure = payments(model)[0].notice
        api.answer = .success(FormAnswer(result: .invalid, errors: ["category": "Pick a category"]))
        await model.add(id)
        #expect(payments(model)[0].notice == "Pick a category")
        model.pick("Travel", for: id)
        #expect(payments(model)[0].notice == unsure)
    }
}
