import CommonCrypto
import CryptoKit
import Foundation

/// What is saved on disk. It holds hashes only, never the password or the codes.
struct AuthFile: Codable {
    var salt: Data
    var iterations: Int
    var password: Data
    var codes: [Data]
    /// Changing this logs every device out.
    var epoch: Int
}

struct AuthError: Error, CustomStringConvertible {
    let description: String
}

enum AuthStore {
    static let codeCount = 20
    static let minPassword = 14
    static let maxPassword = 256
    /// No 0/O or 1/I/L, so a handwritten list stays readable. Ten characters is about 49 bits.
    private static let alphabet = Array("23456789ABCDEFGHJKMNPQRSTUVWXYZ")

    static let folder: URL = {
        if let path = ProcessInfo.processInfo.environment["DESKBUOY_HOME"] {
            return URL(fileURLWithPath: path, isDirectory: true)
        }
        return FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("Deskbuoy", isDirectory: true)
    }()
    private static var file: URL { folder.appendingPathComponent("auth.json") }

    static var exists: Bool { FileManager.default.fileExists(atPath: file.path) }

    static func load() throws -> AuthFile {
        try JSONDecoder().decode(AuthFile.self, from: Data(contentsOf: file))
    }

    static func save(_ auth: AuthFile) throws {
        try locked { try write(auth) }
    }

    /// Read, change and save as one step, so the server and a command cannot overwrite each other.
    static func update<T>(_ change: (inout AuthFile) throws -> T) throws -> T {
        try locked {
            var auth = try load()
            let result = try change(&auth)
            try write(auth)
            return result
        }
    }

