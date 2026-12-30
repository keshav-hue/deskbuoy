import CoreGraphics
import CoreVideo
import Foundation
import ImageIO
import IOKit.pwr_mgt

/// Turns screen pictures into small updates for one viewer: only the parts that changed, first
/// quickly at lower quality, then sharper once they stop changing. All state is used on `queue`.
///
/// Update format, big-endian: screen width u16, height u16, part count u8,
/// then for each part: x u16, y u16, width u16, height u16, byte count u32, JPEG bytes.
final class ScreenFeed {
    static let bitmapInfo = CGBitmapInfo(rawValue: CGImageAlphaInfo.noneSkipFirst.rawValue).union(.byteOrder32Little)
    private static let tile = 64
    private static let maxAhead = 3
    /// Bytes on their way to the phone before waiting. This keeps the delay short on slow links.
    private static let maxBytesAhead = 100_000
    private static let maxParts = 6

    private struct Viewer {
        let id: Int
        let update: (Data) -> Void
        let problem: (SourceProblem) -> Void
        /// Sizes of updates the phone has not drawn yet.
        var onTheWay: [Int] = []
        var shown: Picture?
        /// Tiles sent at lower quality, and when each last changed.
        var soft: [Int: Date] = [:]

        var canSend: Bool {
            onTheWay.isEmpty
                || (onTheWay.count < ScreenFeed.maxAhead && onTheWay.reduce(0, +) < ScreenFeed.maxBytesAhead)
        }
    }

    let queue = DispatchQueue(label: "deskbuoy.capture", qos: .userInitiated)
    private let source: FrameSource
    private var viewer: Viewer?
    private var latest: Picture?
    private var timer: DispatchSourceTimer?
    private var displayAwake = IOPMAssertionID(0)

    init(fake: Bool) {
        source = fake ? FakeSource(queue: queue) : ScreenSource(queue: queue)
        source.onPicture = { [weak self] image in
            guard let self else { return }
            if self.isDirect { return self.encode(image) }
            self.latest = Picture(image)
            self.sendChanges()
        }
        source.onSound = { [weak self] in self?.soundEncoder?.encode($0) }
        source.onProblem = { [weak self] in self?.viewer?.problem($0) }
    }

    func view(id: Int, width: Int, update: @escaping (Data) -> Void, problem: @escaping (SourceProblem) -> Void) {
        queue.async { [self] in
            sharp = width > 1024
            if viewer?.id == id, isDirect { return startSource() }
            if viewer?.id != id { endDirect() }
            viewer = Viewer(id: id, update: update, problem: problem)
            latest = nil
            wakeDisplay()
            startSource()
            guard timer == nil else { return }
            let timer = DispatchSource.makeTimerSource(queue: queue)
            timer.schedule(deadline: .now() + 0.5, repeating: 0.5)
            timer.setEventHandler { [weak self] in
                guard let self else { return }
                if self.isDirect { self.sharpenVideo() } else { self.sharpen() }
            }
            timer.resume()
            self.timer = timer
        }
    }

    /// Shows the screen chosen in `Displays` from now on.
    func screenChanged(id: Int) {
        queue.async { [self] in
            guard viewer?.id == id else { return }
            (lastImage, latest) = (nil, nil)
            startSource()
        }
    }

    func ready(id: Int) {
        queue.async { [self] in
            guard viewer?.id == id, !isDirect else { return }
            if !viewer!.onTheWay.isEmpty { viewer!.onTheWay.removeFirst() }
            sendChanges()
            sharpen()
        }
    }

    func leave(id: Int) {
        queue.async { [self] in
            guard viewer?.id == id else { return }
            endDirect()
            viewer = nil
            latest = nil
            source.stop()
            timer?.cancel()
            timer = nil
            if displayAwake != 0 { IOPMAssertionRelease(displayAwake); displayAwake = 0 }
        }
    }

    // MARK: Direct video

    private var sharp = false
    private var direct: DirectVideo?
    private var encoder: VideoEncoder?
    private var soundEncoder: SoundEncoder?
    private var soundWanted = false
    private var isDirect = false
    private var small = false
    private var smallChanged = Date.distantPast
    private var lastImage: CVPixelBuffer?
    private var lastImageTime = Date.distantPast
    private var repeats = 0

    private func startSource() {
        guard isDirect else { return source.start(width: sharp ? 1600 : 1024, rate: 20, sound: false) }
        let screen = Displays.current.bounds, longest = Int(max(screen.width, screen.height, 512)) * 2
        source.start(width: small ? 960 : min(sharp ? 1920 : 1440, longest) / 16 * 16, rate: 30, sound: soundWanted)
    }

