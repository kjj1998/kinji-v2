import Foundation
import Testing

@testable import Kinji

@MainActor struct TransactionFormModelTests {
    let api = FakeAPI([])
    let session: Session
    init() { session = Session(api: api, store: MemoryTokenStore("t")) }

    func edit(_ p: Payment = payment(), draft: Draft = Draft()) -> TransactionFormModel {
        TransactionFormModel(session: session, editing: p, draft: draft, categories: [])
    }
    func add(at now: String = "2026-12-30T16:05:30Z") -> TransactionFormModel {
        TransactionFormModel(session: session, addingAt: try! Date(now, strategy: .iso8601), categories: [])
    }

    @Test func aPaymentAsAForm() {
        let phone = NSTimeZone.default
        defer { NSTimeZone.default = phone }
        NSTimeZone.default = TimeZone(identifier: "America/Los_Angeles")!
        let model = edit(payment(merchant: nil, cents: 123_405, category: nil))
        #expect(
            model.form
                == TransactionForm(
                    merchant: "", category: "", amount: "1234.05", direction: "outflow",
                    occurredAt: "2026-12-12T08:41", notes: ""))
        #expect(!model.isChanged)
        #expect(edit(payment(cents: 0)).form.amount == "", "nothing to delete before typing")
    }

    @Test func aNewFormStartsAtNowInSingapore() {
        let model = add()
        #expect(model.form.occurredAt == "2026-12-31T00:05")
        #expect(model.form.direction == "outflow")
        #expect(!model.isChanged)
        #expect(!model.canDelete)
    }

    @Test func theDatePicker() throws {
        let model = add()
        model.date = try Date("2026-12-12T16:30:00Z", strategy: .iso8601)
        #expect(model.form.occurredAt == "2026-12-13T00:30")
        #expect(model.isChanged)
        #expect(model.date == (try Date("2026-12-12T16:30:00Z", strategy: .iso8601)))
    }

    @Test func aChangeUndoneIsNoChange() {
        let model = edit()
        model.form.merchant = "COS"
        #expect(model.isChanged)
        model.form.merchant = "Toast Box"
        #expect(!model.isChanged)
    }

    @Test func aDraftFromTheReviewCardIsCarriedIn() {
        let model = edit(draft: Draft(category: "Travel", merchant: "TB", remember: true))
        #expect(model.form.merchant == "TB")
        #expect(model.form.category == "Travel")
        #expect(model.remember)
        #expect(model.isChanged)
    }

    @Test func remembering() {
        let model = edit()
        #expect(model.rememberLabel == nil)
        model.form.amount = "5"
        #expect(model.rememberLabel == nil)
        model.form.category = "Travel"
        #expect(model.rememberLabel == "Use this category for future payments from TOAST BOX SG")
        model.form.merchant = "TB"
        #expect(model.rememberLabel == "Use this name and category for future payments from TOAST BOX SG")
        model.form.category = ""
        #expect(model.rememberLabel == nil)
        let grab = edit(payment(canRemember: false))
        grab.form.category = "Travel"
        #expect(grab.rememberLabel == nil)
    }

    @Test func savingAnEdit() async {
        let model = edit()
        model.form.category = "Travel"
        model.remember = true
        await model.save()
        #expect(api.sent == ["edit p1 v1"])
        #expect(api.forms.first?.category == "Travel")
        #expect(api.remembered == [true])
        #expect(model.outcome == .saved(addedIn: nil))
    }

    @Test func rememberIsNotSentOnceItIsHidden() async {
        let model = edit()
        model.form.category = "Travel"
        model.remember = true
        model.form.category = "Food"
        await model.save()
        #expect(api.remembered == [false])
    }

    @Test func addingSaysWhichMonth() async {
        let model = add()
        model.form.amount = "5"
        await model.save()
        #expect(api.sent == ["add"])
        #expect(model.outcome == .saved(addedIn: Month("2026-12")))
    }

    @Test func tryingAgainSendsTheSameID() async {
        let model = add()
        api.answer = .failure(.unreachable)
        await model.save()
        #expect(model.notice == "Couldn’t confirm that this saved. Try again: it won’t be added twice.")
        #expect(model.outcome == nil)
        #expect(model.mayHaveSaved)
        api.answer = .success(FormAnswer(result: .saved))
        await model.save()
        #expect(api.ids.count == 2)
        #expect(Set(api.ids).count == 1)
        #expect(model.notice == nil)
        #expect(add().newID != model.newID)
    }

    @Test func aSecondTapWhileSavingSendsNothing() async {
        let model = edit()
        let gate = Gate()
        api.beforeResult = { await gate.wait() }
        let first = Task { await model.save() }
        await gate.reached()
        #expect(model.pending == .save)
        await model.save()
        await model.delete()
        gate.open()
        await first.value
        #expect(api.sent == ["edit p1 v1"])
        await model.save()
        #expect(api.sent == ["edit p1 v1"], "already done")
    }

    @Test func fieldErrorsGoAwayAsTheFieldChanges() async {
        let model = edit()
        api.answer = .success(
            FormAnswer(result: .invalid, errors: ["amount": "Enter an amount", "category": "Pick a category"]))
        await model.save()
        #expect(model.errors.count == 2)
        #expect(model.outcome == nil)
        model.form.amount = "5"
        #expect(model.errors == ["category": "Pick a category"])
    }

    @Test func changedSomewhereElse() async {
        let model = edit()
        model.form.merchant = "Mine"
        api.answer = .success(FormAnswer(result: .changed))
        api.latest = .success(payment(version: "v9", merchant: "Theirs"))
        await model.save()
        #expect(model.form.merchant == "Theirs")
        #expect(!model.isChanged)
        #expect(model.notice == "This changed somewhere else. Here’s the latest version.")
        #expect(model.mayHaveSaved, "the list is out of date")
        api.answer = .success(FormAnswer(result: .saved))
        await model.save()
        #expect(api.sent.last == "edit p1 v9")
    }

    @Test func aLostAnswerThenAnotherTry() async {
        let model = edit()
        model.form.merchant = "Mine"
        api.answer = .failure(.unreachable)
        await model.save()
        #expect(model.notice == "Couldn’t save this. Check your connection, then try again.")
        #expect(model.form.merchant == "Mine")
        api.answer = .success(FormAnswer(result: .changed))
        api.latest = .success(payment(version: "v2", merchant: "Mine"))
        await model.save()
        #expect(model.notice == "Your last try may have gone through. Here’s the latest version.")
    }

    @Test func aLostAnswerIsRememberedThroughAFieldError() async {
        let model = edit()
        api.answer = .failure(.unreachable)
        await model.save()
        #expect(model.isUnsure)
        api.answer = .success(FormAnswer(result: .invalid, errors: ["amount": "Enter an amount"]))
        await model.save()
        api.answer = .success(FormAnswer(result: .changed))
        api.latest = .success(payment(version: "v2"))
        await model.save()
        #expect(model.notice == "Your last try may have gone through. Here’s the latest version.")
        #expect(!model.isUnsure, "the latest version is on screen")
    }

    // The server said this one wasn't saved. Only fetching the latest version failed.
    @Test func aRefusedSaveIsNotALostAnswer() async {
        let model = edit()
        api.answer = .success(FormAnswer(result: .changed))
        api.latest = .failure(.unreachable)
        await model.save()
        #expect(!model.isUnsure)
        #expect(model.mayHaveSaved, "the list is out of date")
        api.latest = .success(payment(version: "v9"))
        await model.save()
        #expect(model.notice == "This changed somewhere else. Here’s the latest version.")
    }

    @Test func deletedSomewhereElse() async {
        for answer in [FormResult.gone, .changed] {
            let model = edit()
            api.answer = .success(FormAnswer(result: answer))
            api.latest = .success(nil)
            await model.save()
            #expect(model.outcome == .gone)
        }
    }

    @Test func anAnswerFromANewerServerIsNotSaved() async {
        let model = edit()
        api.answer = .success(FormAnswer(result: .unknown))
        await model.save()
        #expect(model.outcome == nil)
        #expect(model.notice == "Not saved.")
    }

    @Test func deleting() async {
        for result in [FormResult.deleted, .gone] {
            let model = edit()
            api.deleted = .success(result)
            await model.delete()
            #expect(model.outcome == .deleted)
        }
        #expect(api.sent == ["delete p1 v1", "delete p1 v1"])
        let model = edit()
        api.deleted = .failure(.unreachable)
        await model.delete()
        #expect(model.notice == "Couldn’t delete this. Check your connection, then try again.")
        api.deleted = .success(.changed)
        api.latest = .success(payment(version: "v9"))
        await model.delete()
        #expect(model.outcome == nil)
        #expect(model.pending == nil)
    }

    @Test func anExpiredLogin() async {
        api.answer = .failure(.signedOut)
        await edit().save()
        #expect(!session.isSignedIn)
    }

    // A phone set to a region that writes 12,30 has a comma on its number pad.
    @Test func decimalCommas() {
        #expect(amountText("12,30", decimalSeparator: ",") == "12.30")
        #expect(amountText("1.234,5", decimalSeparator: ",") == "1234.5")
        // An amount the form filled in, not typed over.
        #expect(amountText("1234.05", decimalSeparator: ",") == "1234.05")
        #expect(amountText("1,234.5", decimalSeparator: ".") == "1,234.5")
    }
}
