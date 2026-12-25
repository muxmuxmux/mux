//go:build cgo && analyzer_llama && arm64 && (android || darwin)

#include "analyzer_llama.h"
#include <llama.h>
#include <stdatomic.h>
#include <stdlib.h>
#include <unistd.h>

enum { context_size = 3072, input_limit = 2000, output_limit = 1024, batch_size = 64 };

struct mux_analyzer_cancel { atomic_bool cancelled; };

struct mux_analyzer_cancel *mux_analyzer_cancel_new(void) {
    struct mux_analyzer_cancel *c = malloc(sizeof(*c));
    if (c) atomic_init(&c->cancelled, false);
    return c;
}
void mux_analyzer_cancel_set(struct mux_analyzer_cancel *c) { atomic_store(&c->cancelled, true); }
void mux_analyzer_cancel_free(struct mux_analyzer_cancel *c) { free(c); }
static bool cancelled(void *data) {
    return atomic_load(&((struct mux_analyzer_cancel *)data)->cancelled);
}
static bool loading(float progress, void *data) {
    (void)progress;
    return !cancelled(data);
}
static void discard_log(enum ggml_log_level level, const char *text, void *data) {
    (void)level; (void)text; (void)data;
}

struct llama_model *mux_analyzer_load(int fd, bool pinned_granite, struct mux_analyzer_cancel *cancel,
                                      enum mux_analyzer_load_result *result) {
    *result = MUX_ANALYZER_LOAD_UNAVAILABLE;
    int copy = dup(fd);
    if (copy < 0) return NULL;
    FILE *input = fdopen(copy, "rb");
    if (!input) {
        close(copy);
        return NULL;
    }
    llama_log_set(discard_log, NULL);
    struct llama_model_params p = llama_model_default_params();
    ggml_backend_dev_t no_offload[] = { NULL };
    p.devices = no_offload;
    p.n_gpu_layers = 0;
    p.load_mode = LLAMA_LOAD_MODE_NONE;
    p.lazy_mode = LLAMA_LAZY_MODE_OFF;
    p.use_extra_bufts = false;
    p.check_tensors = true;
    p.progress_callback = loading;
    p.progress_callback_user_data = cancel;
    struct llama_model *model = llama_model_load_from_file_ptr(input, p);
    fclose(input);
    if (!model) return NULL;
    if (cancelled(cancel)) {
        llama_model_free(model);
        return NULL;
    }
    if (llama_model_n_params(model) > (pinned_granite ? 2800000000ULL : 350000000ULL) ||
        llama_model_n_layer(model) > (pinned_granite ? 48 : 32) || llama_model_n_embd(model) > (pinned_granite ? 2048 : 1024) ||
        llama_model_n_ctx_train(model) < context_size ||
        llama_vocab_n_tokens(llama_model_get_vocab(model)) > 131072 ||
        llama_model_has_encoder(model) || !llama_model_has_decoder(model)) {
        *result = MUX_ANALYZER_LOAD_REJECTED;
        llama_model_free(model);
        return NULL;
    }
    *result = MUX_ANALYZER_LOAD_OK;
    return model;
}

void mux_analyzer_unload(struct llama_model *model) { llama_model_free(model); }

static int tokenize_prompt(struct llama_model *model, const char *prompt, int len,
                           llama_token *tokens, int capacity) {
    if (len <= 0 || len > 14000 || prompt[len] != '\0') return 0;
    const char *template = llama_model_chat_template(model, NULL);
    if (!template) return 0;
    struct llama_chat_message message = { "user", prompt };
    char formatted[16384];
    int size = llama_chat_apply_template(template, &message, 1, true, formatted, sizeof(formatted));
    if (size <= 0 || size >= (int)sizeof(formatted)) return 0;
    return llama_tokenize(llama_model_get_vocab(model), formatted, size, tokens, capacity, true, true);
}

int mux_analyzer_count(struct llama_model *model, const char *prompt, int len, int *capacity) {
    *capacity = context_size;
    int n = tokenize_prompt(model, prompt, len, NULL, 0);
    return n < 0 ? -n : n;
}

