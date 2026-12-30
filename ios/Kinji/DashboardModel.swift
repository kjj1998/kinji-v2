import Foundation
import Observation

/// One month's spending. Only in memory.
@MainActor @Observable final class DashboardModel {
    /// nil until the server says which month it is.
    private(set) var month: Month?
    /// nil while another month loads.
    private(set) var page: DashboardPage?
    private(set) var isLoading = false
    private(set) var notice: Notice?
    /// The day of the week whose payments are listed.
    private(set) var day: String?

    private let session: Session
    private var months: [Month] = []
    // Showing the current month, so it moves on when a new one starts.
    private var isCurrent = true
    // The last one the server called current.
    private var currentMonth: Month?
    // Only the newest request may change the screen.
    private var lastLoad = 0

    init(session: Session) { self.session = session }

    func load() async {
        guard let token = session.token else { return }
        lastLoad += 1
        let number = lastLoad
        isLoading = true
        do {
            let page = try await session.api.dashboard(token: token, month: isCurrent ? nil : month?.text)
            guard number == lastLoad else { return }
            self.page = page
            month = page.month
            months = page.months
            isCurrent = page.isCurrent
            if isCurrent { currentMonth = month }
            if page.week?.days.contains(where: { $0.day == day && !$0.payments.isEmpty }) != true { day = nil }
            notice = nil
        } catch {
            guard number == lastLoad else { return }
            if error as? APIError == .signedOut {
                session.expire(token)
            } else {
                notice = .unreachable
                isCurrent = month == currentMonth
            }
        }
        isLoading = false
    }

    func canShow(_ month: Month) -> Bool { month.isReachable(from: self.month, in: months) }

    func show(_ month: Month) async {
        guard canShow(month) else { return }
        if month != self.month {
            self.month = month
            isCurrent = false
            page = nil
            day = nil
            notice = nil
        }
        await load()
    }

    /// Lists the day's payments, or closes the list.
    func toggle(_ day: String) { self.day = self.day == day ? nil : day }
}
