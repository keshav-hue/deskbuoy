import AVFoundation
import CoreGraphics
import CoreText
import CoreVideo
import Foundation

/// A made-up screen for automatic checks (DESKBUOY_FAKE=1), so they never need the real one.
/// A block moves for 2 seconds, then everything stays still for 3. With DESKBUOY_FAKE_CLOCK=1 it always
/// moves and shows the time as black and white blocks, to measure the delay.
final class FakeSource: FrameSource {
    var onPicture: ((CVPixelBuffer) -> Void)?
    var onProblem: ((SourceProblem) -> Void)?
    var onSound: ((AVAudioPCMBuffer) -> Void)?
    private var toneTimer: DispatchSourceTimer?
    private let queue: DispatchQueue
    private var timer: DispatchSourceTimer?

    init(queue: DispatchQueue) { self.queue = queue }

    func start(width longest: Int, rate: Int, sound: Bool) {
        let clock = ProcessInfo.processInfo.environment["DESKBUOY_FAKE_CLOCK"] == "1"
        stop()
        if sound { startTone() }
        let (width, height) = Displays.size(Displays.current.bounds, longest: longest)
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
        timer.schedule(deadline: .now(), repeating: clock ? 1 / Double(rate) : 0.1)
        timer.setEventHandler { [weak self] in
            if clock || tick % 50 < 20 {
                context.setFillColor(CGColor(gray: 0.95, alpha: 1))
                context.fill(CGRect(x: 0, y: 0, width: width, height: 30))
                context.setFillColor(CGColor(red: 0.9, green: 0.4, blue: 0.1, alpha: 1))
                context.fill(CGRect(x: tick * 9 % (width - 60), y: 4, width: 60, height: 22))
            }
            if clock {
                // 16 blocks: milliseconds since 1970, highest bit first.
                let now = Int(Date().timeIntervalSince1970 * 1000) & 0xFFFF
                for bit in 0..<16 {
                    context.setFillColor(CGColor(gray: now >> (15 - bit) & 1 == 1 ? 1 : 0, alpha: 1))
                    context.fill(CGRect(x: bit * width / 16, y: height / 2 - 32, width: width / 16, height: 64))
                }
            }
            tick += 1
            var image: CVPixelBuffer?
            CVPixelBufferCreate(nil, width, height, kCVPixelFormatType_32BGRA,
                                [kCVPixelBufferIOSurfacePropertiesKey: [:]] as CFDictionary, &image)
            guard let image else { return }
            CVPixelBufferLockBaseAddress(image, [])
            let stride = CVPixelBufferGetBytesPerRow(image), base = CVPixelBufferGetBaseAddress(image)!
            for y in 0..<height { memcpy(base + y * stride, context.data! + y * width * 4, width * 4) }
            CVPixelBufferUnlockBaseAddress(image, [])
            self?.onPicture?(image)
        }
        timer.resume()
        self.timer = timer
    }

    func stop() {
        timer?.cancel()
        timer = nil
        toneTimer?.cancel()
        toneTimer = nil
    }

    /// A 440 Hz tone, so the checks can recognise it.
    private func startTone() {
        let format = AVAudioFormat(standardFormatWithSampleRate: 48000, channels: 2)!
        var at = 0
        let timer = DispatchSource.makeTimerSource(queue: queue)
        timer.schedule(deadline: .now(), repeating: 0.02)
        timer.setEventHandler { [weak self] in
            let buffer = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: 960)!
            buffer.frameLength = 960
            for i in 0..<960 {
                let value = Float(sin(Double(at + i) * 2 * .pi * 440 / 48000)) * 0.3
                buffer.floatChannelData![0][i] = value
                buffer.floatChannelData![1][i] = value
            }
            at += 960
            self?.onSound?(buffer)
        }
        timer.resume()
        toneTimer = timer
    }
}
