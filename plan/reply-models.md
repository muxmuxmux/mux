# Suggested replies: sentence embeddings and a local LLM (research, 2026-11-24)

Reference for two decisions on [suggested-replies.md](../suggested-replies.md). Nothing here is
intended behaviour until it moves into the docs. Sizes and licences come from the Hugging Face
API, the model cards and Maven metadata on 2026-11-24. Anything not confirmed is marked
**[unverified]**.

## What the replay says first

The replay (`replies.CalibrateWith`) on the user's own two years of history has 307 answered
messages after the 50 it only learns from. In only **31** of them (10 %) was the reply a phrase
the bank already held as a candidate. No ranking model can score a hit on the other 276, because
the user answered them with a long message, media or a phrase he had used once before. So a
better similarity model can only move hits within those 31, and the hit rate is capped near 10 %
of answered messages. More data per phrase (time) raises the cap more than a bigger model does.

Measured on that replay (hits are turns where a shown chip was his actual reply):

| Threshold | Naive Bayes: shown / hits | + similar messages (lexical, kNN 0.5): shown / hits |
|---|---|---|
| 5 % | 127 / 8 | 100 / 12 |
| 10 % | 73 / 6 | 48 / 7 |
| 15 % | 48 / 4 | 34 / 4 |
| 20 % | 32 / 2 | 20 / 2 |
| 40 % | 14 / 2 | 5 / 1 |

Adding the online softmax regression (weight 0.2 beside kNN 0.5) gave 87 / 9 at 5 % and 41 / 6 at
10 %, no better than kNN alone, so it ships at weight 0.

## 1. Multilingual sentence embeddings

Decided on 2026-11-25: the static `blink-multilingual-64M` table, in the Go core, is now intended
behaviour, in [suggested-replies.md](../suggested-replies.md#language-model) with its replay. What
follows is the research behind it.

| Model | Licence | Size (int8) | Slovak | Runtime |
|---|---|---|---|---|
| `intfloat/multilingual-e5-small` | MIT | 118 MB ONNX (470 MB fp32) | yes | ONNX Runtime + XLM-R SentencePiece (250k vocab) |
| `sentence-transformers/paraphrase-multilingual-MiniLM-L12-v2` | Apache-2.0 | 118 MB ONNX `qint8_arm64` | yes | same |
| `minishlab/blink-multilingual-64M` (static) | MIT | 256 MB fp32 table, about 64 MB at int8 | yes | none: WordPiece, then the mean of token rows |
| `minishlab/potion-multilingual-128M` (static) | MIT | 512 MB fp32 | yes | none, but needs a Unigram tokenizer |

- Neither transformer fits the 20–50 MB goal as published: most of their 118 MB is the 250k-token
  embedding matrix. An English and Slovak vocabulary prune of e5-small or MiniLM-L12 would land at
  about 25–35 MB (an English and French prune of e5-small, `rolf-mozilla/multilingual-e5-small-enfr-pruned-q8`,
  is 29 MB). No ready-made English and Slovak prune exists, so we would build and host it, which
  needs a release artifact the user publishes.
- **Recommended: a static model in the Go core.** `blink-multilingual-64M` is a lookup table, so an
  embedding is tokenize, average, normalise: pure Go, no ML runtime, no cgo, the same code on
  Android and macOS, and it plugs into the `replies.Embedder` interface the lexical vectors use
  today. Trimmed to the tokens seen in English and Slovak and stored as int8, it is about 15–30 MB
  **[estimate]**. Its Slovak quality on short chat messages is **[unverified]**; the replay above
  is the test.
- **Where it runs.** The core, not Kotlin: the core ranks notifications without the UI (the
  learned suggestions are computed when a notification is posted), the vectors live beside the bank
  in `most.db`, and the Mac build gets it for free. A transformer would change this: ONNX Runtime
  Android is `com.microsoft.onnxruntime:onnxruntime-android` 1.32.0 (MIT, 59 MB AAR for all ABIs,
  roughly 15–20 MB for arm64 **[unverified]**), driven from Kotlin, with the core asking the app
  for vectors over the existing API. Pure-Go transformer inference (`gonnx`, `onnx-gomlx`) is not
  practical.
- **Delivery.** Download on first use, on Wi-Fi only, behind a setting ("Better suggestions:
  download a 25 MB language model"), checked against a sha256 pinned in `deps.lock`, with the
  licence added to NOTICE. Until it is there, the lexical vectors keep working. A model change
  re-embeds the answered messages in the background, on the charger (see battery.md).
- **Open decision for the user:** whether a 15–30 MB download is worth it, given the 10 % ceiling
  above. The lexical vectors already catch rephrasings of the same words; an embedding adds
  paraphrases across words and languages ("Prídeš večer?" near "Coming tonight?").

## 2. "Write a reply" with a local LLM

- **Gemini Nano (AICore, ML Kit GenAI) is not available on the Galaxy S23 Ultra.** Google's device
  lists start at the Galaxy S25 for Samsung, for both the Prompt API and the task APIs. One UI's
  Galaxy AI on the S23 is Samsung's own stack and does not expose AICore. The GenAI APIs are beta
  (`com.google.mlkit:genai-prompt` 1.0.0-beta5), run only while the app is in the foreground, have
  per-app quotas, and none lists Slovak. ML Kit's older Smart Reply is English only.
- **Feasible on the S23 Ultra: LiteRT-LM** (`com.google.ai.edge.litertlm:litertlm-android`,
  Apache-2.0) with a downloaded model:
  - Gemma 3 1B IT, int4: about 0.6–0.7 GB, with a Snapdragon 8 Gen 2 NPU build; Gemma Terms. About
    50 tokens/s decode on an S24 Ultra; the S23's rate is unpublished.
  - Gemma 4 E2B IT: about 2.5 GB, Apache-2.0, better multilingual writing; no 8 Gen 2 NPU build.
- **What the button would take:**
  - a model download (0.6–2.5 GB, Wi-Fi only, with a setting and its own storage line);
  - a Kotlin-side runner, since LiteRT-LM is an Android library, fed the chat's last messages and
    the user's own style (his recent replies to this person);
  - a draft put in the composer, never sent: the user edits and sends it, as with chips;
  - foreground-only generation, a few seconds per draft, nothing in the background;
  - a check of Slovak quality on the device before anything else.
- **Recommendation:** decide after the embedding step. A 1B model writing Slovak is the main risk;
  try Gemma 3 1B on the device with a handful of fictional prompts first.

## Sources

- https://huggingface.co/intfloat/multilingual-e5-small
- https://huggingface.co/sentence-transformers/paraphrase-multilingual-MiniLM-L12-v2
- https://huggingface.co/minishlab/blink-multilingual-64M
- https://huggingface.co/minishlab/potion-multilingual-128M
- https://huggingface.co/rolf-mozilla/multilingual-e5-small-enfr-pruned-q8
- https://repo1.maven.org/maven2/com/microsoft/onnxruntime/onnxruntime-android/
- https://developers.google.com/ml-kit/genai
- https://developers.google.com/ml-kit/genai/prompt/android/get-started
- https://developers.google.com/ml-kit/language/smart-reply
- https://huggingface.co/litert-community/Gemma3-1B-IT
- https://huggingface.co/litert-community/gemma-4-E2B-it-litert-lm
- https://github.com/google-ai-edge/LiteRT-LM
