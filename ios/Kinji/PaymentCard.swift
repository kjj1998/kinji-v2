import SwiftUI

/// One payment waiting for review.
struct PaymentCard: View {
    let payment: Payment
    let model: ReviewModel
    let onEdit: () -> Void
    @State private var isPicking = false
    @State private var isNaming = false
    @FocusState private var nameFocused: Bool

    private var draft: Draft { model.draft(payment.id) }
    private var category: String? { draft.category ?? payment.category }
    private var isSaving: Bool { model.isSaving(payment.id) }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ViewThatFits(in: .horizontal) {
                HStack(alignment: .firstTextBaseline, spacing: 12) {
                    name.frame(minWidth: 130, maxWidth: .infinity, alignment: .leading)
                    amount
                }
                VStack(alignment: .leading, spacing: 4) { name; amount }
            }
            details.padding(.top, 2)
            categoryButton.padding(.top, 12)
            remember
            if let text = model.cardNotice(payment.id) {
                Text(text).font(.kinji(15, .semibold)).foregroundStyle(.beni).padding(.top, 10)
            }
            mainButton.padding(.top, 10)
            blocked
        }
        .disabled(isSaving)
        .padding(16)
        .background(.white, in: .rect(cornerRadius: 18))
        .accessibilityElement(children: .contain)
        .accessibilityLabel("\(displayName(payment)), \(signedAmount(payment))")
        .onChange(of: model.cardNotice(payment.id)) { _, text in
            if let text { AccessibilityNotification.Announcement(text).post() }
        }
        .sheet(isPresented: $isPicking) {
            CategoryPicker(
                categories: model.categories, selected: category, suggested: payment.category
            ) { model.pick($0, for: payment.id) }
        }
    }

    @ViewBuilder private var name: some View {
        if isNaming {
            NameField(text: nameText)
                .focused($nameFocused)
                .onAppear { nameFocused = true }
                .onChange(of: nameFocused) { _, focused in if !focused { stopNaming() } }
        } else {
            let shown = changedMerchant(payment, draft) ?? merchantName(payment)
            Button { isNaming = true } label: {
                VStack(alignment: .leading, spacing: 1) {
                    HStack(alignment: .firstTextBaseline, spacing: 7) {
                        Text(shown ?? "Unknown merchant")
                            .font(.kinji(19, .semibold, relativeTo: .headline))
                            .multilineTextAlignment(.leading)
                        if shown != nil {
                            Image(systemName: "pencil").font(.footnote).foregroundStyle(.slateLight)
                        }
                    }
                    if shown == nil {
                        Text("Add a name").font(.kinji(15)).underline().foregroundStyle(.goldInk)
                    }
                }
                .frame(minHeight: 44)
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            // The 44-point tap area is taller than the text; don't let it push the card apart.
            .padding(.vertical, shown == nil ? 0 : -6)
            .accessibilityLabel(shown ?? "Unknown merchant")
            .accessibilityHint(shown == nil ? "Adds a name" : "Changes the name")
        }
    }

    private var nameText: Binding<String> {
        Binding(
            get: { draft.merchant ?? merchantName(payment) ?? "" },
            set: { model.rename($0, for: payment.id) })
    }

    private func stopNaming() {
        isNaming = false
        // An emptied or unchanged name is no change.
        if changedMerchant(payment, draft) == nil { model.rename(nil, for: payment.id) }
    }

    private var amount: some View {
        Text(signedAmount(payment))
            .font(.kinji(19, .semibold, relativeTo: .headline))
            .foregroundStyle(payment.direction == .inflow ? .tokiwa : .indigoInk)
            .fixedSize()
    }

    private var details: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text([paymentDate(payment.occurredAt), payment.card].compactMap(\.self).joined(separator: " · "))
            if let notes = payment.notes?.trimmingCharacters(in: .whitespacesAndNewlines), !notes.isEmpty {
                Text(notes)
            }
            if let suggestion = suggestion(payment) {
                Text(suggestion)
            } else {
                Text("Needs category").font(.kinji(15, .semibold)).foregroundStyle(.beni)
            }
        }
        .font(.kinji(15))
        .foregroundStyle(.slate)
    }

    private var categoryButton: some View {
        Button { isPicking = true } label: {
            ViewThatFits(in: .horizontal) {
                HStack { Text("Category").foregroundStyle(.slate); Spacer(minLength: 12); picked }
                VStack(alignment: .leading) { Text("Category").foregroundStyle(.slate); picked }
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .font(.kinji(17))
            .padding(.horizontal, 14)
            .padding(.vertical, 10)
            .frame(minHeight: 46)
            .background(.mist, in: .rect(cornerRadius: 12))
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityLabel("Category")
        .accessibilityValue(category ?? "None")
    }

    private var picked: some View {
        HStack(spacing: 8) {
            Text(category ?? "Pick one").font(.kinji(17, .semibold))
            Image(systemName: "chevron.down").font(.footnote.weight(.semibold)).foregroundStyle(.slate)
        }
    }

    @ViewBuilder private var remember: some View {
        if let label = rememberLabel(payment, draft) {
            Toggle(isOn: Binding(get: { draft.remember }, set: { model.remember($0, for: payment.id) })) {
                Text(label).font(.kinji(15))
            }
            .tint(.tokiwa)
            .padding(.top, 12)
        }
    }

    private var mainButton: some View {
        let action = mainAction(payment, draft)
        let label = if case .save(let label) = action { label } else { "Approve" }
        return Button {
            nameFocused = false
            Task { await model.submit(payment.id) }
        } label: {
            if isSaving {
                ProgressView().tint(.indigoInk).accessibilityLabel("Saving")
            } else {
                Text(label)
            }
        }
        .buttonStyle(MainButtonStyle())
        .disabled(isBlocked(action))
    }

    private func isBlocked(_ action: MainAction) -> Bool {
        if case .blocked = action { true } else { false }
    }

    @ViewBuilder private var blocked: some View {
        if case .blocked(let reason) = mainAction(payment, draft) {
            switch reason {
            case .noCategory:
                Text("Pick a category first.").font(.kinji(15)).foregroundStyle(.slate).padding(.top, 8)
            case .noAmount:
                Button(action: onEdit) {
                    Text("No amount. \(Text("Add it").underline().foregroundStyle(.goldInk))")
                        .font(.kinji(15))
                        .foregroundStyle(.slate)
                        .multilineTextAlignment(.leading)
                        .frame(minHeight: 44)
                        .contentShape(.rect)
                }
                .buttonStyle(.plain)
            }
        }
    }
}

struct NameField: View {
    @Binding var text: String

    var body: some View {
        TextField("Merchant name", text: $text)
            .font(.kinji(19, .semibold, relativeTo: .headline))
            .submitLabel(.done)
            .autocorrectionDisabled()
            .padding(.horizontal, 11)
            // A fixed ideal width: the card picks its layout by width, and a field that grew with its
            // text would switch the layout, and close itself, while you type.
            .frame(minWidth: 130, idealWidth: 130, maxWidth: .infinity, minHeight: 44)
            .overlay(RoundedRectangle(cornerRadius: 10).stroke(.gold, lineWidth: 2))
    }
}
