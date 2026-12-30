import SwiftUI

/// The sheet that adds or edits one payment.
struct TransactionFormView: View {
    @Bindable var model: TransactionFormModel
    let onClose: (TransactionFormModel) -> Void
    @State private var isPicking = false
    @State private var isDeleting = false
    @State private var isDiscarding = false
    @State private var isClosed = false

    var body: some View {
        NavigationStack {
            ScrollViewReader { scroll in
                ScrollView {
                    VStack(alignment: .leading, spacing: 14) { fields }
                        .padding(.horizontal, 20)
                        .padding(.vertical, 12)
                        .id("top")
                }
                .onChange(of: model.notice) { _, notice in
                    guard let notice else { return }
                    withAnimation { scroll.scrollTo("top", anchor: .top) }
                    AccessibilityNotification.Announcement(notice).post()
                }
                .onChange(of: model.errors) { old, errors in
                    guard errors.count > old.count, let first = Self.order.first(where: { errors[$0] != nil })
                    else { return }
                    withAnimation { scroll.scrollTo(first, anchor: .center) }
                    AccessibilityNotification.Announcement(errors[first] ?? "").post()
                }
            }
            .disabled(model.pending != nil)
            .scrollDismissesKeyboard(.interactively)
            .background(.mist)
            .navigationTitle(model.canDelete ? "Edit" : "Add")
            .toolbarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel", action: close).disabled(model.pending != nil)
                }
                ToolbarItem(placement: .confirmationAction) {
                    if model.pending == .save {
                        ProgressView().accessibilityLabel("Saving")
                    } else {
                        Button(model.canDelete ? "Save" : "Add") { Task { await model.save() } }
                            .fontWeight(.semibold)
                            .disabled(model.pending != nil)
                    }
                }
            }
        }
        .foregroundStyle(.indigoInk)
        .tint(.goldInk)
        .interactiveDismissDisabled(model.isChanged || model.pending != nil)
        .background(DismissAttempt(onAttempt: close))
        .onChange(of: model.outcome) { if model.outcome != nil { finish() } }
        // A swipe down with nothing to lose.
        .onDisappear(perform: finish)
        .sheet(isPresented: $isPicking) {
            CategoryPicker(categories: model.categories, selected: model.form.category, suggested: nil) {
                model.form.category = $0
            }
        }
        .alert("Delete this transaction?", isPresented: $isDeleting, presenting: model.payment) { _ in
            Button("Delete", role: .destructive) { Task { await model.delete() } }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("\(displayName($0)), \(signedAmount($0)). This can’t be undone.")
        }
        .alert("Discard your changes?", isPresented: $isDiscarding) {
            Button("Discard", role: .destructive, action: finish)
            Button("Keep editing", role: .cancel) {}
        } message: {
            Text(model.isUnsure ? "Your last try may have gone through." : "They haven’t been saved.")
        }
    }

    private static let order = ["merchant", "category", "direction", "amount", "occurredAt", "notes"]

    private func close() {
        guard model.pending == nil else { return }
        if model.isChanged { isDiscarding = true } else { finish() }
    }

    private func finish() {
        guard !isClosed else { return }
        isClosed = true
        onClose(model)
    }

    @ViewBuilder private var fields: some View {
        if let notice = model.notice {
            Text(notice)
                .font(.kinji(15)).foregroundStyle(.white)
                .padding(16)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(.indigoInk, in: .rect(cornerRadius: 14))
        }
        field("merchant", "Merchant") {
            TextField("Merchant", text: $model.form.merchant, prompt: Text(merchantPrompt))
                .autocorrectionDisabled()
        }
        field("category", "Category") {
            Button { isPicking = true } label: {
                HStack {
                    Text(model.form.category.isEmpty ? "Pick a category" : model.form.category)
                        .foregroundStyle(model.form.category.isEmpty ? .slate : .indigoInk)
                        .multilineTextAlignment(.leading)
                    Spacer()
                    Image(systemName: "chevron.down").font(.footnote.weight(.semibold)).foregroundStyle(.slate)
                }
                .frame(minHeight: 48)
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .accessibilityValue(model.form.category.isEmpty ? "None" : model.form.category)
        }
        VStack(alignment: .leading, spacing: 5) {
            Picker("Direction", selection: $model.form.direction) {
                Text("Money out").tag("outflow")
                Text("Money in").tag("inflow")
            }
            .pickerStyle(.segmented)
            .controlSize(.large)
            message("direction")
        }
        .id("direction")
        field("amount", amountLabel) {
            TextField(amountLabel, text: $model.form.amount, prompt: Text("0.00"))
                .keyboardType(.decimalPad)
        }
        field("occurredAt", "Date and time") {
            DatePicker("Date and time", selection: $model.date)
                .labelsHidden()
                .environment(\.timeZone, singapore)
                .frame(maxWidth: .infinity, minHeight: 48, alignment: .leading)
        }
        field("notes", "Notes") {
            TextField("Notes", text: $model.form.notes, prompt: Text("Optional"), axis: .vertical)
                .lineLimit(1...6)
                .padding(.vertical, 12)
        }
        if let label = model.rememberLabel {
            Toggle(isOn: $model.remember) { Text(label).font(.kinji(15)) }.tint(.tokiwa)
        }
        if model.canDelete {
            Button(role: .destructive) { isDeleting = true } label: {
                Group {
                    if model.pending == .delete {
                        ProgressView().accessibilityLabel("Deleting")
                    } else {
                        Text("Delete transaction").font(.kinji(17, .semibold)).foregroundStyle(.beni)
                    }
                }
                .frame(maxWidth: .infinity, minHeight: 48)
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
        }
    }

    private var merchantPrompt: String {
        model.canDelete ? model.payment?.merchantRaw ?? "Unknown merchant" : "Optional"
    }

    private var amountLabel: String {
        guard let currency = model.payment?.currency, currency != "SGD" else { return "Amount ($)" }
        return "Amount (\(currency))"
    }

    private func field(_ name: String, _ label: String, @ViewBuilder _ input: () -> some View) -> some View {
        VStack(alignment: .leading, spacing: 5) {
            Text(label).font(.kinji(15, .semibold)).accessibilityHidden(true)
            input()
                .font(.kinji(17))
                .accessibilityLabel(label)
                .padding(.horizontal, 14)
                .frame(minHeight: 48)
                .background(.white, in: .rect(cornerRadius: 12))
                .overlay {
                    if model.errors[name] != nil {
                        RoundedRectangle(cornerRadius: 12).stroke(.beni, lineWidth: 2)
                    }
                }
            message(name)
        }
        .id(name)
    }

    @ViewBuilder private func message(_ name: String) -> some View {
        if let error = model.errors[name] {
            Text(error).font(.kinji(15, .semibold)).foregroundStyle(.beni)
        }
    }
}

/// Runs `onAttempt` when someone swipes down a sheet that can't be dismissed. SwiftUI has no way to
/// ask for this, so it listens in on the sheet's UIKit delegate, and passes everything else through.
private struct DismissAttempt: UIViewControllerRepresentable {
    let onAttempt: () -> Void

    func makeUIViewController(context: Context) -> Controller { Controller() }
    func updateUIViewController(_ controller: Controller, context: Context) {
        controller.listener.onAttempt = onAttempt
        controller.attach()
    }

    final class Controller: UIViewController {
        let listener = Listener()

        override func viewDidAppear(_ animated: Bool) {
            super.viewDidAppear(animated)
            attach()
        }

        func attach() {
            var top: UIViewController = self
            while let parent = top.parent { top = parent }
            guard let sheet = top.presentationController, sheet.delegate !== listener else { return }
            listener.original = sheet.delegate
            sheet.delegate = listener
        }
    }

    final class Listener: NSObject, UIAdaptivePresentationControllerDelegate {
        var onAttempt: () -> Void = {}
        // UIKit only asks on the main thread.
        nonisolated(unsafe) weak var original: (any UIAdaptivePresentationControllerDelegate)?

        func presentationControllerDidAttemptToDismiss(_ controller: UIPresentationController) {
            onAttempt()
        }

        override func responds(to selector: Selector!) -> Bool {
            super.responds(to: selector) || original?.responds(to: selector) == true
        }

        override func forwardingTarget(for selector: Selector!) -> Any? {
            original?.responds(to: selector) == true ? original : super.forwardingTarget(for: selector)
        }
    }
}
