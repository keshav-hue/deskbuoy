import CryptoKit
import Foundation
import Network

/// One browser connection: a single HTTP request, or a WebSocket after an upgrade.
final class Client {
    private static let maxRequest = 16 * 1024
    private static let maxBody = 2 * 1024
    private static let maxMessage = 32 * 1024

    private let id: Int
    private let connection: NWConnection
    private unowned let server: Server
    private var buffer: [UInt8] = []
    private var isWebSocket = false
    private var handled = false
    private var host = ""
    private var token = ""
    private var loggedOut = false
    private var closed = false
    private var lastHeard = Date()

    init(id: Int, connection: NWConnection, server: Server) {
        self.id = id
        self.connection = connection
        self.server = server
    }

    func start(on queue: DispatchQueue) {
        connection.stateUpdateHandler = { [weak self] state in
            switch state {
            case .failed, .cancelled: self?.close()
            default: break
            }
        }
        connection.start(queue: queue)
        receive()
    }

    func checkTimeout() {
        checkLogin()
        if Date().timeIntervalSince(lastHeard) > (isWebSocket ? 20 : 10) { close() }
    }

    private func close() {
        guard !closed else { return }
        closed = true
        if isWebSocket { log("#\(id) disconnected") }
        connection.cancel()
        server.remove(id)
    }

    private func receive() {
        connection.receive(minimumIncompleteLength: 1, maximumLength: 16 * 1024) { [weak self] data, _, done, error in
            guard let self, !self.closed else { return }
            if let data, !data.isEmpty {
                self.lastHeard = Date()
                self.buffer.append(contentsOf: data)
                if self.isWebSocket { self.readMessages() } else { self.readRequest() }
            }
            if self.closed { return }
            if done || error != nil { self.close() } else { self.receive() }
        }
    }

    // MARK: HTTP

    private func readRequest() {
        guard !handled else { return }
        guard let end = Data(buffer).range(of: Data("\r\n\r\n".utf8)) else {
            if buffer.count > Self.maxRequest { close() }
            return
        }
        let lines = String(decoding: buffer[..<end.lowerBound], as: UTF8.self).components(separatedBy: "\r\n")
        var headers: [String: String] = [:]
        for line in lines.dropFirst() {
            guard let colon = line.firstIndex(of: ":") else { continue }
            headers[line[..<colon].lowercased()] =
                line[line.index(after: colon)...].trimmingCharacters(in: .whitespaces)
        }
        host = headers["host"] ?? ""

        let length = Int(headers["content-length"] ?? "0") ?? -1
        guard (0...Self.maxBody).contains(length), headers["transfer-encoding"] == nil else {
            handled = true
            return respond("413 Content Too Large")
        }
        guard buffer.count >= end.upperBound + length else { return }
        let body = String(decoding: buffer[end.upperBound..<end.upperBound + length], as: UTF8.self)
        buffer.removeFirst(end.upperBound + length)
        handled = true

        let request = lines[0].split(separator: " ")
        guard request.count == 3, host.range(of: "^[A-Za-z0-9.:-]{1,253}$", options: .regularExpression) != nil else {
            return respond("400 Bad Request")
        }
        let token = cookie(in: headers["cookie"]).flatMap { server.sessions.isValid($0) ? $0 : nil }

        switch (request[0], request[1].split(separator: "?", omittingEmptySubsequences: false)[0]) {
        case ("GET", "/"):
            respond("200 OK", type: "text/html; charset=utf-8", body: token == nil ? server.login : server.home)
        case ("GET", "/session"):
            respond(token == nil ? "401 Unauthorized" : "200 OK")
        case ("GET", "/ws"):
            guard let token else { return respond("401 Unauthorized") }
            guard headers["origin"] == origin else { return respond("403 Forbidden") }
            upgrade(headers, token: token)
        case ("POST", "/login"):
            guard isOwnPage(headers) else { return respond("403 Forbidden") }
            login(body, address: address(headers))
        case ("POST", "/logout"):
            guard isOwnPage(headers) else { return respond("403 Forbidden") }
            if let token {
                server.sessions.end(token)
                server.dropLoggedOut()
                log("Logged out")
            }
            respond("200 OK", extra: "Set-Cookie: \(cookieName)=; Max-Age=0; \(cookieFlags)\r\n")
        default:
            respond("404 Not Found")
        }
    }

