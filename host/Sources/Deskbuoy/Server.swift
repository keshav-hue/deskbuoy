import Foundation
import Network

func log(_ message: String) {
    print("\(Date().formatted(date: .numeric, time: .standard))  \(message)")
}

/// Listens on this Mac only (127.0.0.1). Tailscale Funnel is what makes it reachable from outside.
/// All state is used on one serial queue.
final class Server {
    static let maxClients = 64

    let home: Data
    let login: Data
    let icon: Data
    let sessions = Sessions()
    private let throttle = Throttle()
    private let hashing = DispatchQueue(label: "deskbuoy.hashing")
    let feed: ScreenFeed
    private let input: InputControl
    private let clipboard: Clipboard
    private let fake: Bool
    private var toldScreens = ""
    private var toldFiles: Bool?
    let offers = Offers()
    var uploads = 0
    /// Called with true when a device starts viewing and false when it stops.
    var onViewing: ((Bool) -> Void)?
    private var viewer: Int? {
        didSet { if (viewer != nil) != (oldValue != nil) { onViewing?(viewer != nil) } }
    }
    private var toldControl: Bool?
    private let queue = DispatchQueue(label: "deskbuoy.server")
    private let listener: NWListener
    private let port: UInt16
    private var clients: [Int: Client] = [:]
    private var nextID = 1
    private var timer: DispatchSourceTimer?

    var queues: [DispatchQueue] { [queue, feed.queue] }

    init(port: UInt16, home: Data, login: Data, icon: Data, feed: ScreenFeed, input: InputControl, clipboard: Clipboard, fake: Bool) throws {
        self.port = port
        self.home = home
        self.login = login
        self.icon = icon
        self.feed = feed
        self.input = input
        self.clipboard = clipboard
        self.fake = fake
        let params = NWParameters.tcp
        params.allowLocalEndpointReuse = true
        params.requiredLocalEndpoint = .hostPort(host: "127.0.0.1", port: NWEndpoint.Port(rawValue: port)!)
        listener = try NWListener(using: params)
    }

    func start() {
        listener.stateUpdateHandler = { [port] state in
            switch state {
            case .ready: log("Ready at http://127.0.0.1:\(port)")
            case .failed(let error):
                log("Listener failed: \(error)")
                exit(1)
            default: break
            }
        }
        listener.newConnectionHandler = { [weak self] connection in self?.accept(connection) }
        listener.start(queue: queue)

        let timer = DispatchSource.makeTimerSource(queue: queue)
        timer.schedule(deadline: .now() + 5, repeating: 5)
        timer.setEventHandler { [weak self] in
            guard let self else { return }
            self.sessions.removeExpired()
            self.tellControl()
            self.tellScreens()
            self.tellFiles()
            if let viewer = self.viewer, !Settings.load().direct { self.feed.stopDirect(id: viewer) }
            for client in Array(self.clients.values) { client.checkTimeout() }
        }
        timer.resume()
        self.timer = timer
    }

    private func accept(_ connection: NWConnection) {
        guard clients.count < Self.maxClients else {
            connection.cancel()
            return
        }
        let id = nextID
        nextID += 1
        let client = Client(id: id, connection: connection, server: self)
        clients[id] = client
        client.start(on: queue)
    }

    func remove(_ id: Int) {
        clients[id] = nil
        feed.leave(id: id)
        if viewer == id {
            viewer = nil
            FilePicker.close()
            input.releaseAll()
            log("Viewing stopped")
        }
    }

    /// Tells the page whether control is allowed, and again if that changes.
    private func tellControl() {
        guard let viewer, let client = clients[viewer], toldControl != input.available else { return }
        toldControl = input.available
        client.sendNote(input.available ? "control:on" : "control:off")
        if !input.available { log("Control is blocked: System & App Protection Override permission is missing") }
    }

    /// Tells the page how many screens there are and which one is shown, and again when that changes.
    private func tellScreens() {
        guard let viewer, let client = clients[viewer] else { return }
        let all = Displays.list(), current = Displays.current
        let note = "screens:\(all.count):\(all.firstIndex { $0.id == current.id } ?? 0)"
        guard note != toldScreens else { return }
        toldScreens = note
        client.sendNote(note)
    }

    func showScreen(_ index: Int, from id: Int) {
        guard viewer == id, Displays.choose(index) else { return }
        input.releaseAll()
        feed.screenChanged(id: id)
        tellScreens()
    }

    private func tellFiles() {
        guard let viewer, let client = clients[viewer] else { return }
        let allowed = Settings.load().files
        guard toldFiles != allowed else { return }
        toldFiles = allowed
        client.sendNote(allowed ? "files:on" : "files:off")
    }