    /// Sound needs the direct connection. It is off for every new connection until the viewer asks.
    func sound(id: Int, on: Bool) {
        queue.async { [self] in
            guard viewer?.id == id, isDirect, on != soundWanted else { return }
            soundWanted = on
            let session = direct
            soundEncoder = on ? SoundEncoder { [weak session] in session?.sound($0) } : nil
            startSource()
        }
    }

    /// Handles a connection message from the viewer's page. A new offer replaces an earlier session.
    /// `event` is called with what the page or the server must know.
    func signal(id: Int, _ json: String, event: @escaping (DirectVideo.Event) -> Void) {
        queue.async { [self] in
            guard viewer?.id == id else { return }
            if json.contains("\"offer\"") {
                endDirect()
                direct = DirectVideo(queue: queue) { [weak self] in self?.handle($0, event) }
                if direct == nil { return event(.ended) }
            }
            direct?.signal(json)
        }
    }

    func stopDirect(id: Int) {
        queue.async { [self] in
            if viewer?.id == id, direct != nil { backToPictures() }
        }
    }

    private func handle(_ event: DirectVideo.Event, _ report: (DirectVideo.Event) -> Void) {
        switch event {
        case .connected:
            guard !isDirect, let direct else { return }
            isDirect = true
            (small, repeats, lastImage, latest) = (false, 0, nil, nil)
            encoder = VideoEncoder { [weak self, weak direct] time, picture in
                // After a dropped picture, the next one must be complete again.
                if direct?.video(time, picture) == false { self?.queue.async { self?.encoder?.requestKey() } }
            }
            startSource()
            report(event)
        case .keyWanted:
            encoder?.requestKey()
            if let lastImage { encoder?.encode(lastImage) }
        case .bitrate(let bits):
            encoder?.setBitrate(bits)
            // A smaller picture stays readable longer on a slow connection.
            let wanted = small ? bits < 1_500_000 : bits < 700_000
            if isDirect, wanted != small, Date().timeIntervalSince(smallChanged) > 5 {
                (small, smallChanged) = (wanted, Date())
                startSource()
            }
        case .ended:
            backToPictures()
            report(event)
        case .signal, .input: report(event)
        }
    }

    private func encode(_ image: CVPixelBuffer) {
        (lastImage, lastImageTime, repeats) = (image, Date(), 0)
        encoder?.encode(image)
    }

    /// Sends a still picture a few more times, so the video settles into sharp text.
    private func sharpenVideo() {
        guard let lastImage, repeats < 5, Date().timeIntervalSince(lastImageTime) > 0.2 else { return }
        repeats += 1
        encoder?.encode(lastImage)
    }

    private func endDirect() {
        direct?.stop()
        encoder?.close()
        (direct, encoder, lastImage, isDirect) = (nil, nil, nil, false)
        (soundEncoder, soundWanted) = (nil, false)
    }

    private func backToPictures() {
        let wasDirect = isDirect
        endDirect()
        guard wasDirect, viewer != nil else { return }
        viewer!.shown = nil
        viewer!.onTheWay = []
        viewer!.soft = [:]
        startSource()
    }

    private func wakeDisplay() {
        var activity = IOPMAssertionID(0)
        IOPMAssertionDeclareUserActivity("Deskbuoy viewer" as CFString, kIOPMUserActiveRemote, &activity)
        guard displayAwake == 0 else { return }
        IOPMAssertionCreateWithName(
            kIOPMAssertionTypePreventUserIdleDisplaySleep as CFString, IOPMAssertionLevel(kIOPMAssertionLevelOn),
            "Deskbuoy viewer" as CFString, &displayAwake)
    }

    private func sendChanges() {
        guard let now = latest, let current = viewer, current.canSend else { return }
        let changed = changedTiles(from: current.shown, to: now)
        guard !changed.isEmpty else { return }
        send(changed, of: now, sharp: false)
        let time = Date()
        for tile in changed { viewer!.soft[tile] = time }
        viewer!.shown = now
    }

    /// Resend settled parts at better quality, so text becomes easy to read.
    private func sharpen() {
        guard let current = viewer, current.canSend, let shown = current.shown else { return }
        let now = Date()
        let settled = current.soft.filter { now.timeIntervalSince($0.value) > 0.7 }.keys.sorted()
        guard !settled.isEmpty else { return }
        // A strip at a time, so new changes never wait behind one huge picture.
        let strip = Set(settled.prefix(columns(shown) * 2))
        send(strip, of: shown, sharp: true)
        for tile in strip { viewer!.soft[tile] = nil }
    }

