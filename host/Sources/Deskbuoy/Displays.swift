import CoreGraphics
import Foundation

/// The Mac's screens and the one being shown. The picture and the mouse both use `current`, so they
/// always match. May be used from any thread.
enum Displays {
    struct Display: Equatable {
        let id: CGDirectDisplayID
        let bounds: CGRect
    }
    /// The checks set this, to have two made-up screens.
    static var fake = false
    private static let lock = NSLock()
    private static var chosen: CGDirectDisplayID?

    /// The main screen comes first. Screens that only mirror another one are left out.
    static func list() -> [Display] {
        if fake {
            return [Display(id: 1, bounds: CGRect(x: 0, y: 0, width: 1680, height: 1050)),
                    Display(id: 2, bounds: CGRect(x: 1680, y: -200, width: 1000, height: 2000))]
        }
        var ids = [CGDirectDisplayID](repeating: 0, count: 16), count: UInt32 = 0
        guard CGGetActiveDisplayList(16, &ids, &count) == .success else { return [] }
        let main = CGMainDisplayID()
        return ids.prefix(Int(count)).filter { CGDisplayMirrorsDisplay($0) == kCGNullDirectDisplay }
            .sorted { ($0 == main ? 0 : 1, $0) < ($1 == main ? 0 : 1, $1) }
            .map { Display(id: $0, bounds: CGDisplayBounds($0)) }
    }

    /// The chosen screen, or the main one if it was unplugged or none was chosen.
    static var current: Display {
        lock.lock()
        let wanted = chosen
        lock.unlock()
        let all = list()
        return all.first { $0.id == wanted } ?? all.first
            ?? Display(id: CGMainDisplayID(), bounds: CGDisplayBounds(CGMainDisplayID()))
    }

    /// Choose by position in the list, or nil for the main screen. Returns false if there is no such screen.
    static func choose(_ index: Int?) -> Bool {
        let all = list()
        if let index, !all.indices.contains(index) { return false }
        lock.lock()
        chosen = index.map { all[$0].id }
        lock.unlock()
        return true
    }

    /// Picture size whose longer side is `longest`, in the shape of the screen.
    static func size(_ bounds: CGRect, longest: Int) -> (width: Int, height: Int) {
        let scale = CGFloat(longest) / max(bounds.width, bounds.height, 1)
        return (max(16, Int(bounds.width * scale) / 2 * 2), max(16, Int(bounds.height * scale) / 2 * 2))
    }
}
