// Draws the picture shown when the project is shared. Run from the project folder: swift scripts/social.swift
import AppKit

let size = NSSize(width: 1280, height: 640)
let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 1280, pixelsHigh: 640, bitsPerSample: 8, samplesPerPixel: 4,
                           hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
NSColor(srgbRed: 0.965, green: 0.955, blue: 0.93, alpha: 1).setFill()
NSRect(origin: .zero, size: size).fill()
NSImage(contentsOfFile: "assets/Deskbuoy.icns")!.draw(in: NSRect(x: 60, y: 130, width: 380, height: 380))

func write(_ text: String, _ size: CGFloat, _ weight: NSFont.Weight, _ gray: CGFloat, _ y: CGFloat) {
    text.draw(at: NSPoint(x: 480, y: y), withAttributes: [
        .font: NSFont.systemFont(ofSize: size, weight: weight), .foregroundColor: NSColor(white: gray, alpha: 1)])
}
write("Deskbuoy", 92, .bold, 0.08, 370)
write("Remote desktop for Mac,", 50, .medium, 0.15, 290)
write("in any web browser", 50, .medium, 0.15, 228)
write("Free and open source. Nothing to install on your phone.", 27, .regular, 0.33, 160)
try rep.representation(using: .png, properties: [:])!.write(to: URL(fileURLWithPath: "docs/social.png"))