    /// Files are exchanged only when switched on in the Deskbuoy window, and not at the lock screen.
    var filesProblem: String? {
        if !Settings.load().files { return "off" }
        return isLocked() ? "locked" : nil
    }

    private func isLocked() -> Bool {
        fake ? ProcessInfo.processInfo.environment["DESKBUOY_FAKE_LOCKED"] == "1" : ScreenLock.isLocked
    }

    func pickFile(from id: Int, owner: String) {
        guard viewer == id, let client = clients[id] else { return }
        if let filesProblem { return client.sendNote("file:" + filesProblem) }
        FilePicker.show { [queue, weak self] file in
            queue.async {
                guard let self, self.viewer == id, let client = self.clients[id] else { return }
                guard let file else { return client.sendNote("file:none") }
                guard let (key, offer) = self.offers.add(file, owner: owner) else { return client.sendNote("file:failed") }
                client.sendNote("file:ready:\(key):\(offer.size):\(offer.name)")
            }
        }
    }

    func readClipboard(from id: Int) {
        guard viewer == id else { return }
        clipboard.read { [queue, weak self] answer in
            queue.async {
                // The viewer may have left while macOS was asking.
                guard let self, self.viewer == id, let client = self.clients[id] else { return }
                switch answer {
                case .text(let text): client.sendNote("clip:" + text)
                case .empty: client.sendNote("clipnone")
                case .tooLong: client.sendNote("cliplong")
                case .locked: client.sendNote("cliplocked")
                }
            }
        }
    }

    func writeClipboard(_ text: String, from id: Int) {
        guard viewer == id, !text.isEmpty else { return }
        clipboard.write(text) { [queue, weak self] ok in
            queue.async { self?.clients[id]?.sendNote(ok ? "clipset" : "clipfailed") }
        }
    }

    func lock(from id: Int) {
        guard viewer == id else { return }
        input.lock { [queue, weak self] locked in
            queue.async { self?.clients[id]?.sendNote(locked ? "locked" : "lockfailed") }
        }
    }

    /// Connection messages for direct video. Only the viewing device can start it.
    func direct(_ json: String, from client: Client, id: Int) {
        guard viewer == id, Settings.load().direct else { return client.sendNote("direct:off") }
        feed.signal(id: id, json) { [queue, weak client] event in
            queue.async {
                switch event {
                case .signal(let answer): client?.sendNote("rtc:" + answer)
                case .input(let text): client?.receiveDirect(text)
                case .connected:
                    log("Direct video started")
                    client?.sendNote("direct:on")
                case .ended:
                    log("Direct video ended")
                    client?.sendNote("direct:off")
                case .bitrate, .keyWanted: break
                }
            }
        }
    }

    /// Cuts the picture at once, without waiting for the connection to close.
    func stopViewing(_ id: Int) { feed.leave(id: id) }

    /// Only the device that is viewing may control the Mac.
    func control(_ message: String, from id: Int) -> Bool { viewer == id && input.handle(message) }

    /// One viewer at a time. The newest one takes over, for example after a lost connection.
    func view(_ client: Client, id: Int, width: Int) {
        if viewer != id {
            if let old = viewer { clients[old]?.replaced() }
            input.releaseAll()
            viewer = id
            _ = Displays.choose(nil)
            log("Viewing started")
        }
        toldControl = nil
        toldScreens = ""
        toldFiles = nil
        tellControl()
        tellScreens()
        tellFiles()
        feed.view(
            id: id, width: width,
            update: { [queue, weak client] data in queue.async { client?.sendUpdate(data) } },
            problem: { [queue, weak client] problem in queue.async { client?.sendProblem(problem) } })
    }

    /// Cut off open connections straight away when their login ends.
    func dropLoggedOut() {
        for client in Array(clients.values) { client.checkLogin() }
    }

    enum LoginResult { case ok(token: String), wrong, wait(Int), broken }

    func tryLogin(password: String, code: String, address: String, done: @escaping (LoginResult) -> Void) {
        if let seconds = throttle.begin(address) { return done(.wait(seconds)) }
        // Hashing is slow on purpose, so it runs away from the queue that serves everyone else.
        hashing.async { [self] in
            let result = Result { try AuthStore.check(password: password, code: code) }
            queue.async { [self] in
                switch result {
                case .success(let match?):
                    throttle.finish(address, success: true)
                    log("Login succeeded. \(match.codesLeft) one-time codes left")
                    done(.ok(token: sessions.create(epoch: match.epoch)))
                case .success(nil):
                    throttle.finish(address, success: false)
                    log("Wrong login attempt")
                    done(.wrong)
                case .failure(let error):
                    throttle.finish(address, success: false)
                    log("Login file problem: \(error)")
                    done(.broken)
                }
            }
        }
    }
}