static bool decode(struct llama_context *ctx, struct llama_batch_ext *batch,
                   const llama_token *tokens, int count, int start, bool logits) {
    llama_batch_ext_clear(batch);
    for (int i = 0; i < count; i++) {
        int idx = llama_batch_ext_add_token(batch, 0, tokens[i]);
        llama_pos pos = start + i;
        if (idx < 0 || !llama_batch_ext_set_pos(batch, idx, &pos) ||
            !llama_batch_ext_set_output_logits(batch, idx, logits && i == count - 1)) return false;
    }
    return llama_process(ctx, LLAMA_PROCESS_TYPE_DECODE, batch) == 0;
}

static const char proposal_grammar[] =
    "root ::= \"[\" ws entry (\",\" ws entry){0,19} \"]\"\n"
    "entry ::= \"{\" ws \"\\\"ref\\\"\" ws \":\" ws id \",\" ws \"\\\"decision\\\"\" ws \":\" ws decision ws \"}\"\n"
    "decision ::= \"\\\"noop\\\"\" | (\"\\\"create\\\"\" | \"\\\"review\\\"\") \",\" ws \"\\\"title\\\"\" ws \":\" ws text (\",\" ws \"\\\"progress\\\"\" ws \":\" ws text)? | (\"\\\"update\\\"\" \",\" ws \"\\\"followup_id\\\"\" ws \":\" ws id \",\" ws \"\\\"revision\\\"\" ws \":\" ws id \",\" ws \"\\\"progress\\\"\" ws \":\" ws text \",\" ws \"\\\"next_action\\\"\" ws \":\" ws text)\n"
    "tracking ::= \"[\" ws tracking-entry (\",\" ws tracking-entry){0,19} \"]\"\n"
    "tracking-entry ::= \"{\" ws \"\\\"ref\\\"\" ws \":\" ws id \",\" ws \"\\\"decision\\\"\" ws \":\" ws tracking-decision ws \"}\"\n"
    "tracking-decision ::= decision | \"\\\"tracking_update\\\"\"\n"
    "trigger ::= \"{\" ws \"\\\"decision\\\"\" ws \":\" ws trigger-decision ws \"}\"\n"
    "trigger-decision ::= \"\\\"false_positive\\\"\" reason | \"\\\"update\\\"\" reason \",\" ws \"\\\"next_action\\\"\" ws \":\" ws text (\",\" ws \"\\\"content\\\"\" ws \":\" ws text)? | \"\\\"adjust_trigger\\\"\" reason \",\" ws adjustment\n"
    "adjustment ::= \"\\\"disable\\\"\" ws \":\" ws \"true\" | \"\\\"alarm_at\\\"\" ws \":\" ws id\n"
    "reason ::= \",\" ws \"\\\"reason\\\"\" ws \":\" ws text\n"
    "id ::= [1-9] [0-9]{0,18}\n"
    "text ::= \"\\\"\" [^\"\\\\\\x00-\\x1f]+ \"\\\"\"\n"
    "ws ::= [ \\t]?\n";

static const char followup_sync_grammar[] =
    "root ::= \"{\" ws \"\\\"outcome\\\"\" ws \":\" ws outcome ws \"}\"\n"
    "outcome ::= \"\\\"needs_review\\\"\" | \"\\\"proposed\\\"\" ws \",\" ws \"\\\"text\\\"\" ws \":\" ws text\n"
    "text ::= \"\\\"\" char+ \"\\\"\"\n"
    "char ::= [^\"\\\\\\x00-\\x1f] | \"\\\\\" ([\"\\\\/bfnrt] | \"u\" [0-9a-fA-F]{4})\n"
    "ws ::= [ \\t]?\n";

struct mux_analyzer_grammar {
    const char *text;
    const char *root;
};

static struct mux_analyzer_grammar mux_analyzer_grammar_for_shape(enum mux_analyzer_output_shape shape) {
    switch (shape) {
        case MUX_ANALYZER_OUTPUT_ARRIVAL: return (struct mux_analyzer_grammar){proposal_grammar, "root"};
        case MUX_ANALYZER_OUTPUT_ARRIVAL_TRACKING: return (struct mux_analyzer_grammar){proposal_grammar, "tracking"};
        case MUX_ANALYZER_OUTPUT_TRIGGER: return (struct mux_analyzer_grammar){proposal_grammar, "trigger"};
        case MUX_ANALYZER_OUTPUT_FOLLOWUP_SYNC: return (struct mux_analyzer_grammar){followup_sync_grammar, "root"};
        default: return (struct mux_analyzer_grammar){NULL, NULL};
    }
}

