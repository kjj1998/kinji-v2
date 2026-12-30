import SwiftUI

struct CategoryPicker: View {
    let categories: [Category]
    let selected: String?
    let suggested: String?
    let onPick: (String) -> Void
    @State private var search = ""
    @Environment(\.dismiss) private var dismiss

    private var shown: [Category] {
        let text = search.trimmingCharacters(in: .whitespaces)
        return text.isEmpty ? categories : categories.filter { $0.name.localizedStandardContains(text) }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text("Category")
                .font(.kinji(20, .semibold, relativeTo: .title3))
                .accessibilityAddTraits(.isHeader)
                .padding(.bottom, 10)
            TextField("Search", text: $search)
                .font(.kinji(17))
                .autocorrectionDisabled()
                .submitLabel(.done)
                .padding(.horizontal, 14)
                .frame(minHeight: 44)
                .background(.mist, in: .rect(cornerRadius: 12))
            ScrollView {
                LazyVStack(spacing: 0) {
                    ForEach(shown) { row($0.name) }
                    if shown.isEmpty {
                        Text("No category matches.").font(.kinji(17)).foregroundStyle(.slate).padding(.top, 24)
                    }
                }
            }
            .scrollDismissesKeyboard(.immediately)
        }
        .padding(.horizontal, 20)
        .padding(.top, 28)
        .foregroundStyle(.indigoInk)
        .presentationDetents([.fraction(0.75), .large])
        .presentationDragIndicator(.visible)
        .presentationBackground(.white)
    }

    private func row(_ name: String) -> some View {
        Button {
            onPick(name)
            dismiss()
        } label: {
            VStack(spacing: 0) {
                HStack {
                    Text(name).font(.kinji(17, name == selected ? .semibold : .regular))
                    Spacer()
                    if name == suggested {
                        Text("Suggested").font(.kinji(14, .semibold)).foregroundStyle(.goldInk)
                    }
                }
                .multilineTextAlignment(.leading)
                .padding(.vertical, 8)
                .frame(minHeight: 47)
                Divider().overlay(.line)
            }
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(name == selected ? .isSelected : [])
    }
}