    private func send(_ tiles: Set<Int>, of picture: Picture, sharp: Bool) {
        guard let provider = CGDataProvider(data: picture.pixels as CFData),
              let image = CGImage(
                width: picture.width, height: picture.height, bitsPerComponent: 8, bitsPerPixel: 32,
                bytesPerRow: picture.width * 4, space: CGColorSpace(name: CGColorSpace.sRGB)!,
                bitmapInfo: Self.bitmapInfo, provider: provider, decode: nil,
                shouldInterpolate: false, intent: .defaultIntent) else { return }
        let parts = areas(tiles, in: picture).compactMap { area in
            image.cropping(to: area).flatMap { part -> Data? in
                if sharp { return jpeg(part, quality: 0.75) }
                // Large moving areas in sharper mode go out at half size first. The page stretches them.
                let large = picture.width > 1024 && area.width * area.height > 200_000
                return jpeg(large ? half(part) ?? part : part, quality: large ? 0.45 : 0.35)
            }.map { (area, $0) }
        }
        var message = Data()
        func put(_ value: Int, _ bytes: Int) {
            for shift in (0..<bytes).reversed() { message.append(UInt8((value >> (shift * 8)) & 0xFF)) }
        }
        put(picture.width, 2); put(picture.height, 2); put(parts.count, 1)
        for (area, data) in parts {
            put(Int(area.minX), 2); put(Int(area.minY), 2); put(Int(area.width), 2); put(Int(area.height), 2)
            put(data.count, 4)
            message.append(data)
        }
        viewer!.onTheWay.append(message.count)
        viewer!.update(message)
    }

    private func half(_ image: CGImage) -> CGImage? {
        let width = image.width / 2, height = image.height / 2
        guard let context = CGContext(
            data: nil, width: width, height: height, bitsPerComponent: 8, bytesPerRow: 0,
            space: CGColorSpace(name: CGColorSpace.sRGB)!, bitmapInfo: Self.bitmapInfo.rawValue) else { return nil }
        context.interpolationQuality = .medium
        context.draw(image, in: CGRect(x: 0, y: 0, width: width, height: height))
        return context.makeImage()
    }

    private func jpeg(_ image: CGImage, quality: Double) -> Data? {
        let out = NSMutableData()
        guard let dest = CGImageDestinationCreateWithData(out, "public.jpeg" as CFString, 1, nil) else { return nil }
        CGImageDestinationAddImage(dest, image, [kCGImageDestinationLossyCompressionQuality: quality] as CFDictionary)
        return CGImageDestinationFinalize(dest) ? out as Data : nil
    }

    private func columns(_ picture: Picture) -> Int { (picture.width + Self.tile - 1) / Self.tile }
    private func rows(_ picture: Picture) -> Int { (picture.height + Self.tile - 1) / Self.tile }

    private func changedTiles(from old: Picture?, to new: Picture) -> Set<Int> {
        let columns = columns(new), rows = rows(new)
        guard let old, old.width == new.width, old.height == new.height else { return Set(0..<columns * rows) }
        var changed: Set<Int> = []
        let stride = new.width * 4
        old.pixels.withUnsafeBytes { a in
            new.pixels.withUnsafeBytes { b in
                for y in 0..<new.height {
                    let line = y * stride
                    if memcmp(a.baseAddress! + line, b.baseAddress! + line, stride) == 0 { continue }
                    for column in 0..<columns {
                        let start = line + column * Self.tile * 4
                        let count = min(Self.tile * 4, line + stride - start)
                        if memcmp(a.baseAddress! + start, b.baseAddress! + start, count) != 0 {
                            changed.insert(y / Self.tile * columns + column)
                        }
                    }
                }
            }
        }
        return changed
    }

    /// Groups touching tiles into rectangles. Many scattered ones are sent as a single rectangle.
    private func areas(_ tiles: Set<Int>, in picture: Picture) -> [CGRect] {
        let columns = columns(picture)
        let bounds = CGRect(x: 0, y: 0, width: picture.width, height: picture.height)
        var left = tiles, groups: [CGRect] = []
        while let first = left.popFirst() {
            var stack = [first], area = CGRect.null
            while let tile = stack.popLast() {
                let x = tile % columns, y = tile / columns
                area = area.union(CGRect(x: x * Self.tile, y: y * Self.tile, width: Self.tile, height: Self.tile))
                var near = [tile - columns, tile + columns]
                if x > 0 { near.append(tile - 1) }
                if x < columns - 1 { near.append(tile + 1) }
                for next in near where left.remove(next) != nil { stack.append(next) }
            }
            groups.append(area.intersection(bounds))
        }
        return groups.count <= Self.maxParts ? groups : [groups.reduce(CGRect.null) { $0.union($1) }]
    }
}
