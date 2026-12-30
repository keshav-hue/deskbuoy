import AppKit

/// Text on the Mac's clipboard. Read only when the viewer asks. macOS may ask at the Mac first, and that
/// can take long, so this has its own queue.
final class Clipboard {
    enum Answer { case text(String), empty, tooLong, locked }
    static let longest = 100_000

    private let queue = DispatchQueue(label: "deskbuoy.clipboard")
    private let board: NSPasteboard
    private let isLocked: () -> Bool

    init(fake: Bool) {
        // The checks use a clipboard of their own.
        board = fake ? NSPasteboard(name: NSPasteboard.Name("deskbuoy.check.\(getpid())")) : .general
        isLocked = fake ? { ProcessInfo.processInfo.environment["DESKBUOY_FAKE_LOCKED"] == "1" } : { ScreenLock.isLocked }
    }

    func read(_ done: @escaping (Answer) -> Void) {
        queue.async { [self] in
            // Someone at the lock screen has not proven that the Mac is theirs.
            guard !isLocked() else { return done(.locked) }
            guard let text = board.string(forType: .string), !text.isEmpty else { return done(.empty) }
            done(text.utf8.count > Self.longest ? .tooLong : .text(text))
        }
    }

    func write(_ text: String, _ done: @escaping (Bool) -> Void) {
        queue.async { [self] in
            board.clearContents()
            done(board.setString(text, forType: .string))
        }
    }
}
