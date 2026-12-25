import Foundation
import FoundationModels

// Development probe only. The running host does not register this engine.
@available(macOS 26.4, *)
struct AnalyzerFoundationModelsProbe {
    private let model = SystemLanguageModel.default

    func count(_ prompt: String) async throws -> (input: Int, capacity: Int) {
        try Task.checkCancellation()
        guard case .available = model.availability else { throw ProbeError.unavailable }
        return (try await model.tokenCount(for: Prompt(prompt)), model.contextSize)
    }

    func generate(_ prompt: String, maxOutputTokens: Int) async throws -> String {
        guard (1...1024).contains(maxOutputTokens) else { throw ProbeError.budget }
        let tokens = try await count(prompt)
        guard tokens.input > 0, tokens.input <= 2000,
              tokens.input <= tokens.capacity - maxOutputTokens else { throw ProbeError.budget }
        let session = LanguageModelSession(model: model)
        let response = try await session.respond(to: prompt, options: GenerationOptions(
            temperature: 0, maximumResponseTokens: maxOutputTokens
        ))
        try Task.checkCancellation()
        return response.content
    }

    enum ProbeError: Error { case unavailable, budget }
}
