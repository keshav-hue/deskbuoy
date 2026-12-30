import AppKit
import AVFoundation
import CoreMedia
import ScreenCaptureKit

/// One picture of the screen: tightly packed BGRA pixels.
struct Picture {
    let width: Int
    let height: Int
    let pixels: Data

    init(_ image: CVPixelBuffer) {
        CVPixelBufferLockBaseAddress(image, .readOnly)
        defer { CVPixelBufferUnlockBaseAddress(image, .readOnly) }
        let base = CVPixelBufferGetBaseAddress(image)!, stride = CVPixelBufferGetBytesPerRow(image)
        let width = CVPixelBufferGetWidth(image), height = CVPixelBufferGetHeight(image)
        var pixels = Data(count: width * height * 4)
        pixels.withUnsafeMutableBytes { out in
            for y in 0..<height { memcpy(out.baseAddress! + y * width * 4, base + y * stride, width * 4) }
        }
        (self.width, self.height, self.pixels) = (width, height, pixels)
    }
}

enum SourceProblem: String { case permission, capture }

protocol FrameSource: AnyObject {
    /// `width` is the longer side of the picture. The screen is `Displays.current`.
    /// Called with BGRA pictures, only when something changed.
    var onPicture: ((CVPixelBuffer) -> Void)? { get set }
    var onProblem: ((SourceProblem) -> Void)? { get set }
    /// The Mac's sound, only when started with `sound`.
    var onSound: ((AVAudioPCMBuffer) -> Void)? { get set }
    func start(width: Int, rate: Int, sound: Bool)
    func stop()
}

/// The real screen. Captures only between start and stop. Used on `queue` only.
final class ScreenSource: NSObject, FrameSource, SCStreamOutput, SCStreamDelegate {
    var onPicture: ((CVPixelBuffer) -> Void)?
    var onProblem: ((SourceProblem) -> Void)?
    var onSound: ((AVAudioPCMBuffer) -> Void)?
    private let queue: DispatchQueue
    private var stream: SCStream?
    private var run = 0
    private var wantedWidth: Int?
    private var rate = 20
    private var sound = false
    private var gotPicture = false

    init(queue: DispatchQueue) { self.queue = queue }

    func start(width: Int, rate: Int, sound: Bool) {
        stop()
        (wantedWidth, self.rate, self.sound) = (width, rate, sound)
        guard CGPreflightScreenCaptureAccess() else {
            onProblem?(.permission)
            return retry(run)
        }
        let current = run
        SCShareableContent.getExcludingDesktopWindows(false, onScreenWindowsOnly: true) { [weak self] content, error in
            self?.queue.async { self?.begin(content, error, width: width, run: current) }
        }
    }

    func stop() {
        run += 1
        wantedWidth = nil
        stream?.stopCapture { _ in }
        stream = nil
    }

    private func begin(_ content: SCShareableContent?, _ error: Error?, width: Int, run current: Int) {
        guard current == run else { return }
        let wanted = Displays.current
        guard let display = content?.displays.first(where: { $0.displayID == wanted.id }), display.width > 0 else {
            return failed("no display available\(error.map { ": \($0.localizedDescription)" } ?? "")", current)
        }
        let config = SCStreamConfiguration()
        (config.width, config.height) = Displays.size(display.frame, longest: width)
        config.pixelFormat = kCVPixelFormatType_32BGRA
        config.colorSpaceName = CGColorSpace.sRGB
        config.minimumFrameInterval = CMTime(value: 1, timescale: CMTimeScale(rate))
        config.queueDepth = 6  // one stays in use for sharpening the video
        config.showsCursor = true
        if sound {
            config.capturesAudio = true
            (config.sampleRate, config.channelCount) = (48000, 2)
        }

        let new = SCStream(filter: SCContentFilter(display: display, excludingWindows: []), configuration: config, delegate: self)
        do {
            try new.addStreamOutput(self, type: .screen, sampleHandlerQueue: queue)
            if sound { try new.addStreamOutput(self, type: .audio, sampleHandlerQueue: queue) }
        } catch {
            return failed(error.localizedDescription, current)
        }
        stream = new
        gotPicture = false
        queue.asyncAfter(deadline: .now() + 6) { [weak self] in
            guard let self, current == self.run, !self.gotPicture, self.stream === new else { return }
            new.stopCapture { _ in }
            self.failed("no picture arrived", current)
        }
        new.startCapture { [weak self] error in
            guard let error else { return }
            self?.queue.async { self?.failed(error.localizedDescription, current) }
        }
    }

    private func failed(_ reason: String, _ current: Int) {
        guard current == run else { return }
        log("Screen capture problem: \(reason)")
        stream = nil
        onProblem?(.capture)
        retry(current)
    }

    private func retry(_ current: Int) {
        queue.asyncAfter(deadline: .now() + 2) { [weak self] in
            guard let self, current == self.run, let width = self.wantedWidth else { return }
            self.start(width: width, rate: self.rate, sound: self.sound)
        }
    }

    func stream(_ stream: SCStream, didStopWithError error: Error) {
        queue.async { [self] in
            if stream === self.stream { failed(error.localizedDescription, run) }
        }
    }

    func stream(_ stream: SCStream, didOutputSampleBuffer sample: CMSampleBuffer, of type: SCStreamOutputType) {
        if type == .audio, stream === self.stream { return heard(sample) }
        guard stream === self.stream, type == .screen,
              let info = CMSampleBufferGetSampleAttachmentsArray(sample, createIfNecessary: false) as? [[SCStreamFrameInfo: Any]],
              let status = info.first?[.status] as? Int, status == SCFrameStatus.complete.rawValue,
              let image = CMSampleBufferGetImageBuffer(sample) else { return }
        gotPicture = true
        onPicture?(image)
    }

    private func heard(_ sample: CMSampleBuffer) {
        guard let description = CMSampleBufferGetFormatDescription(sample) else { return }
        let format = AVAudioFormat(cmAudioFormatDescription: description)
        let frames = AVAudioFrameCount(CMSampleBufferGetNumSamples(sample))
        guard frames > 0, let buffer = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: frames) else { return }
        buffer.frameLength = frames
        guard CMSampleBufferCopyPCMDataIntoAudioBufferList(
            sample, at: 0, frameCount: Int32(frames), into: buffer.mutableAudioBufferList) == noErr else { return }
        onSound?(buffer)
    }
}