    /// Opened directly on this Mac, without Funnel. Only then is plain HTTP used.
    private var isLocal: Bool { host.hasPrefix("127.0.0.1:") || host.hasPrefix("localhost:") }
    private var origin: String { (isLocal ? "http://" : "https://") + host }
    private var cookieName: String { isLocal ? "sa_local" : "__Host-sa" }
    private var cookieFlags: String { "Path=/; HttpOnly; SameSite=Lax" + (isLocal ? "" : "; Secure") }

    private func cookie(in header: String?) -> String? {
        for part in (header ?? "").split(separator: ";") {
            let pair = part.trimmingCharacters(in: .whitespaces).split(separator: "=", maxSplits: 1)
            if pair.count == 2, pair[0] == cookieName { return String(pair[1]) }
        }
        return nil
    }

    /// Other websites cannot add this header without permission, which this server never gives.
    private func isOwnPage(_ headers: [String: String]) -> Bool {
        headers["x-deskbuoy"] == "1" && (headers["origin"] == nil || headers["origin"] == origin)
    }

    /// Funnel adds the visitor's address at the end; anything before that could be made up.
    private func address(_ headers: [String: String]) -> String {
        let last = headers["x-forwarded-for"]?.split(separator: ",").last ?? "local"
        return String(last.trimmingCharacters(in: .whitespaces).prefix(64))
    }

    private func login(_ body: String, address: String) {
        var fields: [String: String] = [:]
        for pair in body.split(separator: "&") {
            let parts = pair.split(separator: "=", maxSplits: 1, omittingEmptySubsequences: false)
            if parts.count == 2, let value = parts[1].removingPercentEncoding { fields[String(parts[0])] = value }
        }
        guard let password = fields["password"], let code = fields["code"],
              password.utf8.count <= AuthStore.maxPassword, code.utf8.count <= 64 else { return respond("400 Bad Request") }
        server.tryLogin(password: password, code: code, address: address) { [weak self] result in
            guard let self else { return }
            switch result {
            case .ok(let token):
                self.respond("200 OK", extra: "Set-Cookie: \(self.cookieName)=\(token); \(self.cookieFlags)\r\n")
            case .wrong: self.respond("401 Unauthorized")
            case .wait(let seconds): self.respond("429 Too Many Requests", extra: "Retry-After: \(seconds)\r\n")
            case .broken: self.respond("500 Internal Server Error")
            }
        }
    }

    private func respond(_ status: String, type: String = "text/plain", body: Data? = nil, extra: String = "") {
        let body = body ?? Data(status.utf8)
        // Old Safari does not count wss:// as 'self', so it is listed by name.
        let socket = (isLocal ? "ws://" : "wss://") + host
        let policy = "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src blob:; "
            + "connect-src 'self'\(status.hasPrefix("200") ? " " + socket : ""); base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
        let head = """
        HTTP/1.1 \(status)\r
        Content-Type: \(type)\r
        Content-Length: \(body.count)\r
        Content-Security-Policy: \(policy)\r
        Cache-Control: no-store\r
        Referrer-Policy: no-referrer\r
        X-Content-Type-Options: nosniff\r
        X-Frame-Options: DENY\r
        X-Robots-Tag: noindex\r
        Connection: close\r
        \(extra)\r

        """
        connection.send(content: Data(head.utf8) + body, completion: .contentProcessed { [weak self] _ in self?.close() })
    }

