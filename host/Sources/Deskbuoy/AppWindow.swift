import AppKit
import CoreImage
import LocalAuthentication
import SwiftUI

/// Everything the window shows. Used on the main thread only.
final class AppModel: ObservableObject {
    enum Sheet: Identifiable {
        case codes([String]), password
        var id: String { if case .password = self { return "password" } else { return "codes" } }
    }
    @Published var link = PublicLink.State.off
    @Published var signedIn = Settings.load().signedIn
    @Published var name = Settings.load().name
    @Published var hasLogin = AuthStore.exists
    @Published var direct = Settings.load().direct { didSet { Settings.change { $0.direct = direct } } }
    @Published var files = Settings.load().files { didSet { Settings.change { $0.files = files } } }
    @Published var setupDone = Settings.load().setupDone
    @Published var codesLeft: Int?
    @Published var viewing = false
    @Published var canSee = false
    @Published var canControl = false
    @Published var busy = false
    @Published var message: String?
    @Published var sheet: Sheet?

    /// Called once a login exists, so the server never runs without one.
    var onLoginCreated: (() -> Void)?
    private let publicLink: PublicLink
    private let fake: Bool
    private let work = DispatchQueue(label: "deskbuoy.window")

    init(port: UInt16, fake: Bool) {
        self.fake = fake
        publicLink = PublicLink(port: port)
        publicLink.onChange = { [weak self] state in
            self?.link = state
            self?.signedIn = Settings.load().signedIn
        }
    }

    func refresh() {
        hasLogin = AuthStore.exists
        codesLeft = (try? AuthStore.load())?.codes.count
        canSee = fake || CGPreflightScreenCaptureAccess()
        canControl = fake || InputControl.allowed
    }

    func startLink() { publicLink.startIfWanted() }
    func turnLinkOn() { publicLink.turnOn(name: signedIn ? nil : name) }
    func turnLinkOff() { publicLink.turnOff() }
    func signOut() { confirm("sign this Mac out of Tailscale") { self.publicLink.signOut() } }

    func createLogin(_ password: String) {
        // Never replace a login from here: that would skip the check that it is really you.
        guard !AuthStore.exists else { return refresh() }
        inBackground({ try AuthStore.create(password: password) }) {
            self.sheet = .codes($0)
            self.onLoginCreated?()
        }
    }

    func allowSeeing() {
        CGRequestScreenCaptureAccess()
        openSettings("Privacy_ScreenCapture")
    }

    func allowControl() {
        CGRequestPostEventAccess()
        openSettings("Privacy_Accessibility")
    }

    func openSettings(_ pane: String) {
        NSWorkspace.shared.open(URL(string: "x-apple.systempreferences:com.apple.preference.security?\(pane)")!)
    }

    /// macOS only applies new permissions to a fresh start. The background service starts it again.
    func restart() {
        Settings.change { $0.openWindow = true }
        log("Restarting to use new permissions")
        exit(0)
    }

    func finishSetup() {
        Settings.change { $0.setupDone = true }
        setupDone = true
    }

    func makeCodes() {
        confirm("make new one-time codes") { [self] in
            inBackground({ try AuthStore.replaceCodes() }) { self.sheet = .codes($0) }
        }
    }

    func askPassword() {
        confirm("change the Deskbuoy password") { self.sheet = .password }
    }

    func changePassword(_ password: String) {
        inBackground({ try AuthStore.changePassword(password) }) {
            self.sheet = nil
            self.message = "Password changed. Every device was logged out. Your codes still work."
        }
    }

    func logOutAll() {
        inBackground({ try AuthStore.update { $0.epoch += 1 } }) { self.message = "Every device was logged out." }
    }

    private func inBackground<T>(_ job: @escaping () throws -> T, then: @escaping (T) -> Void) {
        busy = true
        message = nil
        work.async {
            let result = Result { try job() }
            DispatchQueue.main.async {
                self.busy = false
                switch result {
                case .success(let value): then(value)
                case .failure(let error): self.message = "That did not work: \(error)"
                }
                self.refresh()
            }
        }
    }

    /// Asks for Touch ID or the Mac password, so an unlocked Mac is not enough to change the login.
    private func confirm(_ reason: String, then: @escaping () -> Void) {
        if fake { return then() }
        message = nil
        let context = LAContext()
        context.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: reason) { ok, error in
            DispatchQueue.main.async {
                if ok { return then() }
                let code = (error as? LAError)?.code
                if code != .userCancel && code != .appCancel && code != .systemCancel {
                    self.message = "Could not confirm it is you. Nothing was changed."
                }
            }
        }
    }
}

struct RootView: View {
    @ObservedObject var model: AppModel

    var body: some View {
        Group {
            if model.setupDone && model.hasLogin { MainView(model: model) } else { SetupView(model: model) }
        }
        .sheet(item: $model.sheet) { sheet in
            switch sheet {
            case .codes(let codes): CodesView(codes: codes) { model.sheet = nil }
            case .password: PasswordView(model: model)
            }
        }
    }
}

