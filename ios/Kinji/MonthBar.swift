import SwiftUI

/// The month on screen, with arrows to the ones beside it.
struct MonthBar: View {
    let month: Month
    let canShow: (Month) -> Bool
    let onShow: (Month) async -> Void

    var body: some View {
        HStack {
            step(-1, "chevron.left", "Previous month")
            Text(month.title)
                .font(.kinji(17, .semibold)).multilineTextAlignment(.center)
                .frame(maxWidth: .infinity)
            step(1, "chevron.right", "Next month")
        }
        .frame(minHeight: 46)
        .background(.white, in: .rect(cornerRadius: 12))
    }

    private func step(_ by: Int, _ image: String, _ label: String) -> some View {
        let other = month.moved(by: by)
        return Button { Task { await onShow(other) } } label: {
            Image(systemName: image)
                .fontWeight(.semibold)
                .frame(width: 52, height: 46)
                .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .opacity(canShow(other) ? 1 : 0.25)
        .disabled(!canShow(other))
        .accessibilityLabel(label)
    }
}
