import AppKit
import Carbon.HIToolbox
import CoreGraphics

/// Turns short text messages from the page into mouse and keyboard events.
///
///   click:x:y:button:count:mods     button is left or right
///   down:x:y:count:mods   drag:x:y   up:x:y
///   scroll:x:y:dx:dy                dx, dy in screen points
///   key:name:mods                   for example key:return:-
///   text:mods:anything              typed text
///
/// x and y go from 0 to 10000 across the main display. mods is "-" or any of
/// c (command), s (shift), o (option), t (control).
final class InputControl {
    /// Checks set this, so events are described in the log instead of reaching the Mac.
    private let record: Bool
    private let queue = DispatchQueue(label: "deskbuoy.input", qos: .userInteractive)
    private let source = CGEventSource(stateID: .hidSystemState)
    private let characters: [Character: (key: CGKeyCode, flags: CGEventFlags)]
    private var held: CGPoint?

    private static let keys: [String: Int] = [
        "return": kVK_Return, "tab": kVK_Tab, "delete": kVK_Delete, "esc": kVK_Escape,
        "left": kVK_LeftArrow, "right": kVK_RightArrow, "up": kVK_UpArrow, "down": kVK_DownArrow,
        "home": kVK_Home, "end": kVK_End, "pageup": kVK_PageUp, "pagedown": kVK_PageDown,
        "forwarddelete": kVK_ForwardDelete,
    ]

    static var allowed: Bool { CGPreflightPostEventAccess() }

    var available: Bool { record || Self.allowed }

    /// Must be created on the main thread, because it reads the keyboard layout.
    init(record: Bool) {
        self.record = record
        characters = Self.readLayout()
    }

    /// Returns false if the message is not a valid input message.
    func handle(_ message: String) -> Bool {
        let kind = message.prefix { $0 != ":" }
        if kind == "text" {
            let parts = message.split(separator: ":", maxSplits: 2, omittingEmptySubsequences: false)
            guard parts.count == 3, let mods = flags(parts[1]) else { return false }
            let text = String(parts[2])
            queue.async { [self] in type(text, mods) }
            return true
        }
        let parts = message.split(separator: ":", omittingEmptySubsequences: false)
        switch (kind, parts.count) {
        case ("click", 6):
            guard let point = point(parts[1], parts[2]), parts[3] == "left" || parts[3] == "right",
                  let count = Int(parts[4]), (1...3).contains(count), let mods = flags(parts[5]) else { return false }
            let right = parts[3] == "right"
            queue.async { [self] in
                release()
                mouse(.mouseMoved, point, .left, 0, mods)
                mouse(right ? .rightMouseDown : .leftMouseDown, point, right ? .right : .left, count, mods)
                usleep(20_000)
                mouse(right ? .rightMouseUp : .leftMouseUp, point, right ? .right : .left, count, mods)
            }
        case ("down", 5):
            guard let point = point(parts[1], parts[2]), let count = Int(parts[3]), (1...3).contains(count),
                  let mods = flags(parts[4]) else { return false }
            queue.async { [self] in
                release()
                mouse(.mouseMoved, point, .left, 0, mods)
                mouse(.leftMouseDown, point, .left, count, mods)
                held = point
            }
        case ("drag", 3):
            guard let point = point(parts[1], parts[2]) else { return false }
            queue.async { [self] in
                guard held != nil else { return }
                mouse(.leftMouseDragged, point, .left, 1, [])
                held = point
            }
        case ("up", 3):
            guard let point = point(parts[1], parts[2]) else { return false }
            queue.async { [self] in
                if held != nil { held = point }
                release()
            }
        case ("scroll", 5):
            guard let point = point(parts[1], parts[2]), let dx = Int32(parts[3]), let dy = Int32(parts[4]),
                  abs(Int(dx)) <= 5000, abs(Int(dy)) <= 5000 else { return false }
            queue.async { [self] in
                mouse(.mouseMoved, point, .left, 0, [])
                guard let event = CGEvent(scrollWheelEvent2Source: source, units: .pixel, wheelCount: 2,
                                          wheel1: dy, wheel2: dx, wheel3: 0) else { return }
                event.location = point
                event.flags = []
                post(event)
            }
        case ("key", 3):
            guard let key = Self.keys[String(parts[1])], var mods = flags(parts[2]) else { return false }
            if [kVK_LeftArrow, kVK_RightArrow, kVK_UpArrow, kVK_DownArrow].contains(key) {
                mods.formUnion([.maskNumericPad, .maskSecondaryFn])
            }
            queue.async { [self, mods] in press(CGKeyCode(key), mods) }
        default: return false
        }
        return true
    }

    /// Locks the Mac, then reports whether it really is locked.
    func lock(done: @escaping (Bool) -> Void) {
        queue.async { [self] in
            release()
            if record {
                log("EVENT lock")
                return done(true)
            }
            // If the direct way is gone, use the Control-Command-Q shortcut.
            if !ScreenLock.lock() { type("q", [.maskControl, .maskCommand]) }
            for _ in 0..<15 where !ScreenLock.isLocked { usleep(200_000) }
            let locked = ScreenLock.isLocked
            log(locked ? "Mac locked from the phone" : "Locking the Mac failed")
            done(locked)
        }
    }

