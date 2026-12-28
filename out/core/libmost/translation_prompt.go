package main

/*
#include <stdlib.h>
*/
import "C"

import (
	"encoding/json"

	"most/core/api"
	"most/core/prompts"
)

//export most_nano_translation_prompt
func most_nano_translation_prompt(raw *C.char) *C.char {
	return result(nanoTranslationPrompt([]byte(C.GoString(raw))))
}

func nanoTranslationPrompt(raw []byte) api.Response {
	var request struct {
		From string `json:"from"`
		To   string `json:"to"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &request); err != nil || request.From == "" || request.To == "" {
		return api.Response{Error: "Invalid translation prompt request"}
	}
	prompt, err := prompts.Render("translation/gemini-nano/request.mustache", map[string]any{
		"from": request.From,
		"to":   request.To,
		"text": request.Text,
	})
	if err != nil {
		return api.Response{Error: "Could not prepare the on-device translation prompt"}
	}
	return api.Response{OK: true, Result: prompt}
}
