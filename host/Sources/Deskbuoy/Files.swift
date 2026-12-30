import AppKit

/// Receiving a file from the viewer. It is written under a temporary name and only gets its real name when
/// it is complete, so a broken upload never looks like a finished file.
final class Upload {
    enum Problem: Error { case full, failed }
    static let largest = 500_000_000

    let size: Int
    private(set) var received = 0
    private let name: String
    private let part: URL
    private let file: FileHandle
    private var finished = false

    static var folder: URL {
        if let path = ProcessInfo.processInfo.environment["DESKBUOY_FAKE_FILES"] { return URL(fileURLWithPath: path) }
        return FileManager.default.urls(for: .downloadsDirectory, in: .userDomainMask)[0].appendingPathComponent("Deskbuoy")
    }

    init(name: String, size: Int) throws {
        self.name = Self.safe(name)
        self.size = size
        let folder = Self.folder
        do { try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true) } catch { throw Problem.failed }
        let space = try? folder.resourceValues(forKeys: [.volumeAvailableCapacityForImportantUsageKey]).volumeAvailableCapacityForImportantUsage
        // Leave room for macOS itself.
        if let space, space < Int64(size) + 2_000_000_000 { throw Problem.full }
        part = folder.appendingPathComponent(".\(UUID().uuidString).part")
        let fd = open(part.path, O_CREAT | O_EXCL | O_WRONLY | O_NOFOLLOW, 0o600)
        guard fd >= 0 else { throw Problem.failed }
        file = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
    }

    deinit { cancel() }

    func add(_ data: Data) throws {
        do { try file.write(contentsOf: data) } catch { throw Problem.failed }
        received += data.count
    }

    /// Gives the file its name, never replacing another one. Returns the name used.
    func finish() throws -> String {
        guard received == size else { throw Problem.failed }
        try? file.close()
        // Marks it like any download, so macOS warns before a program in it is opened.
        var marked = part
        var values = URLResourceValues()
        values.quarantineProperties = [kLSQuarantineAgentNameKey as String: "Deskbuoy", kLSQuarantineTypeKey as String: kLSQuarantineTypeOtherDownload]
        do { try marked.setResourceValues(values) } catch { throw Problem.failed }

        let base = (name as NSString).deletingPathExtension, ending = (name as NSString).pathExtension
        for number in 1...999 {
            let try_ = number == 1 ? name : "\(base) \(number)" + (ending.isEmpty ? "" : ".\(ending)")
            // Fails if the name exists, in one step, so two uploads cannot collide.
            if renamex_np(part.path, Self.folder.appendingPathComponent(try_).path, UInt32(RENAME_EXCL)) == 0 {
                finished = true
                return try_
            }
            if errno != EEXIST { break }
        }
        throw Problem.failed
    }

    func cancel() {
        guard !finished else { return }
        finished = true
        try? file.close()
        unlink(part.path)
    }

    /// Only a plain name is kept: no folders, no hidden files, no control or direction-changing characters.
    static func safe(_ name: String) -> String {
        let last = name.precomposedStringWithCanonicalMapping.split(whereSeparator: { "/\\:".contains($0) }).last.map(String.init) ?? ""
        let banned = CharacterSet.controlCharacters.union(.illegalCharacters).union(.newlines)
            .union(CharacterSet(charactersIn: "\u{200B}\u{200E}\u{200F}\u{202A}\u{202B}\u{202C}\u{202D}\u{202E}\u{2066}\u{2067}\u{2068}\u{2069}\u{FEFF}"))
        var clean = String(String.UnicodeScalarView(last.unicodeScalars.filter { !banned.contains($0) }))
            .trimmingCharacters(in: .whitespaces)
        while clean.hasPrefix(".") { clean.removeFirst() }
        clean = clean.trimmingCharacters(in: .whitespaces)
        var ending = (clean as NSString).pathExtension, base = (clean as NSString).deletingPathExtension
        while ending.utf8.count > 20 { ending.removeLast() }
        while base.utf8.count > 180 { base.removeLast() }
        if base.isEmpty { base = "file" }
        return ending.isEmpty ? base : "\(base).\(ending)"
    }
}

/// Files the user picked, in a window on the Mac's own screen, for the viewer to download.
final class Offers {
    struct Offer {
        let file: URL
        let name: String
        let size: Int
        let owner: String
        let until: Date
    }
    private var offers: [String: Offer] = [:]

    /// `owner` is the login that asked. The link stops working when that login ends.
    func add(_ file: URL, owner: String) -> (key: String, offer: Offer)? {
        let values = try? file.resourceValues(forKeys: [.isRegularFileKey, .fileSizeKey])
        guard values?.isRegularFile == true, let size = values?.fileSize else { return nil }
        let key = AuthStore.randomBytes(24).map { String(format: "%02x", $0) }.joined()
        let offer = Offer(file: file, name: Upload.safe(file.lastPathComponent), size: size, owner: owner, until: Date().addingTimeInterval(600))
        offers = offers.filter { $0.value.until > Date() }
        offers[key] = offer
        return (key, offer)
    }

    func find(_ key: String) -> Offer? {
        guard let offer = offers[key], offer.until > Date() else { return nil }
        return offer
    }
}

/// The window for choosing a file. The viewer sees it on the Mac's screen and clicks in it.
enum FilePicker {
    private static var panel: NSOpenPanel?

    /// `done` gets nil if nothing was chosen. May be called from any thread.
    static func show(_ done: @escaping (URL?) -> Void) {
        if let path = ProcessInfo.processInfo.environment["DESKBUOY_FAKE_PICK"] { return done(URL(fileURLWithPath: path)) }
        DispatchQueue.main.async {
            guard NSApp != nil, panel == nil else { return done(nil) }
            let new = NSOpenPanel()
            new.message = "Choose a file to send to the device that is viewing this Mac."
            new.prompt = "Send"
            (new.canChooseDirectories, new.allowsMultipleSelection) = (false, false)
            panel = new
            NSApp.activate(ignoringOtherApps: true)
            new.begin { answer in
                panel = nil
                done(answer == .OK ? new.url : nil)
            }
        }
    }

    static func close() {
        DispatchQueue.main.async { panel?.cancel(nil) }
    }
}
