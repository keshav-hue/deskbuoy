import CoreGraphics
import CoreText
import Foundation

/// A made-up screen for automatic checks (DESKBUOY_FAKE=1), so they never need the real one.
/// A block moves for 2 seconds, then everything stays still for 3.
final class FakeSource: FrameSource {
    var onPicture: ((Picture) -> Void)?
    var onProblem: ((SourceProblem) -> Void)?
    private let queue: DispatchQueue
    private var timer: DispatchSourceTimer?

    init(queue: DispatchQueue) { self.queue = queue }

    func start(width: Int) {
        stop()
        let height = width * 10 / 16
        let context = CGContext(
            data: nil, width: width, height: height, bitsPerComponent: 8, bytesPerRow: width * 4,
            space: CGColorSpace(name: CGColorSpace.sRGB)!, bitmapInfo: ScreenFeed.bitmapInfo.rawValue)!
        context.setFillColor(CGColor(gray: 0.95, alpha: 1))
        context.fill(CGRect(x: 0, y: 0, width: width, height: height))
        let font = CTFontCreateWithName("Menlo" as CFString, CGFloat(width) / 80, nil)
        for row in 0..<28 {
            let text = CFAttributedStringCreate(nil, "\(row)  sample line of text on a made-up screen \(row * 7919)" as CFString,
                                                [kCTFontAttributeName: font] as CFDictionary)!
            context.textPosition = CGPoint(x: 20, y: height - 40 - row * height / 32)
            CTLineDraw(CTLineCreateWithAttributedString(text), context)
        }
        var tick = 0
        let timer = DispatchSource.makeTimerSource(queue: queue)
        timer.schedule(deadline: .now(), repeating: 0.1)
        timer.setEventHandler { [weak self] in
            if tick % 50 < 20 {
                context.setFillColor(CGColor(gray: 0.95, alpha: 1))
                context.fill(CGRect(x: 0, y: 0, width: width, height: 30))
                context.setFillColor(CGColor(red: 0.9, green: 0.4, blue: 0.1, alpha: 1))
                context.fill(CGRect(x: tick * 9 % (width - 60), y: 4, width: 60, height: 22))
            }
            tick += 1
            let pixels = Data(bytes: context.data!, count: width * height * 4)
            self?.onPicture?(Picture(width: width, height: height, pixels: pixels))
        }
        timer.resume()
        self.timer = timer
    }

    func stop() {
        timer?.cancel()
        timer = nil
    }
}
