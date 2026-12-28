package main

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"

	"most/core/api"
	"most/core/muxai"
)

type endpointConfig struct {
	BaseURL string `json:"base_url"`
	Model   string `json:"model"`
	KeyEnv  string `json:"key_env"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	casePath := flag.String("case", "", "path to the private Analyzer eval JSON")
	endpointPath := flag.String("endpoint-config", "", "explicitly run once using a private endpoint config JSON")
	replyPath := flag.String("offline-reply", "", "validate a local model reply without contacting an endpoint")
	renderPath := flag.String("render-prompt", "", "write the verified prompt to a new private text file")
	muxHost := flag.String("mux-host", "", "explicitly replay through a local Mux Core socket")
	providerID := flag.String("provider-id", "", "exact selected Mac Mux AI provider ID for -mux-host")
	managedModel := flag.String("model", "", "exact saved Mac Mux AI model for -mux-host")
	managedFraming := flag.String("managed-framing", "", "optional raw-array-v1 comparison for the selected ChatGPT account")
	candidatePath := flag.String("candidate-template", "", "private plain-text decision rubric for a managed candidate replay")
	candidateBase := flag.String("candidate-base-prompt-sha256", "", "original prompt digest for the same case")
	flag.Parse()
	chosen := 0
	for _, value := range []string{*endpointPath, *replyPath, *muxHost, *renderPath} {
		if value != "" {
			chosen++
		}
	}
	if *casePath == "" || flag.NArg() != 0 || chosen > 1 ||
		*muxHost != "" && (*providerID == "" || *managedModel == "") ||
		*muxHost == "" && (*providerID != "" || *managedModel != "" || *managedFraming != "") {
		return errors.New("use -case with at most one replay backend; -mux-host also needs -provider-id and -model")
	}
	var candidate map[string]string
	var input *os.File
	var err error
	if *candidatePath != "" || *candidateBase != "" {
		if *candidatePath == "" || *muxHost == "" || *managedFraming != "raw-array-v1" {
			return errors.New("use a candidate template and original prompt digest with managed raw-array-v1 replay")
		}
		candidate, err = readCandidateTemplate(*candidatePath, *candidateBase)
		if err != nil {
			return err
		}
		input, err = openPrivateEvalFile(*casePath, 96*1024)
	} else {
		input, err = os.Open(*casePath)
	}
	if err != nil {
		return errors.New("could not open the eval scenario")
	}
	defer input.Close()
	if *renderPath != "" {
		return renderPrompt(input, *renderPath)
	}
	if *muxHost != "" {
		return managedReplay(*muxHost, *providerID, *managedModel, *managedFraming, input, candidate)
	}
	var backend muxai.Provider
	var model string
	var reply io.Reader
	if *endpointPath != "" {
		backend, model, err = selectedEndpoint(*endpointPath)
		if err != nil {
			return err
		}
	}
	if *replyPath != "" {
		file, err := os.Open(*replyPath)
		if err != nil {
			return errors.New("could not open the offline model reply")
		}
		defer file.Close()
		reply = file
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	result, err := api.ReplayAnalyzerEval(ctx, input, backend, model, reply)
	if result.Version != "" {
		if writeErr := json.NewEncoder(os.Stdout).Encode(result); writeErr != nil {
			return writeErr
		}
	}
	return err
}

func renderPrompt(input io.Reader, destination string) error {
	result, prompt, err := api.RenderAnalyzerEvalPrompt(input)
	if err != nil {
		return err
	}
	stage, err := os.CreateTemp(filepath.Dir(destination), ".mux-analyzer-prompt-*")
	if err != nil {
		return errors.New("could not prepare private prompt output")
	}
	defer os.Remove(stage.Name())
	_, writeErr := stage.WriteString(prompt)
	if closeErr := stage.Close(); writeErr != nil || closeErr != nil {
		return errors.New("could not write private prompt output")
	}
	if err := os.Link(stage.Name(), destination); err != nil {
		return errors.New("choose a new prompt output path")
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}

func managedReplay(socket, provider, model, framing string, input io.Reader, candidate map[string]string) error {
	info, err := os.Lstat(socket)
	if err != nil || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm()&0077 != 0 {
		return errors.New("use the private local Mux Core socket")
	}
	data, err := io.ReadAll(io.LimitReader(input, 96*1024+1))
	if err != nil || len(data) > 96*1024 || !json.Valid(data) {
		return errors.New("invalid Analyzer eval scenario")
	}
	defer clear(data)
	conn, err := net.DialTimeout("unix", socket, 3*time.Second)
	if err != nil {
		return errors.New("could not connect to local Mux Core")
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(35 * time.Second)); err != nil {
		return errors.New("could not set the local replay deadline")
	}
	params := map[string]any{"provider_id": provider, "model": model, "scenario": json.RawMessage(data)}
	if framing != "" {
		params["framing"] = framing
	}
	method := "analyzer.eval_replay"
	if candidate != nil {
		// A host from before candidate support must reject this method before
		// spending a model call. The original method is never a fallback.
		method = "analyzer.eval_candidate_replay"
		params["candidate_template"] = candidate
	}
	request := map[string]any{"method": method, "params": params}
	if err := json.NewEncoder(conn).Encode(request); err != nil {
		return errors.New("could not request the local replay")
	}
	var response struct {
		OK     bool                   `json:"ok"`
		Result api.AnalyzerEvalResult `json:"result"`
	}
	if err := json.NewDecoder(bufio.NewReader(io.LimitReader(conn, 96*1024))).Decode(&response); err != nil {
		return errors.New("Mux replay failed to respond")
	}
	if response.Result.Version != "" {
		if err := json.NewEncoder(os.Stdout).Encode(response.Result); err != nil {
			return err
		}
	}
	if !response.OK {
		if response.Result.Version == "" {
			if candidate != nil {
				return errors.New("Mux candidate replay failed; verify Core support, the private rubric, exact account and baseline digest")
			}
			return errors.New("Mux replay failed; verify the exact selected Mac account and model")
		}
		return errors.New("Mux replay did not validate")
	}
	return nil
}

func readCandidateTemplate(path, digest string) (map[string]string, error) {
	if _, err := hex.DecodeString(digest); err != nil || len(digest) != 64 || strings.ToLower(digest) != digest {
		return nil, errors.New("use the original lowercase prompt SHA-256 for this case")
	}
	const maxBytes = api.MaxAnalyzerEvalCandidateBytes
	file, err := openPrivateEvalFile(path, maxBytes)
	if err != nil {
		return nil, errors.New("use a private regular candidate template of at most 2 KiB")
	}
	defer file.Close()
	rubric, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil || len(rubric) > maxBytes || !utf8.Valid(rubric) {
		return nil, errors.New("could not read the bounded candidate template")
	}
	defer clear(rubric)
	return map[string]string{"base_prompt_sha256": digest, "rubric": string(rubric)}, nil
}

func openPrivateEvalFile(path string, maxBytes int64) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	var info unix.Stat_t
	if err := unix.Fstat(fd, &info); err != nil || info.Mode&unix.S_IFMT != unix.S_IFREG ||
		info.Mode&0077 != 0 || info.Uid != uint32(os.Getuid()) || info.Size > maxBytes {
		unix.Close(fd)
		return nil, errors.New("the eval file must be a bounded private regular file")
	}
	return os.NewFile(uintptr(fd), path), nil
}

func selectedEndpoint(path string) (muxai.Provider, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, "", errors.New("could not open the private endpoint configuration")
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > 16384 {
		return nil, "", errors.New("use a bounded private endpoint configuration file (mode 0600)")
	}
	var config endpointConfig
	decoder := json.NewDecoder(f)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil || decoder.Decode(new(any)) != io.EOF {
		return nil, "", errors.New("invalid eval endpoint configuration")
	}
	u, err := url.Parse(config.BaseURL)
	if err != nil || u.User != nil || u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" ||
		(u.Scheme != "https" && u.Scheme != "http") || strings.TrimSpace(config.Model) == "" {
		return nil, "", errors.New("provide the configured assistant endpoint and model")
	}
	var key string
	if config.KeyEnv != "" {
		key = os.Getenv(config.KeyEnv)
		if key == "" {
			return nil, "", errors.New("the configured API key is unavailable")
		}
	}
	// A private case and its key must reach only the explicitly chosen endpoint.
	client := &http.Client{Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	endpoint := muxai.Endpoint{BaseURL: strings.TrimRight(u.String(), "/"), Client: client,
		Token: func(context.Context) (string, error) { return key, nil }}
	if u.Host == "api.openai.com" {
		return &muxai.Responses{Label: "Analyzer eval", Endpoint: endpoint}, config.Model, nil
	}
	return &muxai.ChatCompletions{Label: "Analyzer eval", Endpoint: endpoint}, config.Model, nil
}
