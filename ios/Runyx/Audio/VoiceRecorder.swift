import AVFoundation

enum VoiceRecorderError: LocalizedError {
    case noRecordingInProgress
    var errorDescription: String? {
        switch self {
        case .noRecordingInProgress: return "no recording in progress"
        }
    }
}

/// Records a push-to-talk clip and uploads it to the paired PC's
/// transcription endpoint via RunyxClient. Mirrors
/// android/.../VoiceRecorder.kt: AAC audio in an .m4a container, same
/// as Android's MediaRecorder output, so the daemon's transcription
/// path needs no per-platform handling.
@MainActor
final class VoiceRecorder: NSObject {
    private var recorder: AVAudioRecorder?
    private var outputURL: URL?

    /// Requests microphone permission if not already decided, then
    /// starts recording. Throws if permission is denied or recording
    /// can't start.
    func start() async throws {
        let granted = await requestMicrophonePermission()
        guard granted else {
            throw NSError(domain: "VoiceRecorder", code: 1, userInfo: [
                NSLocalizedDescriptionKey: "Microphone access was denied. Enable it in Settings to use voice input.",
            ])
        }

        let session = AVAudioSession.sharedInstance()
        try session.setCategory(.playAndRecord, mode: .default, options: [.defaultToSpeaker])
        try session.setActive(true)

        let url = FileManager.default.temporaryDirectory
            .appendingPathComponent("runyx_rec_\(UUID().uuidString)")
            .appendingPathExtension("m4a")
        outputURL = url

        let settings: [String: Any] = [
            AVFormatIDKey: Int(kAudioFormatMPEG4AAC),
            AVSampleRateKey: 44100,
            AVNumberOfChannelsKey: 1,
            AVEncoderAudioQualityKey: AVAudioQuality.medium.rawValue,
        ]
        let r = try AVAudioRecorder(url: url, settings: settings)
        r.prepareToRecord()
        r.record()
        recorder = r
    }

    /// Stops recording and uploads the clip via `client`, returning the
    /// transcribed text.
    func stopAndTranscribe(client: RunyxClient) async throws -> String {
        guard let r = recorder, let url = outputURL else {
            throw VoiceRecorderError.noRecordingInProgress
        }
        r.stop()
        recorder = nil
        outputURL = nil
        defer { try? FileManager.default.removeItem(at: url) }
        return try await client.transcribe(audioFileURL: url)
    }

    /// Cancels an in-progress recording without transcribing it.
    func cancel() {
        recorder?.stop()
        recorder = nil
        if let url = outputURL {
            try? FileManager.default.removeItem(at: url)
        }
        outputURL = nil
    }

    private func requestMicrophonePermission() async -> Bool {
        await withCheckedContinuation { continuation in
            AVAudioApplication.requestRecordPermission { granted in
                continuation.resume(returning: granted)
            }
        }
    }
}
