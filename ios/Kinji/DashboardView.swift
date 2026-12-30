import SwiftUI

/// One month's spending, from the server's figures.
struct DashboardView: View {
    let model: DashboardModel
    let onLogOut: () -> Void
    let onReview: () -> Void
    /// Opens a month in Transactions, perhaps with one category.
    let onOpen: (Month, String?) -> Void
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    Text("Dashboard")
                        .font(.kinji(32, .bold, relativeTo: .largeTitle)).tracking(-0.6)
                        .accessibilityAddTraits(.isHeader)
                        .padding(.horizontal, 4)
                    if let month = model.month {
                        MonthBar(month: month, canShow: model.canShow, onShow: model.show)
                    }
                    if let page = model.page {
                        panels(page)
                    } else if model.isLoading {
                        ProgressView().accessibilityLabel("Loading").frame(maxWidth: .infinity).padding(.top, 130)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 16)
                .padding(.bottom, 24)
            }
            .safeAreaInset(edge: .bottom) {
                NoticeBanner(notice: model.notice, onRetry: model.load, onDismiss: {})
            }
            // Its own task: SwiftUI cancels a refresh when the screen redraws.
            .refreshable { await Task { await model.load() }.value }
            .background(.mist)
            .toolbarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .topBarTrailing) { AppMenu(onLogOut: onLogOut) } }
        }
    }

    @ViewBuilder private func panels(_ page: DashboardPage) -> some View {
        summary(page)
        if page.uncategorized.count > 0 { needCategory(page) }
        if !page.figures.isEmpty { figures(page.figures) }
        if !page.categories.isEmpty { categories(page) }
        if let week = page.week { WeekPanel(week: week, chosen: model.day, onTap: model.toggle) }
        if !page.trend.isEmpty { trend(page) }
        if !page.changes.isEmpty {
            Panel(title: "Biggest changes", note: page.comparedWith) {
                Rows(page.changes) { change in
                    TextRow(title: change.name, note: change.note, amount: change.amount, color: color(change.tone))
                }
            }
        }
        if !page.otherCurrencies.isEmpty {
            Panel(title: "Other currencies", note: "Not in the totals above") {
                Rows(page.otherCurrencies) { TextRow(title: $0.currency, note: $0.note, amount: $0.amount) }
            }
        }
    }

    private func color(_ tone: String?) -> Color {
        switch tone {
        case "good": .tokiwaInk
        case "bad": .beniInk
        default: .indigoInk
        }
    }

    // MARK: Summary

    private func summary(_ page: DashboardPage) -> some View {
        let words = page.headline
        return VStack(alignment: .leading, spacing: 7) {
            Text(
                "\(words.before)\(Text(words.amount ?? "").font(.kinji(25, .bold, relativeTo: .title2)))\(words.after)"
            )
            .font(.kinji(25, relativeTo: .title2)).tracking(-0.3)
            Text(page.comparison).font(.kinji(16)).foregroundStyle(.slate)
        }
        .accessibilityElement(children: .combine)
        .padding(.horizontal, 4)
        .padding(.vertical, 2)
    }

    private func needCategory(_ page: DashboardPage) -> some View {
        let count = page.uncategorized.count
        let inReview = page.uncategorized.allInReview
        return Button {
            if inReview { onReview() } else { onOpen(page.month, nil) }
        } label: {
            VStack(alignment: .leading, spacing: 5) {
                Text(
                    count == 1
                        ? "1 payment needs a category. It isn’t in the totals yet."
                        : "\(count) payments need a category. They aren’t in the totals yet.")
                Text(
                    inReview
                        ? (count == 1 ? "Review it" : "Review them")
                        : (count == 1 ? "Find it in Transactions" : "Find them in Transactions")
                )
                .font(.kinji(15, .semibold)).underline()
            }
            .font(.kinji(15))
            .multilineTextAlignment(.leading)
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(.beniSoft, in: .rect(cornerRadius: 14))
        }
        .buttonStyle(.plain)
    }

    // MARK: Figures

    @ViewBuilder private func figures(_ figures: [DashboardPage.Figure]) -> some View {
        Group {
            if typeSize.isAccessibilitySize {
                VStack(alignment: .leading, spacing: 14) {
                    ForEach(figures, id: \.label) { figure($0) }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 16)
            } else {
                HStack(alignment: .top, spacing: 0) {
                    ForEach(figures, id: \.label) { item in
                        if item.label != figures.first?.label { Divider().overlay(.line) }
                        figure(item)
                            .padding(.horizontal, 13)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
                .fixedSize(horizontal: false, vertical: true)
            }
        }
        .padding(.vertical, 14)
        .background(.white, in: .rect(cornerRadius: 18))
    }

    private func figure(_ figure: DashboardPage.Figure) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(figure.label).font(.kinji(14)).foregroundStyle(.slate).lineLimit(1).minimumScaleFactor(0.8)
            Text(figure.value).font(.kinji(18, .semibold)).lineLimit(1).minimumScaleFactor(0.5)
            if let badge = figure.badge {
                Text(badge.text)
                    .font(.kinji(13, .semibold))
                    .foregroundStyle(color(badge.tone))
                    .padding(.horizontal, 7)
                    .padding(.vertical, 2)
                    .background(
                        badge.tone == "good" ? .tokiwaSoft : badge.tone == "bad" ? .beniSoft : .line,
                        in: .rect(cornerRadius: 8)
                    )
                    .accessibilityLabel(
                        badge.text.replacingOccurrences(of: "↑", with: "up")
                            .replacingOccurrences(of: "↓", with: "down"))
            }
        }
        .accessibilityElement(children: .combine)
    }

    // MARK: Categories

    private func categories(_ page: DashboardPage) -> some View {
        let largest = page.categories.map(\.cents).max() ?? 1
        return Panel(title: "Spending by category", note: "Top 5") {
            Rows(page.categories) { category in
                Button { onOpen(page.month, category.name) } label: {
                    VStack(alignment: .leading, spacing: 6) {
                        NameAndAmount(name: category.name, amount: category.amount)
                        GeometryReader { space in
                            Bar(fill: category == page.categories.first ? .gold : .barMuted, isSideways: true)
                                .frame(width: max(2, space.size.width * share(category.cents, of: largest)))
                        }
                        .frame(height: 8)
                    }
                    .padding(.vertical, 9)
                    .frame(minHeight: 44)
                    .contentShape(.rect)
                }
                .buttonStyle(.plain)
                .accessibilityHint("Shows these payments")
            }
        }
    }

    // MARK: Trend

    private func trend(_ page: DashboardPage) -> some View {
        let largest = page.trend.map(\.cents).max() ?? 1
        return Panel(title: "Monthly trend", note: "Total spent") {
            Columns(items: page.trend) { total in
                let isShown = total.month == page.month
                let isPartial = isShown && page.isCurrent
                Column(
                    name: String(total.month.name.prefix(3)), amount: total.amount,
                    share: share(total.cents, of: largest), isChosen: isShown, isPartial: isPartial,
                    label: "\(total.month.title), \(total.amount) spent\(isPartial ? " so far" : "")",
                    isEnabled: !isShown && model.canShow(total.month)
                ) { Task { await model.show(total.month) } }
            }
        }
    }
}