struct MainView: View {
    @ObservedObject var model: AppModel

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Label(heading.text, systemImage: heading.icon)
                .font(.headline)
            if !model.canSee { permission("Screen Recording is not allowed, so the phone cannot see the screen.", "Privacy_ScreenCapture") }
            if !model.canControl { permission("Control is not allowed, so the phone can only watch. Turn on Deskbuoy under System & App Protection Override.", "Privacy_Accessibility") }
            GroupBox("Link for your phone") { LinkView(model: model).padding(6) }
            GroupBox("Login") { loginBox.padding(6) }
            if let message = model.message { Text(message).fixedSize(horizontal: false, vertical: true) }
        }
        .padding(18)
        .frame(width: 440)
    }

    private var heading: (text: String, icon: String) {
        if model.viewing { return ("A device is viewing this Mac now", "eye.fill") }
        if !model.canSee || !model.canControl { return ("Deskbuoy needs permission", "exclamationmark.triangle.fill") }
        return ("Ready. No device is viewing", "checkmark.circle")
    }

    private func permission(_ text: String, _ pane: String) -> some View {
        HStack {
            Label(text, systemImage: "exclamationmark.triangle.fill").fixedSize(horizontal: false, vertical: true)
            Spacer()
            Button("Open Settings") { model.openSettings(pane) }
        }
    }

    private var loginBox: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                if let left = model.codesLeft {
                    Text("\(left) one-time codes left").fontWeight(left <= 5 ? .bold : .regular)
                } else {
                    Text("The login file cannot be read")
                }
                Spacer()
                if model.busy { ProgressView().controlSize(.small) }
                Button("Make New Codes…") { model.makeCodes() }
            }
            Text("Codes are shown only when they are made. Making new ones cancels the old ones.")
                .foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            HStack {
                Button("Change Password…") { model.askPassword() }
                Button("Log Out Every Device") { model.logOutAll() }
            }
        }
        .disabled(model.busy)
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

struct CodesView: View {
    let codes: [String]
    let done: () -> Void
    @StateObject private var copied = CopyNote()

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Your one-time codes").font(.headline)
            Text("Write these down, print them or copy them into a password manager now. They cannot be shown again. Each works for one login, and any older codes no longer work.")
                .fixedSize(horizontal: false, vertical: true)
            CodeList(codes: codes)
            HStack {
                Button("Print…") { Printer.printCodes(codes) }
                Button(copied.shown ? "Copied" : "Copy All") { copied.copy(codes) }
                Spacer()
                Button("I Have Saved Them", action: done)
            }
        }
        .padding(18)
        .frame(width: 400)
    }
}

/// Copies the codes, and says so for a moment.
final class CopyNote: ObservableObject {
    @Published var shown = false

    static func text(_ codes: [String]) -> String {
        "Deskbuoy one-time codes\n"
            + codes.enumerated().map { "\($0.offset + 1). \(AuthStore.display($0.element))" }.joined(separator: "\n") + "\n"
    }

    func copy(_ codes: [String]) {
        let board = NSPasteboard.general
        board.clearContents()
        board.setString(Self.text(codes), forType: .string)
        // Asks clipboard history apps not to keep them.
        board.setString("", forType: NSPasteboard.PasteboardType("org.nspasteboard.ConcealedType"))
        shown = true
        DispatchQueue.main.asyncAfter(deadline: .now() + 2) { self.shown = false }
    }
}

struct CodeList: View {
    let codes: [String]

    var body: some View {
        HStack(alignment: .top, spacing: 36) {
            column(0..<codes.count / 2)
            column(codes.count / 2..<codes.count)
        }
        .font(.system(size: 15, design: .monospaced))
        .textSelection(.enabled)
    }

    private func column(_ range: Range<Int>) -> some View {
        VStack(alignment: .leading, spacing: 5) {
            ForEach(range, id: \.self) { i in Text(String(format: "%2d. ", i + 1) + AuthStore.display(codes[i])) }
        }
    }
}

final class PasswordEntry: ObservableObject {
    @Published var first = ""
    @Published var second = ""

    var problem: String? {
        if first.count < AuthStore.minPassword { return "Use at least \(AuthStore.minPassword) characters. Four or five random words work well." }
        if first.utf8.count > AuthStore.maxPassword { return "That is too long." }
        return first == second ? nil : "The two passwords do not match yet."
    }
}

struct PasswordView: View {
    @ObservedObject var model: AppModel
    @StateObject private var entry = PasswordEntry()

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Change password").font(.headline)
            SecureField("New password", text: $entry.first)
            SecureField("New password again", text: $entry.second)
            Text(entry.problem ?? "Do not use your Mac password here.").foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            HStack {
                Spacer()
                Button("Cancel") { model.sheet = nil }.keyboardShortcut(.cancelAction)
                Button("Change Password") { model.changePassword(entry.first) }
                    .keyboardShortcut(.defaultAction).disabled(entry.problem != nil)
            }
        }
        .disabled(model.busy)
        .padding(18)
        .frame(width: 360)
    }
}

enum QRCode {
    static func image(_ text: String) -> NSImage? {
        guard let filter = CIFilter(name: "CIQRCodeGenerator") else { return nil }
        filter.setValue(Data(text.utf8), forKey: "inputMessage")
        filter.setValue("M", forKey: "inputCorrectionLevel")
        guard let small = filter.outputImage else { return nil }
        let large = small.transformed(by: CGAffineTransform(scaleX: 8, y: 8))
        guard let image = CIContext().createCGImage(large, from: large.extent) else { return nil }
        return NSImage(cgImage: image, size: large.extent.size)
    }
}

enum Printer {
    static func printCodes(_ codes: [String]) {
        let page = VStack(alignment: .leading, spacing: 16) {
            Text("One-time codes").font(.title2)
            CodeList(codes: codes)
            Text("Cross each one out after using it.")
        }
        .padding(20).foregroundStyle(.black).environment(\.colorScheme, .light)
        let view = NSHostingView(rootView: page)
        view.frame = CGRect(origin: .zero, size: view.fittingSize)
        let job = NSPrintOperation(view: view)
        job.jobTitle = "Codes"
        job.run()
    }
}