    /// Lets go of the mouse button if the phone disappears in the middle of a drag.
    func releaseAll() { queue.async { [self] in release() } }

    private func release() {
        guard let point = held else { return }
        held = nil
        mouse(.leftMouseUp, point, .left, 1, [])
    }

    private func point(_ x: Substring, _ y: Substring) -> CGPoint? {
        guard let x = Int(x), let y = Int(y), (0...10000).contains(x), (0...10000).contains(y) else { return nil }
        let bounds = CGDisplayBounds(CGMainDisplayID())
        return CGPoint(x: bounds.minX + (bounds.width - 1) * CGFloat(x) / 10000,
                       y: bounds.minY + (bounds.height - 1) * CGFloat(y) / 10000)
    }

    private func flags(_ text: Substring) -> CGEventFlags? {
        if text == "-" { return [] }
        var flags: CGEventFlags = []
        for letter in text {
            switch letter {
            case "c": flags.insert(.maskCommand)
            case "s": flags.insert(.maskShift)
            case "o": flags.insert(.maskAlternate)
            case "t": flags.insert(.maskControl)
            default: return nil
            }
        }
        return flags
    }

    private func mouse(_ type: CGEventType, _ point: CGPoint, _ button: CGMouseButton, _ count: Int, _ mods: CGEventFlags) {
        guard let event = CGEvent(mouseEventSource: source, mouseType: type, mouseCursorPosition: point, mouseButton: button)
        else { return }
        event.setIntegerValueField(.mouseEventClickState, value: Int64(count))
        event.flags = mods
        post(event)
    }

    private func press(_ key: CGKeyCode, _ mods: CGEventFlags, text: String? = nil) {
        for down in [true, false] {
            guard let event = CGEvent(keyboardEventSource: source, virtualKey: key, keyDown: down) else { return }
            event.flags = mods
            if let text {
                let units = Array(text.utf16)
                event.keyboardSetUnicodeString(stringLength: units.count, unicodeString: units)
            }
            post(event)
            usleep(4_000)
        }
    }

    private func type(_ text: String, _ mods: CGEventFlags) {
        for character in text {
            if character.isNewline {
                press(CGKeyCode(kVK_Return), mods)
            } else if let known = characters[character] {
                // Real key presses work in more places than plain text, such as shortcuts and password boxes.
                press(known.key, mods.union(known.flags))
            } else if mods.isEmpty {
                press(0, [], text: String(character))
            }
        }
    }

    private func post(_ event: CGEvent) {
        guard record else { return event.post(tap: .cghidEventTap) }
        var line = "EVENT \(event.type.rawValue) at \(Int(event.location.x)),\(Int(event.location.y)) flags \(event.flags.rawValue & 0xFF_0000)"
        switch event.type {
        case .keyDown, .keyUp:
            line += " key \(event.getIntegerValueField(.keyboardEventKeycode)) text \(NSEvent(cgEvent: event)?.characters?.debugDescription ?? "?")"
        case .scrollWheel:
            line += " scroll \(event.getIntegerValueField(.scrollWheelEventPointDeltaAxis2)),\(event.getIntegerValueField(.scrollWheelEventPointDeltaAxis1))"
        default: line += " count \(event.getIntegerValueField(.mouseEventClickState))"
        }
        log(line)
    }

    /// Finds which key makes each character on the Mac's current keyboard layout.
    private static func readLayout() -> [Character: (key: CGKeyCode, flags: CGEventFlags)] {
        guard let input = TISCopyCurrentKeyboardLayoutInputSource()?.takeRetainedValue(),
              let raw = TISGetInputSourceProperty(input, kTISPropertyUnicodeKeyLayoutData) else { return [:] }
        let data = Unmanaged<CFData>.fromOpaque(raw).takeUnretainedValue() as Data
        var found: [Character: (key: CGKeyCode, flags: CGEventFlags)] = [:]
        let levels: [(UInt32, CGEventFlags)] = [
            (0, []), (UInt32(shiftKey), .maskShift), (UInt32(optionKey), .maskAlternate),
            (UInt32(shiftKey | optionKey), [.maskShift, .maskAlternate]),
        ]
        data.withUnsafeBytes { bytes in
            let layout = bytes.bindMemory(to: UCKeyboardLayout.self).baseAddress!
            for (state, flags) in levels {
                for key in UInt16(0)..<51 where key != UInt16(kVK_Return) && key != UInt16(kVK_Tab) {
                    var dead: UInt32 = 0, length = 0
                    var units = [UniChar](repeating: 0, count: 4)
                    let status = UCKeyTranslate(
                        layout, key, UInt16(kUCKeyActionDown), state >> 8, UInt32(LMGetKbdType()),
                        0, &dead, units.count, &length, &units)
                    guard status == noErr, dead == 0, length > 0 else { continue }
                    let text = String(utf16CodeUnits: units, count: length)
                    if text.count == 1, let c = text.first, c >= " ", found[c] == nil { found[c] = (key, flags) }
                }
            }
        }
        return found
    }
}