// MARK: The week

private struct WeekPanel: View {
    let week: DashboardPage.Week
    let chosen: String?
    let onTap: (String) -> Void

    var body: some View {
        let largest = max(1, week.days.map(\.cents).max() ?? 1)
        Panel(title: week.title, note: "Money out, \(week.range)") {
            Text(week.total).font(.kinji(23, .semibold, relativeTo: .title2)).padding(.top, 2)
            Columns(items: week.days) { day in
                Column(
                    name: day.weekday, amount: day.amount, share: share(day.cents, of: largest),
                    isChosen: day.day == chosen, isPartial: false, label: day.label, isEnabled: !day.payments.isEmpty
                ) { onTap(day.day) }
            }
            if let day = week.days.first(where: { $0.day == chosen }) {
                Divider().overlay(.line).padding(.top, 10)
                Rows(Array(day.payments.enumerated()).map(Listed.init)) { row in
                    TextRow(
                        title: row.payment.name, note: "\(day.weekday), \(row.payment.time)",
                        alert: row.payment.needsReview ? "Needs review" : nil, amount: row.payment.amount,
                        color: row.payment.inflow ? .tokiwaInk : .indigoInk)
                }
            }
        }
    }

    // Two payments can be identical.
    private struct Listed: Equatable {
        let index: Int
        let payment: DashboardPage.DayPayment
    }
}

// MARK: Pieces

private func share(_ cents: Int, of largest: Int) -> CGFloat {
    largest > 0 ? CGFloat(max(0, cents)) / CGFloat(largest) : 0
}

private struct Panel<Content: View>: View {
    let title: String
    let note: String
    @ViewBuilder let content: Content

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ViewThatFits(in: .horizontal) {
                HStack(alignment: .firstTextBaseline, spacing: 10) { heading; Spacer(minLength: 0); small }
                VStack(alignment: .leading, spacing: 2) { heading; small }
            }
            content
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, 16)
        .padding(.vertical, 14)
        .background(.white, in: .rect(cornerRadius: 18))
    }

    private var heading: some View {
        Text(title).font(.kinji(17, .semibold)).accessibilityAddTraits(.isHeader)
    }
    private var small: some View { Text(note).font(.kinji(14)).foregroundStyle(.slate) }
}

/// Lines with a rule between them.
private struct Rows<Item, Row: View>: View {
    let items: [Item]
    @ViewBuilder let row: (Item) -> Row

