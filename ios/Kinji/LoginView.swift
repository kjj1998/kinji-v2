import SwiftUI

struct LoginView: View {
    let session: Session
    @State private var username = ""
    @State private var password = ""
    @FocusState private var focus: Field?

    private enum Field { case username, password }

    private var canLogIn: Bool {
        !username.trimmingCharacters(in: .whitespaces).isEmpty && !password.isEmpty
            && !session.isWorking
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                HStack(spacing: 12) {
                    KinjiMark()
                    Text("kinji").font(.kinji(30, .bold, relativeTo: .title)).tracking(-0.6)
                }
                Text("Log in")
                    .font(.kinji(30, .bold, relativeTo: .title)).tracking(-0.6)
                    .accessibilityAddTraits(.isHeader)
                    .padding(.top, 44)
                    .padding(.bottom, 22)

                field("Username") {
                    TextField("Username", text: $username, prompt: Text(verbatim: ""))
                        .textContentType(.username)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .submitLabel(.next)
                        .focused($focus, equals: .username)
                        .onSubmit { focus = .password }
                }
                field("Password") {
                    SecureField("Password", text: $password, prompt: Text(verbatim: ""))
                        .textContentType(.password)
                        .submitLabel(.go)
                        .focused($focus, equals: .password)
                        .onSubmit(logIn)
                }

                if let message = session.message {
                    Text(message)
                        .font(.kinji(15, .semibold))
                        .foregroundStyle(.beni)
                        .padding(.bottom, 12)
                }
                Button(action: logIn) {
                    if session.isWorking {
                        ProgressView().tint(.indigoInk).accessibilityLabel("Logging in")
                    } else {
                        Text("Log in")
                    }
                }
                .buttonStyle(MainButtonStyle())
                .disabled(!canLogIn)
            }
            .padding(.horizontal, 26)
            .padding(.top, 72)
            .padding(.bottom, 24)
        }
        .scrollBounceBehavior(.basedOnSize)
        .scrollDismissesKeyboard(.interactively)
        .foregroundStyle(.indigoInk)
        .background(.mist)
        .onChange(of: session.message) { _, message in
            if let message { AccessibilityNotification.Announcement(message).post() }
        }
    }

    private func field(_ label: String, @ViewBuilder _ input: () -> some View) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(label).font(.kinji(15, .semibold)).accessibilityHidden(true)
            input()
                .accessibilityLabel(label)
                .font(.kinji(17))
                .padding(.horizontal, 16)
                .frame(minHeight: 52)
                .background(.white, in: .rect(cornerRadius: 12))
        }
        .padding(.bottom, 16)
    }

    private func logIn() {
        guard canLogIn else { return }
        focus = nil
        Task {
            await session.signIn(username: username, password: password)
            password = ""
        }
    }
}
