import AVFoundation

/// Turns the Mac's sound into Opus, in packets of 20 ms. Used on one queue.
final class SoundEncoder {
    private let output: (Data) -> Void
    private var converter: AVAudioConverter?
    private var waiting: [AVAudioPCMBuffer] = []

    init(output: @escaping (Data) -> Void) { self.output = output }

    func encode(_ sound: AVAudioPCMBuffer) {
        if converter?.inputFormat != sound.format { open(sound.format) }
        guard let converter else { return }
        waiting.append(sound)
        while true {
            let packet = AVAudioCompressedBuffer(
                format: converter.outputFormat, packetCapacity: 1, maximumPacketSize: max(converter.maximumOutputPacketSize, 1500))
            var error: NSError?
            let status = converter.convert(to: packet, error: &error) { _, state in
                if self.waiting.isEmpty {
                    state.pointee = .noDataNow
                    return nil
                }
                state.pointee = .haveData
                return self.waiting.removeFirst()
            }
            guard status == .haveData, packet.byteLength > 0 else { return }
            output(Data(bytes: packet.data, count: Int(packet.byteLength)))
        }
    }

    private func open(_ input: AVAudioFormat) {
        waiting = []
        var opus = AudioStreamBasicDescription(
            mSampleRate: 48000, mFormatID: kAudioFormatOpus, mFormatFlags: 0, mBytesPerPacket: 0, mFramesPerPacket: 960,
            mBytesPerFrame: 0, mChannelsPerFrame: 2, mBitsPerChannel: 0, mReserved: 0)
        guard let format = AVAudioFormat(streamDescription: &opus), let new = AVAudioConverter(from: input, to: format) else {
            converter = nil
            return log("The sound encoder could not start")
        }
        new.bitRate = 96_000
        converter = new
    }
}