    init(_ items: [Item], @ViewBuilder row: @escaping (Item) -> Row) {
        self.items = items
        self.row = row
    }

    var body: some View {
        ForEach(items.indices, id: \.self) { index in
            if index > 0 { Divider().overlay(.line) }
            row(items[index])
        }
    }
}

/// Side by side, or one above the other when the text is too large for that.
private struct NameAndAmount: View {
    let name: String
    let amount: String

    var body: some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: 10) { Text(name); Spacer(minLength: 0); value }
            VStack(alignment: .leading, spacing: 2) { Text(name); value }
        }
        .font(.kinji(16))
        .multilineTextAlignment(.leading)
    }

    private var value: some View { Text(amount).font(.kinji(16, .semibold)) }
}

private struct TextRow: View {
    let title: String
    let note: String
    var alert: String?
    let amount: String
    var color = Color.indigoInk

    var body: some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: 10) {
                words.frame(minWidth: 150, idealWidth: 150, maxWidth: .infinity, alignment: .leading)
                value.fixedSize()
            }
            VStack(alignment: .leading, spacing: 2) { words; value.minimumScaleFactor(0.5) }
        }
        .padding(.vertical, 9)
        .accessibilityElement(children: .combine)
    }

    private var words: some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(title).font(.kinji(16))
            Text(note).font(.kinji(14)).foregroundStyle(.slate)
            if let alert { Text(alert).font(.kinji(14, .semibold)).foregroundStyle(.beni) }
        }
    }
    private var value: some View {
        Text(amount).font(.kinji(16, .semibold)).foregroundStyle(color).lineLimit(1)
    }
}

/// A bar chart. At the largest text sizes, a list.
private struct Columns<Item, Content: View>: View {
    let items: [Item]
    @ViewBuilder let column: (Item) -> Content
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        Group {
            if typeSize.isAccessibilitySize {
                VStack(spacing: 0) { Rows(items, row: column) }
            } else {
                HStack(alignment: .bottom, spacing: 0) {
                    ForEach(items.indices, id: \.self) { column(items[$0]) }
                }
                // Every column is as tall as the tallest, so a short bar is as easy to tap.
                .fixedSize(horizontal: false, vertical: true)
                // The bars reach the edges of the text above them.
                .padding(.horizontal, -4)
            }
        }
        .padding(.top, 10)
    }
}

private struct Column: View {
    let name: String
    let amount: String
    let share: CGFloat
    let isChosen: Bool
    let isPartial: Bool
    let label: String
    let isEnabled: Bool
    let onTap: () -> Void
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        Button(action: onTap) {
            if typeSize.isAccessibilitySize {
                NameAndAmount(name: isPartial ? "\(name) so far" : name, amount: amount)
                    .fontWeight(isChosen ? .bold : nil)
                    .padding(.vertical, 9)
                    .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                    .contentShape(.rect)
            } else {
                VStack(spacing: 4) {
                    Text(amount).lineLimit(1).minimumScaleFactor(0.5)
                    Bar(fill: isChosen ? .gold : .barMuted, isStriped: isPartial)
                        .frame(height: share > 0 ? max(2, 112 * share) : 0)
                    Text(name).lineLimit(1).minimumScaleFactor(0.7)
                }
                .font(.kinji(13, isChosen ? .semibold : .regular))
                .foregroundStyle(isChosen ? .indigoInk : .slate)
                .padding(.horizontal, 4)
                .frame(maxWidth: .infinity, minHeight: 44, maxHeight: .infinity, alignment: .bottom)
                .contentShape(.rect)
            }
        }
        // Not .disabled, which would grey it out.
        .allowsHitTesting(isEnabled)
        .buttonStyle(.plain)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(label)
        .accessibilityAddTraits(traits)
        .accessibilityAction { if isEnabled { onTap() } }
    }

    private var traits: AccessibilityTraits {
        switch (isEnabled, isChosen) {
        case (true, true): [.isButton, .isSelected]
        case (true, false): .isButton
        case (false, true): .isSelected
        case (false, false): []
        }
    }
}

private struct Bar: View {
    let fill: Color
    var isStriped = false
    var isSideways = false

    var body: some View {
        let shape = UnevenRoundedRectangle(
            topLeadingRadius: isSideways ? 0 : 4, bottomLeadingRadius: 0,
            bottomTrailingRadius: isSideways ? 4 : 0, topTrailingRadius: 4)
        shape.fill(fill).overlay {
            if isStriped {
                Canvas { context, size in
                    var stripes = Path()
                    for x in stride(from: -size.height, to: size.width, by: 10) {
                        stripes.move(to: CGPoint(x: x, y: size.height))
                        stripes.addLine(to: CGPoint(x: x + size.height, y: 0))
                    }
                    context.stroke(stripes, with: .color(.goldSoft), lineWidth: 4)
                }
                .clipShape(shape)
            }
        }
        .accessibilityHidden(true)
    }
}
