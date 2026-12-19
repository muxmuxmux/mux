#ifndef MUX_ANALYZER_LLAMA_H
#define MUX_ANALYZER_LLAMA_H
#include <stdbool.h>

struct llama_model;
struct mux_analyzer_cancel;
struct mux_analyzer_cancel *mux_analyzer_cancel_new(void);
void mux_analyzer_cancel_set(struct mux_analyzer_cancel *);
void mux_analyzer_cancel_free(struct mux_analyzer_cancel *);
enum mux_analyzer_load_result {
    MUX_ANALYZER_LOAD_OK,
    MUX_ANALYZER_LOAD_UNAVAILABLE,
    MUX_ANALYZER_LOAD_REJECTED
};
struct llama_model *mux_analyzer_load(int fd, bool pinned_granite, struct mux_analyzer_cancel *,
                                     enum mux_analyzer_load_result *);
void mux_analyzer_unload(struct llama_model *);
int mux_analyzer_count(struct llama_model *, const char *prompt, int len, int *capacity);
enum mux_analyzer_generation_result {
    MUX_ANALYZER_GENERATE_INVALID = -1,
    MUX_ANALYZER_GENERATE_CONTEXT_LIMIT = -2,
    MUX_ANALYZER_GENERATE_SETUP_FAILED = -3,
    MUX_ANALYZER_GENERATE_DECODE_FAILED = -4,
    MUX_ANALYZER_GENERATE_OUTPUT_BYTES = -5,
    MUX_ANALYZER_GENERATE_OUTPUT_TOKENS = -7
};
enum mux_analyzer_output_shape {
    MUX_ANALYZER_OUTPUT_ARRIVAL,
    MUX_ANALYZER_OUTPUT_TRIGGER,
    MUX_ANALYZER_OUTPUT_FOLLOWUP_SYNC,
    MUX_ANALYZER_OUTPUT_ARRIVAL_TRACKING,
    MUX_ANALYZER_OUTPUT_CHAT
};
int mux_analyzer_generate(struct llama_model *, const char *prompt, int len, int max_output, enum mux_analyzer_output_shape,
                          char *output, int output_size, struct mux_analyzer_cancel *);
#endif
