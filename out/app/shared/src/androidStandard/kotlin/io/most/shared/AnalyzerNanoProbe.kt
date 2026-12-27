package io.most.shared

import com.google.mlkit.genai.common.FeatureStatus
import com.google.mlkit.genai.prompt.GenerativeModel
import com.google.mlkit.genai.prompt.Generation
import com.google.mlkit.genai.prompt.TextPart
import com.google.mlkit.genai.prompt.generateContentRequest
import kotlinx.coroutines.withTimeout

/** Development probe only. Uses an already available local model, with no download path. */
internal object AnalyzerNanoProbe {
    internal data class Count(val input: Int, val capacity: Int)

    private suspend fun readyModel(): GenerativeModel = Generation.getClient().also {
        check(it.checkStatus() == FeatureStatus.AVAILABLE) { "Local model unavailable" }
    }

    private fun request(prompt: String, outputTokens: Int) = generateContentRequest(TextPart(prompt)) {
        candidateCount = 1
        maxOutputTokens = outputTokens
        temperature = 0f
        enableThinking = false
    }

    suspend fun count(prompt: String): Count = withTimeout(20_000) {
        val model = readyModel()
        Count(model.countTokens(request(prompt, 1024)).totalTokens, model.getTokenLimit())
    }

    suspend fun generate(prompt: String, outputTokens: Int): String = withTimeout(20_000) {
        require(outputTokens in 1..1024)
        val model = readyModel()
        val request = request(prompt, outputTokens)
        val count = model.countTokens(request).totalTokens
        check(count in 1..2000 && count <= model.getTokenLimit() - outputTokens) { "Local model budget exceeded" }
        checkNotNull(model.generateContent(request).candidates.singleOrNull()?.text)
    }
}
