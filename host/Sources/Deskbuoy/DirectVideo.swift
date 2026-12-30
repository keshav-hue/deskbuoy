import Foundation

/// One direct video session: a helper process that talks to one browser. Ending the process ends the
/// video at once. Everything is reported on `queue`.
final class DirectVideo {
    enum Event { case signal(String), input(String), connected, bitrate(Int), keyWanted, ended }
    /// The browser and the helper ask this server for their own internet address. It never sees the picture.
    static let addressServer = ProcessInfo.processInfo.environment["DESKBUOY_STUN"] ?? "stun:stun.cloudflare.com:3478"

    private let queue: DispatchQueue
    private let writing = DispatchQueue(label: "deskbuoy.video.write", qos: .userInteractive)
    private let process = Process()
    private let input = Pipe()
    private let output = Pipe()
    private let onEvent: (Event) -> Void
    private var unread = Data()
    private var over = false
    private let lock = NSLock()
    private var waiting = 0

    static var helper: URL? {
        if let path = ProcessInfo.processInfo.environment["DESKBUOY_LINK"] { return URL(fileURLWithPath: path) }
        return Bundle.main.url(forAuxiliaryExecutable: "DeskbuoyLink")
    }

    /// Returns nil if the helper is missing or does not start.
    init?(queue: DispatchQueue, onEvent: @escaping (Event) -> Void) {
        guard let helper = Self.helper else { return nil }
        self.queue = queue
        self.onEvent = onEvent
        process.executableURL = helper
        process.arguments = ["-video", "-stun", Self.addressServer]
        process.standardInput = input
        process.standardOutput = output
        process.standardError = FileHandle.nullDevice
        output.fileHandleForReading.readabilityHandler = { [weak self] handle in
            let data = handle.availableData
            if data.isEmpty { handle.readabilityHandler = nil }
            queue.async { self?.read(data) }
        }
        do { try process.run() } catch { return nil }
    }

    deinit { stop() }

    func stop() {
        guard !over else { return }
        over = true
        output.fileHandleForReading.readabilityHandler = nil
        process.terminate()
    }

    func signal(_ json: String) { send("S", Data(json.utf8)) }

    /// Sound that cannot be sent in time is dropped, because late sound is worse than a short gap.
    func sound(_ packet: Data) {
        lock.lock()
        let behind = waiting > 8
        lock.unlock()
        if !behind { send("A", packet) }
    }

    /// May be called from any thread. Returns false if the picture was dropped because the helper is behind.
    func video(_ time: UInt64, _ picture: Data) -> Bool {
        lock.lock()
        let behind = waiting > 4
        lock.unlock()
        if behind { return false }
        var content = Data()
        withUnsafeBytes(of: time.bigEndian) { content.append(contentsOf: $0) }
        send("V", content + picture)
        return true
    }

    private func send(_ kind: Character, _ content: Data) {
        var message = Data()
        withUnsafeBytes(of: UInt32(content.count + 1).bigEndian) { message.append(contentsOf: $0) }
        message.append(kind.asciiValue!)
        message.append(content)
        lock.lock()
        waiting += 1
        lock.unlock()
        writing.async { [self] in
            try? input.fileHandleForWriting.write(contentsOf: message)
            lock.lock()
            waiting -= 1
            lock.unlock()
        }
    }

    private func read(_ data: Data) {
        guard !over else { return }
        if data.isEmpty {
            stop()
            return onEvent(.ended)
        }
        unread.append(data)
        while !over, unread.count >= 5 {
            let bytes = [UInt8](unread.prefix(5))
            let length = bytes[0..<4].reduce(0) { $0 << 8 | Int($1) }
            guard (1...1_000_000).contains(length) else {
                stop()
                return onEvent(.ended)
            }
            guard unread.count >= 4 + length else { return }
            let content = Data(unread.dropFirst(5).prefix(length - 1))
            unread = Data(unread.dropFirst(4 + length))
            switch Character(UnicodeScalar(bytes[4])) {
            case "S": onEvent(.signal(String(decoding: content, as: UTF8.self)))
            case "I": onEvent(.input(String(decoding: content, as: UTF8.self)))
            case "C": onEvent(.connected)
            case "K": onEvent(.keyWanted)
            case "B" where content.count == 4: onEvent(.bitrate(content.reduce(0) { $0 << 8 | Int($1) }))
            default: break
            }
        }
    }
}
