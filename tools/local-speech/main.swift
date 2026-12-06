import AVFoundation
import Foundation
import Speech

@available(macOS 26.0, *)
func run() async throws {
    let args = CommandLine.arguments
    if args.count < 3 { throw CocoaError(.fileReadInvalidFileName) }
    let requested = Locale(identifier: args[2])
    guard let locale = await SpeechTranscriber.supportedLocale(equivalentTo: requested) else {
        if args[1] == "status" { print("unsupported"); return }
        throw CocoaError(.featureUnsupported)
    }
    let transcriber = SpeechTranscriber(locale: locale, preset: .transcription)
    let status = await AssetInventory.status(forModules: [transcriber])
    if args[1] == "status" { print(String(describing: status)); return }
    guard args[1] == "transcribe", args.count == 4, status == .installed else {
        FileHandle.standardError.write(Data("On-device locale asset is unavailable. No download was requested.\n".utf8))
        throw CocoaError(.fileReadNoSuchFile)
    }
    let audio = try AVAudioFile(forReading: URL(fileURLWithPath: args[3]))
    let analyzer = try await SpeechAnalyzer(inputAudioFile: audio, modules: [transcriber], finishAfterFile: true)
    struct Segment: Encodable {
        var start: Double
        var end: Double
        var text: String
    }
    for try await result in transcriber.results {
        let segment = Segment(start: result.range.start.seconds, end: result.range.end.seconds,
                              text: String(result.text.characters))
        if segment.start.isFinite, segment.end.isFinite {
            print(String(decoding: try JSONEncoder().encode(segment), as: UTF8.self))
            fflush(stdout)
        }
    }
    await analyzer.cancelAndFinishNow()
}

do {
    if #available(macOS 26.0, *) {
        try await run()
    } else {
        throw CocoaError(.featureUnsupported)
    }
} catch {
    FileHandle.standardError.write(Data("\(error)\n".utf8))
    exit(1)
}