int mux_analyzer_generate(struct llama_model *model, const char *prompt, int len, int max_output, enum mux_analyzer_output_shape shape,
                          char *output, int output_size, struct mux_analyzer_cancel *cancel) {
    if (max_output <= 0 || max_output > output_limit || cancelled(cancel)) return MUX_ANALYZER_GENERATE_INVALID;
    const bool chat = shape == MUX_ANALYZER_OUTPUT_CHAT;
    const struct mux_analyzer_grammar shape_grammar = mux_analyzer_grammar_for_shape(shape);
    if (!chat && !shape_grammar.text) return MUX_ANALYZER_GENERATE_INVALID;
    const struct llama_vocab *vocab = llama_model_get_vocab(model);
    llama_token tokens[input_limit];
    int n = tokenize_prompt(model, prompt, len, tokens, input_limit);
    if (n <= 0 || n > input_limit || n + max_output > context_size) return MUX_ANALYZER_GENERATE_CONTEXT_LIMIT;

    struct llama_context_params p = llama_context_default_params();
    p.n_ctx = context_size;
    p.n_batch = p.n_ubatch = batch_size;
    p.n_seq_max = 1;
    p.n_outputs_max = p.n_outputs_max_per_seq = 1;
    p.flash_attn_type = LLAMA_FLASH_ATTN_TYPE_DISABLED;
    p.n_threads = p.n_threads_batch = 2;
    p.offload_kqv = false;
    p.no_perf = true;
    p.abort_callback = cancelled;
    p.abort_callback_data = cancel;
    struct llama_context *ctx = llama_init_from_model(model, p);
    if (!ctx) return MUX_ANALYZER_GENERATE_SETUP_FAILED;
    struct llama_batch_ext *batch = llama_batch_ext_init(ctx);
    struct llama_sampler *sampler = llama_sampler_chain_init(llama_sampler_chain_default_params());
    if (sampler) {
        struct llama_sampler *grammar = chat ? NULL : llama_sampler_init_grammar(vocab, shape_grammar.text, shape_grammar.root);
        struct llama_sampler *greedy = llama_sampler_init_greedy();
        if ((!chat && !grammar) || !greedy) {
            if (grammar) llama_sampler_free(grammar);
            if (greedy) llama_sampler_free(greedy);
            llama_sampler_free(sampler);
            sampler = NULL;
        } else {
            if (grammar) llama_sampler_chain_add(sampler, grammar);
            llama_sampler_chain_add(sampler, greedy);
        }
    }
    int result = MUX_ANALYZER_GENERATE_OUTPUT_TOKENS, used = 0;
    if (!batch || !sampler) { result = MUX_ANALYZER_GENERATE_SETUP_FAILED; goto done; }
    for (int i = 0; i < n && !cancelled(cancel); i += batch_size) {
        int count = n - i < batch_size ? n - i : batch_size;
        if (!decode(ctx, batch, tokens + i, count, i, i + count == n)) { result = MUX_ANALYZER_GENERATE_DECODE_FAILED; goto done; }
    }
    for (int i = 0; i < max_output && !cancelled(cancel); i++) {
        llama_token token = llama_sampler_sample(sampler, ctx, -1);
        if (llama_vocab_is_eog(vocab, token)) {
            result = used;
            break;
        }
        int bytes = llama_token_to_piece(vocab, token, output + used, output_size - used, 0, false);
        if (bytes < 0 || bytes > output_size - used) { result = MUX_ANALYZER_GENERATE_OUTPUT_BYTES; goto done; }
        used += bytes;
        if (used == output_size) { result = MUX_ANALYZER_GENERATE_OUTPUT_BYTES; goto done; }
        if (!decode(ctx, batch, &token, 1, n + i, true)) { result = MUX_ANALYZER_GENERATE_DECODE_FAILED; goto done; }
    }
    if (chat && result == MUX_ANALYZER_GENERATE_OUTPUT_TOKENS && !cancelled(cancel)) result = used;
done:
    if (sampler) llama_sampler_free(sampler);
    if (batch) llama_batch_ext_free(batch);
    llama_free(ctx);
    return result;
}