    private func upgrade(_ headers: [String: String], token: String) {
        guard headers["upgrade"]?.lowercased() == "websocket",
              headers["sec-websocket-version"] == "13",
              let key = headers["sec-websocket-key"] else { return respond("400 Bad Request") }
        let digest = Insecure.SHA1.hash(data: Data((key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").utf8))
        let head = """
        HTTP/1.1 101 Switching Protocols\r
        Upgrade: websocket\r
        Connection: Upgrade\r
        Sec-WebSocket-Accept: \(Data(digest).base64EncodedString())\r
        \r

        """
        isWebSocket = true
        self.token = token
        connection.send(content: Data(head.utf8), completion: .contentProcessed { _ in })
        log("#\(id) connected")
        readMessages()
    }

    /// Ends a live connection whose login has expired. 4001 tells the page to show the login again.
    func checkLogin() {
        guard isWebSocket, !loggedOut, !server.sessions.isValid(token) else { return }
        loggedOut = true
        server.stopViewing(id)
        send(opcode: 0x8, Data([0x0F, 0xA1])) { [weak self] in self?.close() }
    }

    // MARK: WebSocket

    private func readMessages() {
        while !closed, buffer.count >= 2 {
            let final = buffer[0] & 0x80 != 0
            let opcode = buffer[0] & 0x0F
            let masked = buffer[1] & 0x80 != 0
            var length = Int(buffer[1] & 0x7F)
            var offset = 2
            if length == 126 {
                guard buffer.count >= 4 else { return }
                length = Int(buffer[2]) << 8 | Int(buffer[3])
                offset = 4
            }
            // Browsers always mask, and this page only sends short, unsplit messages.
            // A length of 127 announces a 64-bit size, which is always too big here.
            guard final, masked, buffer[1] & 0x7F != 127, length <= Self.maxMessage else { return close() }
            guard buffer.count >= offset + 4 + length else { return }

            let mask = Array(buffer[offset..<offset + 4])
            var payload = Array(buffer[(offset + 4)..<(offset + 4 + length)])
            for i in payload.indices { payload[i] ^= mask[i % 4] }
            buffer.removeFirst(offset + 4 + length)

            switch opcode {
            case 0x1: handle(String(decoding: payload, as: UTF8.self))
            case 0x8:
                send(opcode: 0x8, Data(payload.prefix(2))) { [weak self] in self?.close() }
                return
            case 0x9: send(opcode: 0xA, Data(payload))
            case 0xA: break
            default: return close()
            }
        }
    }

    private func handle(_ text: String) {
        // Checked on every message, so nothing is answered after a logout.
        guard !loggedOut, server.sessions.isValid(token) else { return checkLogin() }
        if text == "hello" {
            // Tells the page whether it may try direct video, and which server to ask for its address.
            sendNote(Settings.load().direct && DirectVideo.helper != nil ? "direct:try:" + DirectVideo.addressServer : "direct:off")
        } else if text == "active" {
            server.sessions.touch(token)
        } else if text.hasPrefix("ping:") {
            send(opcode: 0x1, Data(text.utf8))
        } else if text == "ready" {
            server.feed.ready(id: id)
        } else if text == "view:fast" {
            server.view(self, id: id, width: 1024)
        } else if text == "view:sharp" {
            server.view(self, id: id, width: 1600)
        } else if text.hasPrefix("rtc:") {
            server.direct(String(text.dropFirst(4)), from: self, id: id)
        } else if text == "sound:on" || text == "sound:off" {
            server.sessions.touch(token)
            server.feed.sound(id: id, on: text == "sound:on")
        } else if text == "rtcstop" {
            server.feed.stopDirect(id: id)
        } else if text.hasPrefix("screen:"), let index = Int(text.dropFirst(7)) {
            server.sessions.touch(token)
            server.showScreen(index, from: id)
        } else if text == "clipget" {
            server.sessions.touch(token)
            server.readClipboard(from: id)
        } else if text.hasPrefix("clipset:") {
            server.sessions.touch(token)
            server.writeClipboard(String(text.dropFirst(8)), from: id)
        } else if text == "lock" {
            server.sessions.touch(token)
            server.lock(from: id)
        } else if server.control(text, from: id) {
            server.sessions.touch(token)
        }
    }

    /// Mouse and keyboard messages from the direct connection. The login is checked again for each one.
    func receiveDirect(_ text: String) {
        guard !closed else { return }
        handle(text)
    }

    func sendNote(_ text: String) {
        guard !closed, !loggedOut, server.sessions.isValid(token) else { return }
        send(opcode: 0x1, Data(text.utf8))
    }

    func sendUpdate(_ data: Data) {
        guard !closed, !loggedOut, server.sessions.isValid(token) else { return }
        send(opcode: 0x2, data)
    }

    func sendProblem(_ problem: SourceProblem) {
        guard !closed, !loggedOut else { return }
        send(opcode: 0x1, Data("problem:\(problem.rawValue)".utf8))
    }

    /// 4002 tells the page that another one took over.
    func replaced() {
        guard !closed, !loggedOut else { return }
        loggedOut = true
        send(opcode: 0x8, Data([0x0F, 0xA2])) { [weak self] in self?.close() }
    }

    private func send(opcode: UInt8, _ payload: Data, then: (() -> Void)? = nil) {
        var head: [UInt8] = [0x80 | opcode]
        switch payload.count {
        case ..<126: head.append(UInt8(payload.count))
        case ..<65536: head += [126, UInt8(payload.count >> 8), UInt8(payload.count & 0xFF)]
        default:
            head.append(127)
            head += (0..<8).reversed().map { UInt8((payload.count >> ($0 * 8)) & 0xFF) }
        }
        connection.send(content: Data(head) + payload, completion: .contentProcessed { [weak self] error in
            if error != nil { self?.close() } else { then?() }
        })
    }
}
