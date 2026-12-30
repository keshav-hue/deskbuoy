import Foundation

/// Runs the helper that gives this Mac its public address. The link is on exactly while the helper runs.
/// If the helper stops by itself, it is started again. Call from the main thread.
final class PublicLink {
    enum State: Equatable {
        case off, starting, signIn(URL), approve(URL), waiting(String), on(String, expires: Date?), problem(String)
    }
    private(set) var state = State.off { didSet { if state != oldValue { onChange?(state) } } }
    var onChange: ((State) -> Void)?

    private let port: UInt16
    private let helper: URL?
    private var process: Process?
    private var input: Pipe?
    private var unread = Data()
    private var run = 0
    private var failures = 0

    static var folder: URL { AuthStore.folder.appendingPathComponent("tailscale", isDirectory: true) }
    init(port: UInt16) {
        self.port = port
        helper = Bundle.main.url(forAuxiliaryExecutable: "DeskbuoyLink")
    }

    /// Lowercase letters, digits and dashes, because the name becomes part of a web address.
    static func isValidName(_ name: String) -> Bool {
        name.range(of: "^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$", options: .regularExpression) != nil
    }

    func startIfWanted() {
        if Settings.load().linkOn { launch() }
    }

    func turnOn(name: String? = nil) {
        Settings.change {
            $0.linkOn = true
            if let name { $0.name = name }
        }
        failures = 0
        launch()
    }

    func turnOff() {
        Settings.change { $0.linkOn = false }
        log("Public link turned off")
        stop()
        state = .off
    }

    /// Removes this Mac from the Tailscale account and forgets the sign-in.
    func signOut() {
        Settings.change { $0.linkOn = false }
        if process == nil { launch() }
        try? input?.fileHandleForWriting.write(contentsOf: Data("logout\n".utf8))
        state = .waiting("Signing out…")
    }

    private func stop() {
        run += 1
        // The helper quits by itself when its input closes. That also happens if this app crashes.
        try? input?.fileHandleForWriting.close()
        input = nil
        process = nil
    }

    private func launch() {
        stop()
        guard let helper else {
            state = .problem("The link helper is missing. Install Deskbuoy again.")
            return
        }
        let current = run
        let process = Process(), input = Pipe(), output = Pipe()
        process.executableURL = helper
        process.arguments = ["-dir", Self.folder.path, "-port", String(port), "-name", Settings.load().name]
        process.standardInput = input
        process.standardOutput = output
        unread = Data()
        output.fileHandleForReading.readabilityHandler = { [weak self] handle in
            let data = handle.availableData
            if data.isEmpty { handle.readabilityHandler = nil }
            DispatchQueue.main.async { self?.read(data, current) }
        }
        process.terminationHandler = { [weak self] _ in DispatchQueue.main.async { self?.ended(current) } }
        state = .starting
        do {
            try process.run()
            self.process = process
            self.input = input
        } catch {
            log("Could not start the link helper: \(error)")
            ended(current)
        }
    }

    private func ended(_ current: Int) {
        guard current == run else { return }
        stop()
        guard Settings.load().linkOn else {
            state = .off
            return
        }
        failures += 1
        let delay = min(pow(2, Double(min(failures, 6))), 60)
        log("The link helper stopped. Starting it again in \(Int(delay)) seconds")
        state = .problem("The link stopped. Starting it again…")
        let next = run
        DispatchQueue.main.asyncAfter(deadline: .now() + delay) { [weak self] in
            if let self, next == self.run, Settings.load().linkOn { self.launch() }
        }
    }

    private struct Report: Decodable {
        let kind: String
        var url: String?
        var text: String?
        var expires: Double?
    }

    private func read(_ data: Data, _ current: Int) {
        guard current == run else { return }
        unread.append(data)
        while let end = unread.firstIndex(of: 10) {
            let line = Data(unread[unread.startIndex..<end])
            unread = Data(unread[(end + 1)...])
            if let report = try? JSONDecoder().decode(Report.self, from: line) { apply(report) }
        }
    }

    private func apply(_ report: Report) {
        // Only real web pages are ever opened in the browser.
        let page = report.url.flatMap(URL.init(string:)).flatMap { $0.scheme == "https" ? $0 : nil }
        switch report.kind {
        case "signin": state = page.map { .signIn($0) } ?? .problem("Tailscale sent no sign-in page.")
        case "approve": state = page.map { .approve($0) } ?? .problem("Tailscale sent no approval page.")
        case "waiting": state = .waiting(report.text ?? "Please wait…")
        case "on":
            failures = 0
            if !Settings.load().signedIn { Settings.change { $0.signedIn = true } }
            if case .on = state {} else { log("Public link is on") }
            state = .on(report.url ?? "", expires: report.expires.map { Date(timeIntervalSince1970: $0) })
        case "error": state = .problem(report.text ?? "Something went wrong. Trying again.")
        case "signedout":
            log("Signed out of Tailscale")
            Settings.change { $0.signedIn = false }
            state = .off
        default: state = .starting
        }
    }
}
