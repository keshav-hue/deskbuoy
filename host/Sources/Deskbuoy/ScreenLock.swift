import CoreGraphics
import Foundation

/// Locks the Mac directly. This works even without the Accessibility permission.
enum ScreenLock {
    static var isLocked: Bool {
        let session = CGSessionCopyCurrentDictionary() as? [String: Any]
        return session?["CGSSessionScreenIsLocked"] as? Bool ?? false
    }

    /// Not an official Apple function, so a macOS update could remove it. Returns false if it is gone.
    static func lock() -> Bool {
        typealias Lock = @convention(c) () -> Int32
        guard let library = dlopen("/System/Library/PrivateFrameworks/login.framework/Versions/Current/login", RTLD_LAZY),
              let symbol = dlsym(library, "SACLockScreenImmediate") else { return false }
        _ = unsafeBitCast(symbol, to: Lock.self)()
        return true
    }
}