    private static func write(_ auth: AuthFile) throws {
        try JSONEncoder().encode(auth).write(to: file, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
    }

    private static func locked<T>(_ body: () throws -> T) throws -> T {
        try FileManager.default.createDirectory(
            at: folder, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        let fd = open(folder.appendingPathComponent("lock").path, O_CREAT | O_RDWR, 0o600)
        guard fd >= 0, flock(fd, LOCK_EX) == 0 else { throw AuthError(description: "Could not lock the login file") }
        defer { Darwin.close(fd) }
        return try body()
    }

    static func randomBytes(_ count: Int) -> Data {
        var rng = SystemRandomNumberGenerator()
        return Data((0..<count).map { _ in UInt8.random(in: .min ... .max, using: &rng) })
    }

    static func newCodes() -> [String] {
        var rng = SystemRandomNumberGenerator()
        return (0..<codeCount).map { _ in String((0..<10).map { _ in alphabet.randomElement(using: &rng)! }) }
    }

    /// Creates a new login, replacing any old one, and returns its codes.
    static func create(password: String) throws -> [String] {
        guard password.count >= minPassword, password.utf8.count <= maxPassword else {
            throw AuthError(description: "The password must have at least \(minPassword) characters.")
        }
        let codes = newCodes(), salt = randomBytes(16), iterations = 600_000
        try save(AuthFile(
            salt: salt, iterations: iterations,
            password: hash(password, salt: salt, iterations: iterations),
            codes: codes.map { hash($0, salt: salt, iterations: iterations) },
            epoch: Int(Date().timeIntervalSince1970)))
        return codes
    }

    /// Cancels all old codes and returns the new ones. They are not kept anywhere in readable form.
    static func replaceCodes() throws -> [String] {
        let auth = try load(), codes = newCodes()
        let hashes = codes.map { hash($0, salt: auth.salt, iterations: auth.iterations) }
        try update { current in
            guard current.salt == auth.salt else { throw AuthError(description: "The login changed meanwhile. Try again.") }
            current.codes = hashes
        }
        return codes
    }

    /// Changes only the password. Codes stay valid, and every device is logged out.
    static func changePassword(_ password: String) throws {
        guard password.count >= minPassword, password.utf8.count <= maxPassword else {
            throw AuthError(description: "The password must have at least \(minPassword) characters.")
        }
        try update { current in
            current.password = hash(password, salt: current.salt, iterations: current.iterations)
            current.epoch += 1
        }
    }

    static func display(_ code: String) -> String { code.prefix(5) + "-" + code.suffix(5) }

    static func normalizeCode(_ code: String) -> String {
        code.uppercased().filter { $0.isASCII && ($0.isLetter || $0.isNumber) }
    }

    /// Deliberately slow, so a stolen file is expensive to guess against.
    static func hash(_ secret: String, salt: Data, iterations: Int) -> Data {
        let bytes = Array(secret.precomposedStringWithCanonicalMapping.utf8)
        var out = [UInt8](repeating: 0, count: 32)
        let status = bytes.withUnsafeBytes { raw in
            CCKeyDerivationPBKDF(
                CCPBKDFAlgorithm(kCCPBKDF2), raw.bindMemory(to: CChar.self).baseAddress, bytes.count,
                Array(salt), salt.count, CCPseudoRandomAlgorithm(kCCPRFHmacAlgSHA256),
                UInt32(iterations), &out, out.count)
        }
        precondition(status == kCCSuccess, "password hashing failed")
        return Data(out)
    }

    static func equal(_ a: Data, _ b: Data) -> Bool {
        guard a.count == b.count else { return false }
        return zip(a, b).reduce(UInt8(0)) { $0 | ($1.0 ^ $1.1) } == 0
    }

    /// Checks both parts and uses up the code. A code is only used up when the password is right too.
    /// Returns how many codes are left, or nil if the login is wrong.
    static func check(password: String, code: String) throws -> (epoch: Int, codesLeft: Int)? {
        let auth = try load()
        let passwordHash = hash(password, salt: auth.salt, iterations: auth.iterations)
        let codeHash = hash(normalizeCode(code), salt: auth.salt, iterations: auth.iterations)
        guard equal(passwordHash, auth.password), auth.codes.contains(where: { equal($0, codeHash) }) else { return nil }
        return try update { current in
            // Look again under the lock: the code or password may have just changed.
            guard equal(passwordHash, current.password),
                  let index = current.codes.firstIndex(where: { equal($0, codeHash) }) else { return nil }
            current.codes.remove(at: index)
            return (current.epoch, current.codes.count)
        }
    }
}

/// Logged-in devices. Kept in memory only, and used only on the server queue.
final class Sessions {
    static let idleLimit: TimeInterval = {
        // Can be shortened for testing, never lengthened.
        let wanted = Double(ProcessInfo.processInfo.environment["DESKBUOY_IDLE_SECONDS"] ?? "") ?? 600
        return min(max(wanted, 1), 600)
    }()
    static let totalLimit: TimeInterval = 8 * 3600

    private struct Session {
        let started = Date()
        var lastActive = Date()
        let epoch: Int
    }
    private var sessions: [Data: Session] = [:]

    func create(epoch: Int) -> String {
        let token = AuthStore.randomBytes(32).map { String(format: "%02x", $0) }.joined()
        sessions[key(token)] = Session(epoch: epoch)
        return token
    }

    func isValid(_ token: String) -> Bool { sessions[key(token)] != nil }
    func touch(_ token: String) { sessions[key(token)]?.lastActive = Date() }
    func end(_ token: String) { sessions[key(token)] = nil }

    func removeExpired() {
        guard !sessions.isEmpty else { return }
        // If the login file is missing or damaged, log everyone out.
        let epoch = (try? AuthStore.load())?.epoch
        let now = Date()
        sessions = sessions.filter { _, s in
            s.epoch == epoch
                && now.timeIntervalSince(s.lastActive) < Self.idleLimit
                && now.timeIntervalSince(s.started) < Self.totalLimit
        }
    }

    private func key(_ token: String) -> Data { Data(SHA256.hash(data: Data(token.utf8))) }
}

/// Slows down repeated wrong logins per address. The wait is capped, so nobody is locked out for good.
final class Throttle {
    private struct Entry { var failures = 0; var until = Date.distantPast; var busy = false; var last = Date() }
    private var entries: [String: Entry] = [:]
    private var pending = 0

    /// Returns nil if this address may try now, otherwise how many seconds to wait.
    func begin(_ address: String) -> Int? {
        let now = Date()
        entries = entries.filter { $0.value.busy || now.timeIntervalSince($0.value.last) < 3600 }
        var entry = entries[address] ?? Entry()
        if entry.busy || pending >= 5 { return 2 }
        if entry.until > now { return Int(entry.until.timeIntervalSince(now).rounded(.up)) }
        entry.busy = true
        entry.last = now
        entries[address] = entry
        pending += 1
        return nil
    }

    func finish(_ address: String, success: Bool) {
        pending -= 1
        guard var entry = entries[address] else { return }
        if success { entries[address] = nil; return }
        entry.busy = false
        entry.failures += 1
        entry.last = Date()
        if entry.failures >= 3 {
            entry.until = Date().addingTimeInterval(min(pow(2, Double(min(entry.failures, 12))), 300))
        }
        entries[address] = entry
    }
}
