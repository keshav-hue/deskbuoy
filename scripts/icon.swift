// Draws the app icon: a lifebuoy around a screen. Run from the project folder: swift scripts/icon.swift
// Writes assets/Deskbuoy.icns and docs/icon.png.
import AppKit

func draw(_ size: Int) -> Data {
    let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: size, pixelsHigh: size, bitsPerSample: 8, samplesPerPixel: 4,
                               hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
    NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
    let c = NSGraphicsContext.current!.cgContext
    c.scaleBy(x: CGFloat(size) / 1024, y: CGFloat(size) / 1024)
    func color(_ hex: Int) -> CGColor {
        CGColor(srgbRed: CGFloat(hex >> 16) / 255, green: CGFloat(hex >> 8 & 255) / 255, blue: CGFloat(hex & 255) / 255, alpha: 1)
    }
    let middle = CGPoint(x: 512, y: 512)

    // Background tile, with the margin macOS icons have.
    c.addPath(CGPath(roundedRect: CGRect(x: 100, y: 100, width: 824, height: 824), cornerWidth: 186, cornerHeight: 186, transform: nil))
    c.clip()
    let night = CGGradient(colorsSpace: nil, colors: [color(0x2E2E30), color(0x0B0B0C)] as CFArray, locations: nil)!
    c.drawLinearGradient(night, start: CGPoint(x: 512, y: 924), end: CGPoint(x: 512, y: 100), options: [])

    // Ring: white, with four orange bands.
    c.setLineWidth(118)
    c.setStrokeColor(color(0xF7F5F0))
    c.addArc(center: middle, radius: 283, startAngle: 0, endAngle: .pi * 2, clockwise: false)
    c.strokePath()
    c.setStrokeColor(color(0xF0642D))
    for quarter in 0..<4 {
        let angle = CGFloat(quarter) * .pi / 2 + .pi / 4
        c.addArc(center: middle, radius: 283, startAngle: angle - 0.36, endAngle: angle + 0.36, clockwise: false)
        c.strokePath()
    }

    // Screen with a pointer.
    func box(_ x: CGFloat, _ y: CGFloat, _ w: CGFloat, _ h: CGFloat, _ r: CGFloat, _ fill: Int) {
        c.setFillColor(color(fill))
        c.addPath(CGPath(roundedRect: CGRect(x: x, y: y, width: w, height: h), cornerWidth: r, cornerHeight: r, transform: nil))
        c.fillPath()
    }
    box(374, 432, 276, 190, 22, 0xF7F5F0)
    box(392, 450, 240, 154, 10, 0x161617)
    box(346, 398, 332, 26, 13, 0xF7F5F0)
    c.setFillColor(color(0xF7F5F0))
    let pointer: [(CGFloat, CGFloat)] = [(480, 580), (480, 478), (504, 501), (520, 466), (538, 474), (522, 508), (554, 511)]
    c.addLines(between: pointer.map { CGPoint(x: $0.0, y: $0.1) })
    c.closePath()
    c.fillPath()
    return rep.representation(using: .png, properties: [:])!
}

let set = FileManager.default.temporaryDirectory.appendingPathComponent("Deskbuoy-\(getpid()).iconset")
try FileManager.default.createDirectory(at: set, withIntermediateDirectories: true)
for size in [16, 32, 128, 256, 512] {
    try draw(size).write(to: set.appendingPathComponent("icon_\(size)x\(size).png"))
    try draw(size * 2).write(to: set.appendingPathComponent("icon_\(size)x\(size)@2x.png"))
}
try draw(256).write(to: URL(fileURLWithPath: "docs/icon.png"))
let tool = Process()
tool.executableURL = URL(fileURLWithPath: "/usr/bin/iconutil")
tool.arguments = ["-c", "icns", set.path, "-o", "assets/Deskbuoy.icns"]
try tool.run()
tool.waitUntilExit()
try FileManager.default.removeItem(at: set)
exit(tool.terminationStatus)
