import CoreMedia
import Foundation
import VideoToolbox

/// Turns screen pictures into H.264 with as little delay as possible. Used on one queue.
final class VideoEncoder {
    /// Called on an encoder thread with the capture time in microseconds and one Annex B picture.
    private let output: (UInt64, Data) -> Void
    private var session: VTCompressionSession?
    private var size = (width: 0, height: 0)
    private var bitrate = 2_500_000
    private var keyWanted = true
    private var lastTime: UInt64 = 0

    init(output: @escaping (UInt64, Data) -> Void) { self.output = output }

    deinit { close() }

    func requestKey() { keyWanted = true }

    func setBitrate(_ bits: Int) {
        guard abs(bits - bitrate) > bitrate / 20 else { return }
        bitrate = bits
        if let session { apply(kVTCompressionPropertyKey_AverageBitRate, bits as CFNumber, session) }
    }

    func encode(_ picture: CVPixelBuffer) {
        let width = CVPixelBufferGetWidth(picture), height = CVPixelBufferGetHeight(picture)
        if session == nil || size != (width, height) { open(width, height) }
        guard let session else { return }
        // Times must always grow, also when the same picture is sent again to sharpen it.
        lastTime = max(DispatchTime.now().uptimeNanoseconds / 1000, lastTime + 1)
        let time = lastTime
        let options = keyWanted ? [kVTEncodeFrameOptionKey_ForceKeyFrame: true] as CFDictionary : nil
        keyWanted = false
        let output = output
        VTCompressionSessionEncodeFrame(
            session, imageBuffer: picture, presentationTimeStamp: CMTime(value: CMTimeValue(time), timescale: 1_000_000),
            duration: .invalid, frameProperties: options, infoFlagsOut: nil
        ) { status, _, sample in
            if status == noErr, let sample, let data = Self.annexB(sample) { output(time, data) }
        }
    }

    func close() {
        if let session { VTCompressionSessionInvalidate(session) }
        session = nil
    }

    private func open(_ width: Int, _ height: Int) {
        close()
        size = (width, height)
        keyWanted = true
        let fast = [kVTVideoEncoderSpecification_EnableLowLatencyRateControl: true] as CFDictionary
        var new: VTCompressionSession?
        for specification in [fast, nil] where new == nil {
            VTCompressionSessionCreate(
                allocator: nil, width: Int32(width), height: Int32(height), codecType: kCMVideoCodecType_H264,
                encoderSpecification: specification, imageBufferAttributes: nil, compressedDataAllocator: nil,
                outputCallback: nil, refcon: nil, compressionSessionOut: &new)
        }
        guard let new else { return log("The video encoder could not start") }
        apply(kVTCompressionPropertyKey_RealTime, kCFBooleanTrue, new)
        apply(kVTCompressionPropertyKey_AllowFrameReordering, kCFBooleanFalse, new)
        apply(kVTCompressionPropertyKey_ProfileLevel, kVTProfileLevel_H264_ConstrainedBaseline_AutoLevel, new)
        apply(kVTCompressionPropertyKey_AverageBitRate, bitrate as CFNumber, new)
        apply(kVTCompressionPropertyKey_ExpectedFrameRate, 30 as CFNumber, new)
        // Complete pictures are large, so they are only sent when the browser asks.
        apply(kVTCompressionPropertyKey_MaxKeyFrameInterval, 100_000 as CFNumber, new)
        apply(kVTCompressionPropertyKey_ColorPrimaries, kCMFormatDescriptionColorPrimaries_ITU_R_709_2, new)
        apply(kVTCompressionPropertyKey_TransferFunction, kCMFormatDescriptionTransferFunction_ITU_R_709_2, new)
        apply(kVTCompressionPropertyKey_YCbCrMatrix, kCMFormatDescriptionYCbCrMatrix_ITU_R_709_2, new)
        VTCompressionSessionPrepareToEncodeFrames(new)
        session = new
    }

    private func apply(_ key: CFString, _ value: CFTypeRef, _ session: VTCompressionSession) {
        let status = VTSessionSetProperty(session, key: key, value: value)
        if status != noErr { log("Video encoder setting \(key) was not accepted (\(status))") }
    }

    /// Browsers expect start codes between the parts, and the picture settings before each complete picture.
    private static func annexB(_ sample: CMSampleBuffer) -> Data? {
        guard let block = CMSampleBufferGetDataBuffer(sample) else { return nil }
        let start: [UInt8] = [0, 0, 0, 1]
        var out = Data()
        let info = (CMSampleBufferGetSampleAttachmentsArray(sample, createIfNecessary: false) as? [[CFString: Any]])?.first
        if info?[kCMSampleAttachmentKey_NotSync] as? Bool != true, let format = CMSampleBufferGetFormatDescription(sample) {
            for index in 0..<2 {
                var set: UnsafePointer<UInt8>?, length = 0
                guard CMVideoFormatDescriptionGetH264ParameterSetAtIndex(
                    format, parameterSetIndex: index, parameterSetPointerOut: &set, parameterSetSizeOut: &length,
                    parameterSetCountOut: nil, nalUnitHeaderLengthOut: nil) == noErr, let set else { return nil }
                out.append(contentsOf: start)
                out.append(set, count: length)
            }
        }
        guard let bytes = try? block.dataBytes() else { return nil }
        var at = 0
        while at + 4 <= bytes.count {
            let length = bytes[at..<at + 4].reduce(0) { $0 << 8 | Int($1) }
            guard length > 0, at + 4 + length <= bytes.count else { break }
            out.append(contentsOf: start)
            out.append(bytes[(at + 4)..<(at + 4 + length)])
            at += 4 + length
        }
        return out
    }
}
