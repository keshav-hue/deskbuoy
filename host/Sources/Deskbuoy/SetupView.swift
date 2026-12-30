import SwiftUI

/// First-run setup. The current step follows from what is already done, so it can be closed and continued.
struct SetupView: View {
    enum Step: Int { case password = 1, link, permissions, done }
    @ObservedObject var model: AppModel
    @StateObject private var entry = PasswordEntry()

    static func step(_ model: AppModel) -> Step {
        if !model.hasLogin { return .password }
        if case .on = model.link {} else { return .link }
        return model.canSee && model.canControl ? .done : .permissions
    }

    var body: some View {
        let step = Self.step(model)
        VStack(alignment: .leading, spacing: 14) {
            Text(step == .done ? "Deskbuoy is ready" : "Set up Deskbuoy: step \(step.rawValue) of 3").font(.headline)
            switch step {
            case .password: password
            case .link: link
            case .permissions: permissions
            case .done: done
            }
            if let message = model.message { Text(message).fixedSize(horizontal: false, vertical: true) }
        }
        .padding(18)
        .frame(width: 440, alignment: .leading)
    }

    @ViewBuilder private var password: some View {
        text("Choose the password you will type on your phone. Anyone who has it and one of your codes can control this Mac, so do not reuse another password.")
        SecureField("Password", text: $entry.first)
        SecureField("Password again", text: $entry.second)
        note(entry.problem ?? "Next you will get 20 one-time codes. Have a pen or a printer ready.")
        HStack {
            Spacer()
            if model.busy { ProgressView().controlSize(.small) }
            Button("Create Login") { model.createLogin(entry.first) }
                .keyboardShortcut(.defaultAction).disabled(entry.problem != nil || model.busy)
        }
    }

    @ViewBuilder private var link: some View {
        text("Your phone reaches this Mac through Tailscale, a free service. Tailscale is built in, so you do not need its app on either device.")
        LinkView(model: model)
    }

    @ViewBuilder private var permissions: some View {
        text("macOS needs your permission twice. Turn on Deskbuoy in each list, then restart Deskbuoy here.")
        permission("See the screen", "Screen & System Audio Recording", model.canSee, model.allowSeeing)
        permission("Use the mouse and keyboard", "System & App Protection Override (Accessibility before macOS 27)", model.canControl, model.allowControl)
        note("macOS will warn you that Deskbuoy can fully control your Mac. That is true, and it is what remote control needs.")
        HStack {
            Spacer()
            Button("Restart Deskbuoy") { model.restart() }.keyboardShortcut(.defaultAction)
        }
    }

    @ViewBuilder private var done: some View {
        text("Scan the code with your phone, then log in with your password and your first one-time code.")
        LinkView(model: model)
        text("Before you leave this Mac alone: keep it plugged in with the lid open, give it internet that stays with it, turn off automatic macOS updates, and lock it.")
        HStack {
            Spacer()
            Button("Finish") { model.finishSetup() }.keyboardShortcut(.defaultAction)
        }
    }

    private func permission(_ title: String, _ place: String, _ allowed: Bool, _ ask: @escaping () -> Void) -> some View {
        HStack {
            Image(systemName: allowed ? "checkmark.circle.fill" : "circle")
                .accessibilityLabel(allowed ? "Allowed" : "Not allowed yet")
            VStack(alignment: .leading) {
                Text(title)
                note(place)
            }
            Spacer()
            if !allowed { Button("Allow…", action: ask) }
        }
    }

    private func text(_ text: String) -> some View { Text(text).fixedSize(horizontal: false, vertical: true) }
    private func note(_ text: String) -> some View {
        Text(text).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
    }
}

/// The public link, in setup and in the main window.
struct LinkView: View {
    @ObservedObject var model: AppModel

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            switch model.link {
            case .off:
                text("The link is off, so this Mac cannot be reached from outside.")
                if !model.signedIn {
                    TextField("Name", text: $model.name)
                    note(PublicLink.isValidName(model.name)
                        ? "This name becomes part of a public web address, so do not use your own name."
                        : "Use only small letters, numbers and dashes.")
                }
                Button(model.signedIn ? "Turn Link On" : "Sign In to Tailscale…") { model.turnLinkOn() }
                    .disabled(!PublicLink.isValidName(model.name))
            case .starting: progress("Connecting to Tailscale…")
            case .waiting(let what): progress(what)
            case .signIn(let page):
                text("Sign in to Tailscale in your browser, or create a free account there. Then come back here.")
                HStack {
                    Button("Open Sign-In Page") { NSWorkspace.shared.open(page) }
                    Button("Cancel") { model.turnLinkOff() }
                }
            case .approve(let page):
                text("One more click: Tailscale asks you to allow public links (called Funnel) for your account.")
                HStack {
                    Button("Open Approval Page") { NSWorkspace.shared.open(page) }
                    Button("Cancel") { model.turnLinkOff() }
                }
            case .problem(let what):
                text(what)
                Button("Turn Link Off") { model.turnLinkOff() }
            case .on(let address, let expires): shown(address, expires)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder private func shown(_ address: String, _ expires: Date?) -> some View {
        HStack(alignment: .top, spacing: 14) {
            if let code = QRCode.image(address) {
                Image(nsImage: code).interpolation(.none).resizable().frame(width: 130, height: 130)
                    .accessibilityLabel("QR code for the link")
            }
            VStack(alignment: .leading, spacing: 8) {
                Text(address).textSelection(.enabled).font(.body.monospaced()).fixedSize(horizontal: false, vertical: true)
                note("Open this in the phone's browser, or point its camera at the code.")
                Button("Copy Link") {
                    NSPasteboard.general.clearContents()
                    NSPasteboard.general.setString(address, forType: .string)
                }
            }
        }
        if let expires {
            let days = Int(expires.timeIntervalSinceNow / 86400)
            if days < 30 {
                Label("Your Tailscale sign-in ends in \(max(days, 0)) days. After that the link stops until you sign in again at this Mac.",
                      systemImage: "exclamationmark.triangle.fill").fixedSize(horizontal: false, vertical: true)
            } else {
                note("The Tailscale sign-in ends on \(expires.formatted(date: .abbreviated, time: .omitted)). To stop that, choose Disable key expiry for this device.")
            }
            Button("Open Tailscale Devices Page") {
                NSWorkspace.shared.open(URL(string: "https://login.tailscale.com/admin/machines")!)
            }
        }
        if model.setupDone {
            Toggle("Allow sending and getting files", isOn: $model.files)
            note("Files from your device go to Downloads > Deskbuoy. To get a file, you choose it in a window on this Mac's screen.")
            Toggle("Send video directly when possible", isOn: $model.direct)
            note("Faster than the relay. Your devices and an address server (Cloudflare) then see each other's internet address, but only your device gets the picture.")
            HStack {
                Button("Turn Link Off") { model.turnLinkOff() }
                Button("Sign Out of Tailscale…") { model.signOut() }
            }
        }
    }

    private func progress(_ what: String) -> some View {
        HStack {
            ProgressView().controlSize(.small)
            text(what)
            Spacer()
            Button("Cancel") { model.turnLinkOff() }
        }
    }
    private func text(_ text: String) -> some View { Text(text).fixedSize(horizontal: false, vertical: true) }
    private func note(_ text: String) -> some View {
        Text(text).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
    }
}
