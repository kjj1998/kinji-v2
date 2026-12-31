import Foundation
import Observation

/// The transactions list: one month, perhaps one category, and the search. Only in memory.
@MainActor @Observable final class TransactionsModel {
    struct Section: Identifiable, Equatable {
        let id: String
        let title: String
        var payments: [Payment]
    }
    struct Found: Equatable {
        let sections: [Section]
        let more: Bool
    }

    /// nil until the server says which month it is.
    private(set) var month: Month?
    private(set) var category: String?
    private(set) var categories: [Category] = []
    /// Empty while another month or category loads.
    private(set) var sections: [Section] = []
    private(set) var isLoading = false
    /// What the list says at the bottom.
    var notice: Notice? { message.map(Notice.message) ?? (listFailed ? .unreachable : nil) }
    /// Whether `sections` is the month and category on screen.
    private(set) var hasLoaded = false
    var isEmpty: Bool { hasLoaded && sections.isEmpty }

    var isSearchOpen = false
    var searchText = ""
    /// nil until the first answer.
    private(set) var found: Found?
    private(set) var isSearching = false
    /// What the search says at the bottom.
    var searchNotice: Notice? { message.map(Notice.message) ?? (searchFailed ? .unreachable : nil) }

    private var message: String?
    // Apart, so a search can't hide that the list failed.
    private var listFailed = false
    private var searchFailed = false

    private let session: Session
    private let pause: Duration
    private let now: () -> Date
    private var months: [Month] = []
    // Showing the current month, so it moves on when a new one starts.
    private var isCurrent = true
    // Only the newest request of each kind may change the screen.
    private var lastLoad = 0
    private var lastSearch = 0

    init(
        session: Session, pause: Duration = .milliseconds(300), now: @escaping () -> Date = { .now }
    ) {
        self.now = now
        self.session = session
        self.pause = pause
    }

    func dismissNotice() { message = nil }
    func say(_ text: String) { message = text }

    // MARK: The list

    func load() async {
        guard let token = session.token else { return }
        lastLoad += 1
        let number = lastLoad
        isLoading = true
        do {
            let page = try await session.api.transactions(
                token: token, month: isCurrent ? nil : month?.text, category: category)
            guard number == lastLoad else { return }
            month = page.month
            isCurrent = isNow(page.month)
            months = page.months
            categories = page.categories
            sections = Self.group(page.payments) { paymentDay($0.occurredAt) }
            hasLoaded = true
            listFailed = false
        } catch {
            guard number == lastLoad else { return }
            listFailed = !signedOut(error, token)
            isCurrent = isCurrent || month.map(isNow) ?? true
        }
        isLoading = false
    }

    /// Whether it is this month in Singapore.
    private func isNow(_ month: Month) -> Bool { formTime(now()).hasPrefix(month.text) }

    func canShow(_ month: Month) -> Bool { month.isReachable(from: self.month, in: months) }

    func show(_ month: Month) async {
        guard canShow(month) else { return }
        isCurrent = false
        await show(month, category)
    }

    func filter(_ category: String?) async { await show(month, category) }

    private func show(_ month: Month?, _ category: String?) async {
        choose(month, category)
        await load()
    }

    /// Shows one month and category, with the search closed, the next time the list loads.
    func open(_ month: Month, _ category: String?) {
        isSearchOpen = false
        endSearch()
        // An answer on its way is for the old month.
        lastLoad += 1
        isCurrent = false
        choose(month, category)
    }

    private func choose(_ month: Month?, _ category: String?) {
        if month != self.month || category != self.category {
            self.month = month
            self.category = category
            sections = []
            hasLoaded = false
            listFailed = false
        }
    }

    /// Something was saved or deleted. `addedIn` is a new payment's month: go there, and show every
    /// category, so it can be seen.
    func changed(addedIn: Month?) async {
        if addedIn != nil { isCurrent = false }
        async let list: Void = addedIn == nil ? load() : show(addedIn, nil)
        async let results: Void = searchNow()
        _ = await (list, results)
    }

    // MARK: Search

    private var searchFor: String { searchText.trimmingCharacters(in: .whitespacesAndNewlines) }

    /// Searches every month once typing has paused.
    func search() async {
        lastSearch += 1
        let number = lastSearch
        guard searchFor.utf16.count >= 2 else { return clearResults() }
        try? await Task.sleep(for: pause)
        guard number == lastSearch else { return }
        await searchNow()
    }

    func endSearch() {
        lastSearch += 1
        searchText = ""
        clearResults()
    }

    private func clearResults() {
        found = nil
        isSearching = false
        searchFailed = false
    }

    private func searchNow() async {
        let text = String(searchFor.prefix(200))
        guard text.utf16.count >= 2, let token = session.token else { return }
        lastSearch += 1
        let number = lastSearch
        isSearching = true
        do {
            let page = try await session.api.search(token: token, text: text)
            guard number == lastSearch else { return }
            found = Found(
                sections: Self.group(page.payments) { Month(String(formTime($0.occurredAt).prefix(7)))?.title ?? "" },
                more: page.more)
            searchFailed = false
        } catch {
            guard number == lastSearch else { return }
            // Old results would look like the answer to the new text.
            found = nil
            searchFailed = !signedOut(error, token)
        }
        isSearching = false
    }

    // MARK: -

    /// Neighbours with the same title share a section. The payments are already in order.
    private static func group(_ payments: [Payment], by title: (Payment) -> String) -> [Section] {
        payments.reduce(into: []) { sections, payment in
            let title = title(payment)
            if sections.last?.title == title {
                sections[sections.count - 1].payments.append(payment)
            } else {
                sections.append(Section(id: title, title: title, payments: [payment]))
            }
        }
    }

    private func signedOut(_ error: any Error, _ token: String) -> Bool {
        guard error as? APIError == .signedOut else { return false }
        session.expire(token)
        return true
    }
}
