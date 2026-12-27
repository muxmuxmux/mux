package api

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"most/core/chatgptauth"
	"most/core/muxai"
	"most/core/networks"
	"most/core/phonetools"
	"most/core/prompts"
	"most/core/secrets"
	"most/core/store"
	"most/core/toolbroker"
)

// The mux assistant (mux-ai.md): one conversation with the assistant, provider accounts behind it, turns
// run by core/muxai through the shared tool broker, approvals decided on cards in the chat.

const (
	muxAIProvidersMeta = "muxai.providers"
	muxAISelectedMeta  = "muxai.selected"
	muxAITurnTimeout   = muxai.InteractiveTimeout
	// muxAIModelsTimeout bounds one model list request.
	muxAIModelsTimeout = 20 * time.Second
)

// muxAIProvider is one provider account: credentials behind the mux assistant contact, never a contact.
// Secrets live in the secret store, never here.
type muxAIProvider struct {
	ID            string `json:"id"`
	Kind          string `json:"kind"` // chatgpt | endpoint | granite
	Label         string `json:"label"`
	BaseURL       string `json:"base_url,omitempty"`
	Model         string `json:"model,omitempty"`
	Ready         bool   `json:"ready"`
	Created       int64  `json:"created_ts"`
	LocalState    string `json:"local_state,omitempty"`
	DownloadSize  int64  `json:"download_size,omitempty"`
	LocalError    string `json:"local_error,omitempty"`
	credentialID  string
	endpointTrust *muxAIEndpointTrust
}

// muxAISelection names the account for the next turn. Model mirrors that account's own model
// for display; the provider's Model is the one source of truth.
type muxAISelection struct {
	ProviderID string `json:"provider_id"`
	Model      string `json:"model"`
	Revision   string `json:"revision,omitempty"`
}

type muxAIRun struct {
	turnID         string
	cancel         context.CancelFunc
	done           chan struct{}
	navigation     muxAINavigationKey
	navigationUsed bool
	browserEpoch   uint64
	browserIntent  muxAIBrowserIntent
	publicBrowser  *publicBrowserTurn
	browserClicked bool
}

// muxAIPending is a turn waiting on an approval card.
type muxAIPending struct {
	turn     *muxai.Turn
	approval muxai.Approval
	cardID   string
	brokerP  toolbroker.Principal
	// deviceDecision is a Phone tool card's decision that arrived while another turn was running.
	deviceDecision *phonetools.Decision
}

type muxAIState struct {
	followupTools    sync.Once
	instructionTools sync.Once
	navigationTools  sync.Once
	navigation       *muxAINavigationRequest
	browserTools     sync.Once
	browser          muxAIBrowserAccess
	followupPrompts  []followupTurnPrompt
	followupTargets  map[string]int64
	providersMu      sync.Mutex // serializes provider edits and legacy selection migration
	granite          muxAIGraniteState
	policyMu         sync.Mutex // serializes policy writes and assistant session creation
	historyMu        sync.Mutex // serializes opening the chat; history itself is guarded by mu
	mu               sync.Mutex
	history          *muxai.History
	running          *muxAIRun
	pending          map[string]*muxAIPending
	estimator        muxai.Estimator
	broker           *toolbroker.Broker
	// egress names each live turn's model destination for Phone tool approval cards.
	egress    map[string]phonetools.Egress
	phoneOnce sync.Once
	linkKeyMu sync.Mutex
	linkKey   []byte
	// chatgpt returns the inference handle of a signed-in ChatGPT provider, or nil when there is
	// no sign-in or it needs Sign in again. The ChatGPT sign-in registry owns the refresh lock.
	chatgpt func(id string) muxAIChatGPT
}

// muxAIChatGPT is the part of a ChatGPT sign-in that inference uses.
type muxAIChatGPT interface {
	Token(ctx context.Context) (string, error)
	HTTPClient() *http.Client
	Models(ctx context.Context) ([]chatgptauth.Model, error)
}

// muxAIModel returns the model a turn sends: the provider's own model, else for a ChatGPT sign-in
// the first model its plan lists, which is then saved as the provider's model. A request never
// carries an empty model.
func (c *Core) muxAIModel(ctx context.Context, prov *muxAIProvider) (string, error) {
	if m := strings.TrimSpace(prov.Model); m != "" {
		return m, nil
	}
	if prov.Kind == "chatgpt" && c.muxai.chatgpt != nil {
		if acct := c.muxai.chatgpt(prov.ID); acct != nil {
			lctx, cancel := context.WithTimeout(ctx, muxAIModelsTimeout)
			defer cancel()
			models, err := acct.Models(lctx)
			if err != nil {
				return "", fmt.Errorf("the ChatGPT model list is unavailable: %w", err)
			}
			if len(models) > 0 {
				c.setMuxAIProviderModel(prov.ID, models[0].Slug)
				return models[0].Slug, nil
			}
		}
	}
	return "", errors.New("choose a model for this mux assistant account in Settings → Mux AI → Accounts and models")
}

func (c *Core) setMuxAIProviderModel(id, model string) {
	c.muxai.providersMu.Lock()
	defer c.muxai.providersMu.Unlock()
	ps, _, err := c.muxAIProvidersForEditLocked()
	if err != nil {
		return
	}
	for i := range ps {
		if ps[i].ID == id && ps[i].Model == "" {
			ps[i].Model = model
		}
	}
	_ = c.saveMuxAIProviders(ps)
}

// setMuxAIModel saves model as provider id's model, used from the next turn.
func (c *Core) setMuxAIModel(id, model string) error {
	model = strings.TrimSpace(model)
	if id == muxAIGraniteID {
		if model != string(AnalyzerModelGranite33) {
			return errors.New("Granite uses its fixed on-device model")
		}
		return nil
	}
	if model == "" {
		return errors.New("choose a model")
	}
	c.muxai.providersMu.Lock()
	ps, _, err := c.muxAIProvidersForEditLocked()
	if err != nil {
		c.muxai.providersMu.Unlock()
		return err
	}
	i := slices.IndexFunc(ps, func(x muxAIProvider) bool { return x.ID == id })
	if i < 0 {
		c.muxai.providersMu.Unlock()
		return errors.New("no such mux assistant account")
	}
	ps[i].Model = model
	err = c.saveMuxAIProviders(ps)
	c.muxai.providersMu.Unlock()
	if err != nil {
		return err
	}
	c.publishNetwork(muxai.Network)
	return nil
}

// muxAIModels lists the models provider id can use (mux-ai.md "Choosing a model") and its current
// model: the saved one, else the first listed.
func (c *Core) muxAIModels(ctx context.Context, id string) ([]muxai.ModelInfo, string, error) {
	if id == muxAIGraniteID {
		return []muxai.ModelInfo{{ID: string(AnalyzerModelGranite33), Name: muxAIGraniteLabel}}, string(AnalyzerModelGranite33), nil
	}
	ps, _ := c.muxAIProviders()
	i := slices.IndexFunc(ps, func(x muxAIProvider) bool { return x.ID == id })
	if i < 0 {
		return nil, "", errors.New("no such mux assistant account")
	}
	prov := ps[i]
	lctx, cancel := context.WithTimeout(ctx, muxAIModelsTimeout)
	defer cancel()
	var models []muxai.ModelInfo
	switch prov.Kind {
	case "chatgpt":
		var acct muxAIChatGPT
		if c.muxai.chatgpt != nil {
			acct = c.muxai.chatgpt(prov.ID)
		}
		if acct == nil {
			return nil, prov.Model, errors.New("sign in with ChatGPT again to list its models")
		}
		list, err := acct.Models(lctx)
		if err != nil {
			return nil, prov.Model, fmt.Errorf("the ChatGPT model list is unavailable: %w", err)
		}
		for _, m := range list {
			models = append(models, muxai.ModelInfo{ID: m.Slug, Name: m.DisplayName})
		}
	case "endpoint":
		key, err := c.secrets.Get(prov.endpointKey())
		if err != nil {
			key = ""
		}
		client, err := muxAIEndpointTLSClient(prov.BaseURL, prov.endpointTrust, muxAIModelsTimeout)
		if err != nil {
			return nil, prov.Model, err
		}
		if prov.endpointTrust != nil {
			defer client.CloseIdleConnections()
		}
		models, _, err = muxai.DiscoverModels(lctx, client, prov.BaseURL, key)
		if err != nil {
			if certErr := muxAIEndpointModelError(prov.BaseURL, prov.endpointTrust, err); certErr != nil {
				return nil, prov.Model, certErr
			}
			return nil, prov.Model, modelListError(err, key)
		}
	default:
		return nil, "", fmt.Errorf("unknown provider kind %q", prov.Kind)
	}
	current := strings.TrimSpace(prov.Model)
	if current == "" && len(models) > 0 {
		current = models[0].ID
	}
	return models, current, nil
}

// modelListError words a failed model list with the provider's own message, status and code. A
// provider that echoes the key in its message gets it redacted.
func modelListError(err error, key string) error {
	var pe *muxai.ProviderError
	if !errors.As(err, &pe) {
		return err
	}
	text := pe.Message
	msg := "The provider did not list its models: " + text
	if pe.Status != 0 {
		msg += fmt.Sprintf(" (HTTP %d", pe.Status)
		if pe.Code != "" {
			msg += ", " + pe.Code
		}
		msg += ")"
	}
	if pe.Status == http.StatusForbidden && strings.EqualFold(strings.TrimSpace(text), "Invalid Host header") {
		msg += ". The server rejected this hostname; check which hostname or IP address it accepts."
	}
	if k := strings.TrimSpace(key); k != "" {
		msg = strings.ReplaceAll(msg, k, "[key]")
	}
	return errors.New(msg)
}

func endpointSecretKey(id string) string { return "muxai/endpoint/" + id }

func newMuxAIProviderID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return muxai.Network + ":" + hex.EncodeToString(b)
}

// muxAIBroker is the Core-wide tool broker shared with the MCP server and Phone tools. Tests that
// build a Core without it get a private one.
func (c *Core) muxAIBroker() *toolbroker.Broker {
	if c.broker != nil {
		return c.broker
	}
	s := &c.muxai
	if s.broker == nil {
		s.broker = toolbroker.New(toolbroker.Options{})
	}
	return s.broker
}

func (c *Core) muxAIHistory() (*muxai.History, error) {
	s := &c.muxai
	// Calls arrive from API handlers and background runs at once; one of them opens the chat.
	s.historyMu.Lock()
	defer s.historyMu.Unlock()
	s.mu.Lock()
	cached := s.history
	s.mu.Unlock()
	if cached != nil {
		return cached, nil
	}
	convID, err := muxai.EnsureHost(c.ctx, c.Store)
	if err != nil {
		return nil, err
	}
	if c.blobs != nil {
		if err := c.ensureMuxAssistantAvatar(convID); err != nil {
			c.log.Warn().Err(err).Msg("Failed to set the mux assistant avatar")
		}
	}
	h := &muxai.History{Store: c.Store, Sink: (*sink)(c), ConvID: convID, BlobURI: func(hash string) string {
		if c.blobs == nil {
			return ""
		}
		return string(c.blobs.URI(hash))
	}}
	c.expireMuxAIAfterRestart(h)
	s.mu.Lock()
	s.history = h
	s.mu.Unlock()
	return h, nil
}

func (c *Core) muxAIProviders() ([]muxAIProvider, muxAISelection) {
	c.muxai.providersMu.Lock()
	defer c.muxai.providersMu.Unlock()
	return c.muxAIProvidersLocked()
}

func (c *Core) muxAIProvidersLocked() ([]muxAIProvider, muxAISelection) {
	ps, sel, err := c.muxAIProvidersForEditLocked()
	if err != nil {
		return nil, muxAISelection{}
	}
	return ps, sel
}

// muxAIProviderConfigRead reads the stored providers and selection. Tests replace it.
var muxAIProviderConfigRead = readMuxAIProviderConfig

// muxAIProvidersForEditLocked is the read an edit of the provider list starts from. It reports a
// failed read, so an edit never saves a list that is missing the providers it could not read.
func (c *Core) muxAIProvidersForEditLocked() ([]muxAIProvider, muxAISelection, error) {
	ps, sel, err := muxAIProviderConfigRead(c.ctx, c.Store)
	if err != nil {
		return nil, muxAISelection{}, err
	}
	if sel.ProviderID == muxAIGraniteID {
		sel.Model = string(AnalyzerModelGranite33)
		return ps, sel, nil
	}
	idx := slices.IndexFunc(ps, func(p muxAIProvider) bool { return p.ID == sel.ProviderID })
	if idx >= 0 && strings.TrimSpace(sel.Model) != "" && sel.Model != ps[idx].Model {
		// A model saved on the selection by an earlier version moves onto its provider once.
		ps[idx].Model = strings.TrimSpace(sel.Model)
		raw, _ := json.Marshal(muxAISelection{ProviderID: sel.ProviderID, Revision: sel.Revision})
		_ = c.Store.SaveMuxAIProviderSelection(c.ctx, encodeMuxAIProviders(ps), string(raw))
	}
	if idx >= 0 {
		sel.Model = ps[idx].Model
		return ps, sel, nil
	}
	if legacy := legacyMuxAIHostedProvider(ps, sel); legacy.ID != "" {
		return ps, muxAISelection{ProviderID: legacy.ID, Model: legacy.Model}, nil
	}
	return ps, muxAISelection{}, nil
}

func (c *Core) saveMuxAIProviders(ps []muxAIProvider) error {
	previous, selection, err := readMuxAIProviderConfig(c.ctx, c.Store)
	if err != nil {
		return err
	}
	if selection.ProviderID == "" && len(previous) == 0 && len(ps) == 1 && ps[0].Ready {
		// The first successful hosted setup records the provider the user just connected.
		return c.writeMuxAISelection(ps, ps[0].ID)
	}
	if id := selection.ProviderID; id != "" && id != muxAIGraniteID {
		before := slices.IndexFunc(previous, func(p muxAIProvider) bool { return p.ID == id })
		after := slices.IndexFunc(ps, func(p muxAIProvider) bool { return p.ID == id })
		if before >= 0 && (after < 0 || !sameMuxAIProviderRoute(previous[before], ps[after])) {
			return c.writeMuxAISelection(ps, id)
		}
	}
	return c.Store.SetMeta(c.ctx, muxAIProvidersMeta, encodeMuxAIProviders(ps))
}

func encodeMuxAIProviders(ps []muxAIProvider) string {
	stored := make([]muxAIStoredProvider, len(ps))
	for i, p := range ps {
		stored[i] = muxAIStoredProvider{muxAIProvider: p, CredentialID: p.credentialID, EndpointTrust: p.endpointTrust}
	}
	raw, _ := json.Marshal(stored)
	return string(raw)
}

// validEndpointURL validates the Mux AI provider base URL (mux-ai.md "Accounts and providers").
func validEndpointURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("enter the endpoint's base URL, like https://example.com/v1")
	}
	switch u.Scheme {
	case "http", "https":
	default:
		return "", errors.New("use an http:// or https:// URL")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// muxAIEndpoint builds the provider adapter for a provider account.
func (c *Core) muxAIEndpoint(p muxAIProvider) (muxai.Provider, error) {
	switch p.Kind {
	case muxAIGraniteKind:
		return &muxAIGraniteProvider{core: c}, nil
	case "endpoint":
		key := p.endpointKey()
		client, err := muxAIEndpointTLSClient(p.BaseURL, p.endpointTrust, muxAITurnTimeout)
		if err != nil {
			return nil, err
		}
		ep := muxai.Endpoint{BaseURL: p.BaseURL, Client: client,
			Token: func(context.Context) (string, error) {
				v, err := c.secrets.Get(key)
				if errors.Is(err, secrets.ErrNotFound) {
					return "", nil // a keyless local endpoint: no Authorization header
				}
				if err != nil {
					return "", &muxai.ProviderError{Class: muxai.ErrAuth, Message: "the API key is unavailable"}
				}
				return v, nil
			}}
		if u, err := url.Parse(p.BaseURL); err == nil && u.Host == "api.openai.com" {
			ep.RequestReasoningSummary = u.Scheme == "https"
			return &muxai.Responses{Label: p.Label, Endpoint: ep}, nil
		}
		return &muxai.ChatCompletions{Label: p.Label, Endpoint: ep}, nil
	case "chatgpt":
		var acct muxAIChatGPT
		if c.muxai.chatgpt != nil {
			acct = c.muxai.chatgpt(p.ID)
		}
		if acct == nil {
			return nil, errors.New("sign in with ChatGPT again")
		}
		token, client := acct.Token, acct.HTTPClient()
		if account, ok := acct.(*chatgptauth.Account); ok {
			token = func(ctx context.Context) (string, error) { return account.TokenForGrant(ctx, p.credentialID) }
			client = account.HTTPClientForGrant(p.credentialID)
		}
		return &muxai.Responses{Label: p.Label, Endpoint: muxai.Endpoint{BaseURL: "https://api.openai.com/v1",
			Token: token, Client: client, OmitSystemRole: true, SubscriptionPreview: true}}, nil
	}
	return nil, fmt.Errorf("unknown provider kind %q", p.Kind)
}

// muxAIZone is the device's time zone under its IANA name, for the date line and local times.
func (c *Core) muxAIZone() *time.Location {
	loc := c.location()
	if loc.String() != "Local" {
		return loc
	}
	if named, err := time.LoadLocation(zoneName(loc)); err == nil {
		return named
	}
	return loc
}

// muxAISubmit is the composer path: the user's verified submit becomes a trusted instruction
// and starts a turn. It returns the stored user message at once; the reply streams.
func (c *Core) muxAISubmit(conv *store.Conversation, profileID, text string, readOnly bool) (*store.Item, error) {
	if profileID == "" {
		prefs, err := c.reads.Prefs(c.ctx, "")
		if err != nil {
			return nil, err
		}
		profileID = prefs["profile.active"]
		if profileID == "" {
			profileID = store.GlobalProfile
		}
	}
	if err := c.chatSendAccess(conv, profileID); err != nil {
		return nil, err
	}
	h, err := c.muxAIHistory()
	if err != nil {
		return nil, err
	}
	if conv.ID != h.ConvID {
		return nil, errors.New("not the mux assistant conversation")
	}
	_, id, err := c.startMuxAIWithContext(h, profileID, text, readOnly, false, "", nil)
	if err != nil {
		return nil, err
	}
	return c.muxAIStoredItem(id)
}

func (c *Core) startMuxAI(session muxai.Session, profileID, text string) (string, string, error) {
	return c.startMuxAIWithContext(session, profileID, text, false, false, "", nil)
}

func (c *Core) startMuxAIWithContext(session muxai.Session, profileID, text string, readOnly, requireImages bool, pageID string, bindContext func(*muxai.Turn)) (string, string, error) {
	prov, provider, model, err := c.muxAISelected()
	if err != nil {
		return "", "", err
	}
	if requireImages && !muxai.CapsOf(provider).Images {
		return "", "", errors.New("The selected Mux AI provider cannot read map images. Choose an image-capable provider or ask from the main chat.")
	}
	localText := prov.Kind == muxAIGraniteKind
	if localText && !c.muxAIGraniteInstalled() {
		return "", "", errMuxAIGraniteDownloadRequired
	}
	matter, matterThread := session.(*followupTurnSession)
	if localText && matterThread {
		return "", "", errors.New("Granite supports plain text chat. Follow-up chat tools are unavailable with this provider")
	}
	history, ordinaryChat := session.(*muxai.History)
	var browserIntent muxAIBrowserIntent
	var publicBrowser *publicBrowserTurn
	if (ordinaryChat || matterThread) && !readOnly {
		typedIntent := parseMuxAIBrowserIntent(text)
		if ordinaryChat && pageID == "browser" {
			browserIntent = typedIntent
		}
		publicBrowser = parsePublicBrowserIntent(text, typedIntent)
		if publicBrowser != nil {
			publicBrowser.matter = matter
		}
	}
	if publicBrowser != nil && !c.muxAINavigationAvailable(c.ctx, profileID) {
		return "", "", errors.New("Public web browsing needs Mux in the foreground and Mux AI read access.")
	}
	navigation := ordinaryChat && !readOnly && !localText && muxAIDirectNavigation(text) &&
		c.muxAINavigationAvailable(c.ctx, profileID)
	s := &c.muxai
	s.mu.Lock()
	if s.running != nil {
		s.mu.Unlock()
		return "", "", errors.New("mux is still replying; stop it or wait")
	}
	// A shared tab keeps its direct navigation behavior. An explicit public search
	// always starts from the user's query in the public browsing mode.
	if publicBrowser != nil && publicBrowser.action == "open_web" &&
		browserIntent.actions["navigate"] && s.browser.profile == profileID {
		publicBrowser = nil
	}
	sharedBrowser := publicBrowser == nil && len(browserIntent.actions) > 0
	browserTurn := sharedBrowser || publicBrowser != nil
	if browserTurn && localText {
		s.mu.Unlock()
		return "", "", errors.New("Choose a Mux AI provider that supports Browser tools.")
	}
	if sharedBrowser && s.browser.profile != profileID {
		s.mu.Unlock()
		return "", "", errors.New("Share the active Browser tab and wait for sharing to be ready, then send again.")
	}
	turnID := "turn_" + newMuxAIRandom()
	ctx, cancel := context.WithTimeout(c.ctx, muxAITurnTimeout)
	run := &muxAIRun{turnID: turnID, cancel: cancel, done: make(chan struct{})}
	if navigation {
		run.navigation = muxAINavigationKey{TurnID: turnID, ProfileID: profileID, ConversationID: history.ConvID}
	}
	if sharedBrowser {
		run.browserEpoch = s.browser.epoch
		run.browserIntent = browserIntent
	}
	if publicBrowser != nil {
		publicBrowser.profile = profileID
		run.publicBrowser = publicBrowser
	}
	s.navigation = nil
	s.running = run
	s.mu.Unlock()

	if err := c.supersedeMuxAIReviews(session); err != nil {
		c.endMuxAIRun(run)
		return "", "", err
	}
	if publicBrowser != nil && ordinaryChat {
		session = history.PublicBrowserTurn(turnID)
	}
	user := muxai.Item{ID: "u_" + newMuxAIRandom(), Kind: muxai.KindUser, Trust: muxai.TrustUserInstruction, Text: text}
	if readOnly {
		user.Trust = muxai.TrustQuotedData
	}
	if target, ok := session.(*followupTurnSession); ok {
		target.turnID = turnID
		target.browserOnly = publicBrowser != nil
	}
	if err := session.Append(c.ctx, user); err != nil {
		c.endMuxAIRun(run)
		return "", "", err
	}
	if target, ok := session.(*followupTurnSession); ok {
		s.mu.Lock()
		if s.followupTargets == nil {
			s.followupTargets = make(map[string]int64)
		}
		s.followupTargets[turnID] = target.id
		s.mu.Unlock()
	}
	s.followupTools.Do(c.registerMuxAIFollowupTools)
	s.instructionTools.Do(c.registerMuxAIInstructionTools)
	if _, err := c.muxAIRules(); err != nil {
		c.log.Warn().Str("class", "muxai_rules").Msg("mux assistant rules are unavailable")
	}
	// The follow-up tools bind an instruction to this text, the user's own words.
	if _, err := c.muxAIFollowups(); err != nil {
		c.log.Warn().Str("class", "muxai_followups").Msg("mux assistant follow-ups are unavailable")
	}
	var actionScopes []toolbroker.Scope
	if !readOnly && !localText && !browserTurn {
		c.setMuxAITurnText(turnID, text)
		c.ensureMuxAIPhone()
		actionScopes = append(slices.Clone(toolbroker.ActionScopes), toolbroker.ScopeMatterWrite, muxai.ScopeRuleCreate, muxai.ScopeFeedbackSend,
			muxai.ScopeFollowupUpdate, muxai.ScopeScheduledFollowupWrite, muxai.ScopeCalendarCreateLocal, muxai.ScopeAssistantDraftSave,
			muxai.ScopeAssistantDraftDelete, muxAIInstructionWrite)
		actionScopes = append(actionScopes, c.muxAIPhoneScopes()...)
	}
	intent := muxai.ForegroundIntent(actionScopes)
	scopes := append(slices.Clone(toolbroker.ReadScopes), actionScopes...)
	if browserTurn {
		s.browserTools.Do(c.registerMuxAIBrowserTool)
		scopes = []toolbroker.Scope{muxAIBrowserScope}
	}
	if navigation && !browserTurn {
		s.navigationTools.Do(c.registerMuxAINavigationTool)
		scopes = append(scopes, muxAINavigationScope)
	}
	grant := toolbroker.Grant{Profiles: []string{profileID}, AllAccounts: true, Scopes: scopes}
	if browserTurn {
		// Discovery and tools without required scopes also need to be excluded from Browser turns.
		grant.Tools = []string{muxAIBrowserToolName}
	}
	bp, err := c.openAssistantToolSession(toolbroker.Session{Source: toolbroker.SourceMuxAI, ID: turnID,
		ReadOnly: readOnly, MatterThread: matterThread, Grant: grant})
	if err == nil {
		err = c.muxAIBroker().SetIntent(bp, actionScopes)
	}
	if err != nil {
		c.endMuxAISession(turnID, bp)
		c.endMuxAIRun(run)
		return "", "", err
	}
	turn := &muxai.Turn{
		Principal: muxai.Principal{Profile: profileID, Account: prov.ID, TurnID: turnID, Epoch: 1, ReadOnly: readOnly, Intent: intent},
		Provider:  provider, Model: model,
		Registries: muxai.Registries{&muxai.BrokerRegistry{Broker: c.muxAIBroker(), Principal: bp, Intent: actionScopes,
			Profile: profileID, Zone: c.muxAIZone}},
		Session: session, Estimator: &s.estimator, Now: c.now, Zone: c.muxAIZone,
		Eligible:       func(it muxai.Item) bool { return !it.Hidden },
		LoadAttachment: c.muxAILoadAttachment,
	}
	if readOnly {
		turn.ReadOnlyInputID = user.ID
	}
	if localText {
		turn.Registries = nil
		turn.LoadAttachment = nil
		turn.Eligible = func(it muxai.Item) bool { return !it.Hidden && it.Attachment == nil }
	} else if publicBrowser == nil {
		c.bindFollowupContext(turn)
	}
	if publicBrowser != nil {
		turn.PreserveContext = true
		turn.LoadAttachment = nil
		if matterThread {
			turn.Instructions = muxAIMatterBrowserInstructions
		}
		turn.ValidateScope = func(ctx context.Context) error {
			if !c.muxAINavigationAvailable(ctx, profileID) {
				return errors.New("Public web access ended.")
			}
			return publicBrowser.checkMatter(ctx)
		}
	} else {
		if bindContext != nil {
			bindContext(turn)
		}
		var inputs []instructionInput
		if !readOnly {
			inputs = []instructionInput{{source: "chat", text: text}}
		}
		c.bindPersonalInstructions(turn, inputs)
	}
	c.wireMuxAIHooks(turn)
	s.mu.Lock()
	if s.egress == nil {
		s.egress = map[string]phonetools.Egress{}
	}
	s.egress[turnID] = phonetools.Egress{Provider: prov.Label, Model: model}
	s.mu.Unlock()
	c.goMuxAITurn(func() {
		defer cancel()
		c.finishMuxAITurn(run, turn, bp, turn.Run(ctx))
	})
	return turnID, user.ID, nil
}

// supersedeMuxAIReviews runs with the new turn's slot reserved. It revokes reviews for
// this history and records an outcome for prior open calls before the next submit is saved.
func (c *Core) supersedeMuxAIReviews(session muxai.Session) error {
	s := &c.muxai
	s.mu.Lock()
	var old []*muxAIPending
	for id, pending := range s.pending {
		if sameMuxAIConversation(session, pending.turn.Session) {
			old = append(old, pending)
			delete(s.pending, id)
		}
	}
	s.mu.Unlock()
	for _, pending := range old {
		c.endMuxAISession(pending.turn.Principal.TurnID, pending.brokerP)
	}
	message := prompts.MustRender("tool-runtime/responses/cards/superseded-call.mustache", nil)
	for _, pending := range old {
		switch history := pending.turn.Session.(type) {
		case *muxai.History:
			if pending.cardID == "" {
				continue
			}
			card := muxai.Item{ID: pending.cardID, Kind: muxai.KindCard, Trust: muxai.TrustHostCard,
				Text: prompts.MustRender("tool-runtime/responses/cards/approval-superseded.mustache", nil)}
			card.Result = renderMuxAIApprovalData("expired", pending.approval)
			// A card the user deleted from the chat has nothing left to mark.
			if err := history.UpdateCard(c.ctx, card); err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		case *followupTurnSession:
			if err := muxai.CloseOpenCalls(c.ctx, history, "cancelled", message); err != nil {
				return err
			}
			history.stage(string(muxai.StatusCancelled), prompts.MustRender("tool-runtime/responses/cards/turn-superseded.mustache", nil))
		}
	}
	return muxai.CloseOpenCalls(c.ctx, session, "cancelled", message)
}

func sameMuxAIConversation(a, b muxai.Session) bool {
	switch first := a.(type) {
	case *muxai.History:
		second, ok := b.(*muxai.History)
		return ok && first.ConvID == second.ConvID
	case *followupTurnSession:
		second, ok := b.(*followupTurnSession)
		return ok && first.profile == second.profile && first.id == second.id
	}
	return false
}

// muxAISelectedAdapter resolves the selected provider account and its adapter.
func (c *Core) muxAISelectedAdapter() (*muxAIProvider, muxai.Provider, error) {
	c.muxAIProviders() // Preserve migration of the model field from older selection records.
	reader, closeReader, err := c.Store.ReadSnapshot(c.ctx)
	if err != nil {
		return nil, nil, err
	}
	prov, sel, err := exactMuxAISelectedProvider(c.ctx, reader)
	if errors.Is(err, errMuxAISelectProvider) && sel.ProviderID == "" && sel.Revision == "" {
		ps, _, readErr := readMuxAIProviderConfig(c.ctx, reader)
		if readErr == nil {
			prov = legacyMuxAIHostedProvider(ps, sel)
			if prov.ID != "" {
				err = nil
			}
		}
	}
	closeReader()
	if err != nil {
		return nil, nil, err
	}
	provider, err := c.muxAIEndpoint(prov)
	if err != nil {
		return nil, nil, err
	}
	return &prov, provider, nil
}

// muxAISelected resolves the selected provider account, its adapter and the model a turn sends.
func (c *Core) muxAISelected() (*muxAIProvider, muxai.Provider, string, error) {
	prov, provider, err := c.muxAISelectedAdapter()
	if err != nil {
		return nil, nil, "", err
	}
	model, err := c.muxAIModel(c.ctx, prov)
	if err != nil {
		return nil, nil, "", err
	}
	return prov, provider, model, nil
}

func (c *Core) muxAIStoredItem(id string) (*store.Item, error) {
	var it store.Item
	var payload []byte
	err := c.Store.DB.QueryRowContext(c.ctx, `SELECT id, conversation_id, kind, native_id, ts, summary, payload FROM most_item WHERE native_id = ?`,
		muxai.ConversationNativeID+"/"+id).Scan(&it.ID, &it.ConversationID, &it.Kind, &it.NativeID, &it.TS, &it.Summary, &payload)
	it.Payload, it.AccountID, it.FromMe = payload, muxai.HostAccountID, true
	return &it, err
}

func newMuxAIRandom() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (c *Core) wireMuxAIHooks(turn *muxai.Turn) {
	if target, ok := turn.Session.(*followupTurnSession); ok {
		turn.Hooks = muxai.Hooks{OnModelResponse: target.recordPrompt, OnStatus: func(st muxai.TurnStatus) {
			if st.State != muxai.StateApproval && st.State != muxai.StateIdle {
				target.stage(st.State, muxai.StatusLabel(st.State, st.Tool, ""))
			}
		}}
		return
	}
	// The turn's own chat: Core's cached handle is gone once that chat is deleted.
	var convID int64
	if h, ok := turn.Session.(*muxai.History); ok {
		convID = h.ConvID
	}
	turn.Hooks = muxai.Hooks{
		OnUnrequested: func(tool, action string, intent []string) {
			// Names only, never the user's text or the call's arguments.
			c.log.Info().Str("class", "muxai_unrequested").Str("tool", tool).Str("action", action).
				Strs("intent", intent).Msg("mux assistant call refused: action outside the turn's scope")
		},
		OnDelta: func(itemID, text string) {
			c.publish(map[string]any{"type": "muxai.delta", "conversation_id": convID,
				"turn_id": turn.Principal.TurnID, "profile_id": turn.Principal.Profile, "item_id": itemID, "text": text})
		},
		OnReasoningSummary: func(itemID, text string) {
			c.publish(map[string]any{"type": "muxai.reasoning", "conversation_id": convID,
				"turn_id": turn.Principal.TurnID, "profile_id": turn.Principal.Profile, "item_id": itemID, "text": text})
		},
		OnStatus: func(st muxai.TurnStatus) {
			c.publishMuxAIStatus(convID, turn.Principal.TurnID, turn.Principal.Profile, st, c.muxAIStatusTitle(turn.Principal.Profile, st))
		},
	}
}

// publishMuxAIStatus sends a turn's live state (core-api.md "muxai.status"). The label is built
// from the state, the tool's name and a trusted chat title only.
func (c *Core) publishMuxAIStatus(convID int64, turnID, profileID string, st muxai.TurnStatus, chatTitle string) {
	c.publish(map[string]any{"type": "muxai.status", "conversation_id": convID, "turn_id": turnID,
		"profile_id": profileID, "item_id": st.ItemID, "state": st.State, "label": muxai.StatusLabel(st.State, st.Tool, chatTitle),
		"background": false})
}

// publishMuxAIBackgroundStatus sends a background rule turn's state: working, then idle.
func (c *Core) publishMuxAIBackgroundStatus(convID int64, turnID, state string) {
	c.publish(map[string]any{"type": "muxai.status", "conversation_id": convID, "turn_id": turnID,
		"item_id": "", "state": state, "label": muxai.StatusLabel(state, "", ""), "background": true})
}

// muxAIStatusTitle is the stored title of the chat a chat-read tool reads, when that chat is in
// the turn's profile; else "". Only the chat ID is read from the model's arguments.
func (c *Core) muxAIStatusTitle(profile string, st muxai.TurnStatus) string {
	if st.State != muxai.StateTool || !muxai.ChatReadTool(st.Tool) || c.reads == nil {
		return ""
	}
	var in struct {
		ChatID json.RawMessage `json:"chat_id"`
	}
	if json.Unmarshal(st.Args, &in) != nil || len(in.ChatID) == 0 {
		return ""
	}
	var raw string
	if json.Unmarshal(in.ChatID, &raw) != nil {
		raw = string(in.ChatID)
	}
	id, err := parseID(raw, "chat")
	if err != nil {
		return ""
	}
	cv, err := c.reads.GetConversation(c.ctx, id)
	if err != nil || cv == nil || chatDomain(cv) == "" {
		return ""
	}
	m, err := c.reads.LoadMembership(c.ctx)
	if err != nil || !m.In(cv, profile) {
		return ""
	}
	return cv.Title
}

func (c *Core) endMuxAIRun(run *muxAIRun) {
	s := &c.muxai
	s.mu.Lock()
	if s.running == run {
		s.running = nil
	}
	resume := c.claimMuxAIDeviceDecisionLocked()
	s.mu.Unlock()
	run.cancel()
	select {
	case <-run.done:
	default:
		close(run.done)
	}
	if resume != nil {
		resume()
	}
}

// claimMuxAIDeviceDecisionLocked reserves the free running slot for a turn whose Phone tool card
// was decided while another turn was running, and returns the call that resumes it.
func (c *Core) claimMuxAIDeviceDecisionLocked() func() {
	s := &c.muxai
	if s.running != nil {
		return nil
	}
	for id, p := range s.pending {
		if p.deviceDecision == nil {
			continue
		}
		dc := *p.deviceDecision
		run, ctx := c.claimMuxAIApprovalLocked(id, p)
		return func() { c.resumeMuxAIDevice(ctx, run, p, dc) }
	}
	return nil
}

// finishMuxAITurn records how a run ended: an approval card, a failure card, or nothing more.
func (c *Core) finishMuxAITurn(run *muxAIRun, turn *muxai.Turn, bp toolbroker.Principal, res muxai.Result) {
	if target, ok := turn.Session.(*followupTurnSession); ok {
		c.finishFollowupTurn(run, turn, target, bp, res)
		return
	}
	// The turn's own chat: Core's cached handle is gone once that chat is deleted.
	h, ok := turn.Session.(*muxai.History)
	if !ok {
		c.endMuxAISession(turn.Principal.TurnID, bp)
		c.endMuxAIRun(run)
		return
	}
	ctx := context.WithoutCancel(c.ctx)
	switch res.Status {
	case muxai.StatusAwaiting:
		var card muxai.Item
		if !res.Pending.Device {
			// Phone tools show their own native card, which decides through OnDecision.
			card = muxai.Item{ID: "apr_" + newMuxAIRandom(), Kind: muxai.KindCard, Trust: muxai.TrustHostCard,
				Text: renderMuxAIApprovalText("needed", approvalSummary(res.Pending))}
			card.Result = renderMuxAIApprovalData("pending", res.Pending)
			if res.Pending.Tool == muxai.NotifyMatterTool {
				_ = h.Append(ctx, card)
			} else {
				_ = h.AppendNotify(ctx, card)
			}
		}
		c.muxai.mu.Lock()
		if c.muxai.pending == nil {
			c.muxai.pending = map[string]*muxAIPending{}
		}
		c.muxai.pending[res.Pending.ID] = &muxAIPending{turn: turn, approval: *res.Pending, cardID: card.ID, brokerP: bp}
		c.muxai.mu.Unlock()
	case muxai.StatusFailed, muxai.StatusCapped:
		c.endMuxAISession(turn.Principal.TurnID, bp)
		_ = h.AppendNotify(ctx, muxAIErrorCard(res.Err))
	default:
		c.endMuxAISession(turn.Principal.TurnID, bp)
	}
	c.publish(map[string]any{"type": "muxai.turn", "conversation_id": h.ConvID, "turn_id": turn.Principal.TurnID,
		"profile_id": turn.Principal.Profile, "status": res.Status, "provider": res.Provider, "model": res.Model, "usage": res.Usage})
	c.endMuxAIRun(run)
}

func approvalSummary(a *muxai.Approval) string {
	if a == nil {
		return ""
	}
	if a.Proposal != nil && a.Proposal.Summary != "" {
		return a.Proposal.Summary
	}
	return a.Tool
}

func renderMuxAIApprovalText(state, summary string) string {
	return prompts.MustRender("tool-runtime/responses/cards/approval.mustache", map[string]any{"state": state, "summary": summary})
}

func renderMuxAIApprovalData(state string, approval any) json.RawMessage {
	// This action's exact arguments live in the pending turn only.
	switch value := approval.(type) {
	case *muxai.Approval:
		if value != nil {
			approval = durableMuxAIApproval(*value)
		}
	case muxai.Approval:
		approval = durableMuxAIApproval(value)
	}
	b, _ := prompts.JSON("tool-runtime/responses/cards/approval-data.mustache", map[string]any{"state": state, "approval": approval})
	return b
}

func durableMuxAIApproval(approval muxai.Approval) muxai.Approval {
	if approval.Tool == muxai.NotifyMatterTool {
		approval.Args, approval.ArgsHash = json.RawMessage("{}"), ""
	}
	return approval
}

// muxAIErrorCard says why a turn stopped, with the provider's own message for plan limits.
func muxAIErrorCard(err error) muxai.Item {
	kind := "error"
	values := map[string]any{"local": true}
	var pe *muxai.ProviderError
	if errors.As(err, &pe) {
		// The provider's own words, so the user sees why, not only a status.
		values = map[string]any{
			"provider": true, "message": pe.Message, "status": pe.Status,
			"code": pe.Code, "param": pe.Param, "has_code": pe.Code != "", "has_param": pe.Param != "",
		}
		switch pe.Class {
		case muxai.ErrUsageLimit:
			kind = "usage"
			values = map[string]any{"usage": true, "message": pe.Message, "resets_at": pe.ResetsAt, "has_reset": pe.ResetsAt != ""}
		case muxai.ErrAuth:
			kind = "sign_in"
			values = map[string]any{"sign_in": true}
		case muxai.ErrNotEligible:
			kind = "not_eligible"
			values = map[string]any{"not_eligible": true, "message": pe.Message}
		}
	} else if err != nil {
		values["message"] = err.Error()
	} else {
		values["message"] = prompts.MustRender("tool-runtime/responses/cards/unknown-error.mustache", nil)
	}
	it := muxai.Item{ID: "err_" + newMuxAIRandom(), Kind: muxai.KindCard, Trust: muxai.TrustHostCard,
		Text: prompts.MustRender("tool-runtime/responses/cards/error.mustache", values)}
	it.Result = prompts.MustJSON("tool-runtime/responses/cards/error-data.mustache", map[string]any{"kind": kind})
	return it
}

// muxAIDecide is the user's tap on an approval card. Only this host path approves.
func (c *Core) muxAIDecide(approvalID, decision string) error {
	s := &c.muxai
	s.mu.Lock()
	p := s.pending[approvalID]
	if p == nil {
		s.mu.Unlock()
		return errors.New("this approval is no longer open")
	}
	if _, targeted := p.turn.Session.(*followupTurnSession); targeted {
		delete(s.pending, approvalID)
		s.mu.Unlock()
		c.endMuxAISession(p.turn.Principal.TurnID, p.brokerP)
		return errors.New(toolbroker.MatterReviewElsewhereMessage)
	}
	if p.approval.Device {
		s.mu.Unlock()
		return errors.New("approve this on the device's own card")
	}
	if s.running != nil {
		s.mu.Unlock()
		return errors.New("mux is still replying")
	}
	run, ctx := c.claimMuxAIApprovalLocked(approvalID, p)
	s.mu.Unlock()
	d := muxai.Decline
	if decision == "approve" {
		d = muxai.Approve
	}
	state := map[muxai.Decision]string{muxai.Approve: "approved", muxai.Decline: "declined"}[d]
	card := muxai.Item{ID: p.cardID, Kind: muxai.KindCard, Trust: muxai.TrustHostCard,
		Text: renderMuxAIApprovalText(state, approvalSummary(&p.approval))}
	card.Result = renderMuxAIApprovalData(state, p.approval)
	if h, ok := p.turn.Session.(*muxai.History); ok {
		_ = h.UpdateCard(c.ctx, card)
	}
	c.resumeMuxAI(ctx, run, p, d)
	return nil
}

// claimMuxAIApprovalLocked reserves the one running slot while consuming the pending review.
func (c *Core) claimMuxAIApprovalLocked(id string, p *muxAIPending) (*muxAIRun, context.Context) {
	ctx, cancel := context.WithTimeout(c.ctx, muxAITurnTimeout)
	run := &muxAIRun{turnID: p.turn.Principal.TurnID, cancel: cancel, done: make(chan struct{})}
	delete(c.muxai.pending, id)
	c.muxai.running = run
	return run, ctx
}

func (c *Core) resumeMuxAI(ctx context.Context, run *muxAIRun, p *muxAIPending, d muxai.Decision) {
	c.wireMuxAIHooks(p.turn)
	c.goMuxAITurn(func() {
		defer run.cancel()
		c.finishMuxAITurn(run, p.turn, p.brokerP, p.turn.Resume(ctx, p.approval, d))
	})
}

// goMuxAITurn runs a turn in the background. Shutdown cancels it and waits for its last card, so the
// Store is still open for that. Once shutdown no longer admits calls, a turn starts cancelled.
func (c *Core) goMuxAITurn(turn func()) {
	c.callMu.Lock()
	tracked := !c.callsClosed
	if tracked {
		c.callWG.Add(1)
	}
	c.callMu.Unlock()
	go func() {
		if tracked {
			defer c.callWG.Done()
		}
		turn()
	}()
}

// endMuxAISession closes a finished turn's broker session and stops its device work.
func (c *Core) endMuxAISession(turnID string, bp toolbroker.Principal) {
	c.muxAIBroker().Close(bp)
	c.clearMuxAITurnText(turnID)
	if c.phone != nil {
		c.phone.CancelSession(turnID)
	}
	c.muxai.mu.Lock()
	delete(c.muxai.egress, turnID)
	delete(c.muxai.followupTargets, turnID)
	c.muxai.mu.Unlock()
	c.matterNotices.Lock()
	delete(c.matterNotices.directTurns, turnID)
	c.matterNotices.Unlock()
}

// muxAIPhoneScopes are the per-use Phone tool scopes this host supports. Each use still needs the
// live device approval policy.
func (c *Core) muxAIPhoneScopes() []toolbroker.Scope {
	if c.phone == nil {
		return nil
	}
	var out []toolbroker.Scope
	for _, name := range c.phone.Supported() {
		t, ok := phonetools.Lookup(name)
		if !ok || !t.PerUse {
			continue
		}
		if s := toolbroker.Scope(t.Scope()); !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// ensureMuxAIPhone connects Phone tools to the mux assistant once: approval cards name the turn's model
// destination, and the device's own card resumes the waiting turn.
func (c *Core) ensureMuxAIPhone() {
	if c.phone == nil {
		return
	}
	c.muxai.phoneOnce.Do(func() {
		c.phone.SetEgress(func(sessionID string) (phonetools.Egress, bool) {
			c.muxai.mu.Lock()
			defer c.muxai.mu.Unlock()
			e, ok := c.muxai.egress[sessionID]
			return e, ok
		})
		c.phone.OnDecision(c.muxAIDeviceDecision)
	})
}

// muxAIDeviceDecision resumes the turn waiting on a Phone tool's native approval card.
func (c *Core) muxAIDeviceDecision(dc phonetools.Decision) {
	s := &c.muxai
	s.mu.Lock()
	var id string
	var p *muxAIPending
	for k, v := range s.pending {
		_, targeted := v.turn.Session.(*followupTurnSession)
		if !targeted && v.approval.Device && v.turn.Principal.TurnID == dc.SessionID && v.approval.Proposal != nil &&
			v.approval.Proposal.ID == dc.ProposalID {
			id, p = k, v
		}
	}
	if p == nil {
		s.mu.Unlock()
		return
	}
	if s.running != nil {
		// The native card is gone once decided, so the decision waits for the running turn to end.
		p.deviceDecision = &dc
		s.mu.Unlock()
		return
	}
	run, ctx := c.claimMuxAIApprovalLocked(id, p)
	s.mu.Unlock()
	c.resumeMuxAIDevice(ctx, run, p, dc)
}

func (c *Core) resumeMuxAIDevice(ctx context.Context, run *muxAIRun, p *muxAIPending, dc phonetools.Decision) {
	d := muxai.Decline
	if dc.Approved && dc.Ref != "" {
		d = muxai.Approve
		p.approval.ExternalRef = dc.Ref
	}
	c.resumeMuxAI(ctx, run, p, d)
}

// forgetMuxAIChat drops Core's handle on the mux assistant chat when that chat is deleted: it stops
// a running turn, forgets pending approvals with their tool sessions and the cached history, so the
// next muxai.open makes a fresh chat instead of writing to the deleted one (mux-ai.md "Profile").
func (c *Core) forgetMuxAIChat(convID int64) {
	s := &c.muxai
	s.mu.Lock()
	if s.history == nil || s.history.ConvID != convID {
		s.mu.Unlock()
		return
	}
	run := s.running
	if run != nil && s.followupTargets[run.turnID] != 0 {
		run = nil
	}
	s.mu.Unlock()
	if run != nil {
		run.cancel()
		select {
		case <-run.done:
		case <-time.After(5 * time.Second):
		}
	}
	s.mu.Lock()
	s.history = nil
	var forgotten []*muxAIPending
	for id, pending := range s.pending {
		if _, targeted := pending.turn.Session.(*followupTurnSession); !targeted {
			forgotten = append(forgotten, pending)
			delete(s.pending, id)
		}
	}
	s.mu.Unlock()
	for _, pending := range forgotten {
		c.endMuxAISession(pending.turn.Principal.TurnID, pending.brokerP)
	}
}

// deleteMuxAIChat forgets the mux assistant chat and removes it. The removal holds the lock that
// opening the chat holds, so an open that was in flight cannot cache a handle on the removed chat.
func (c *Core) deleteMuxAIChat(convID int64) error {
	// Stopping a running turn can wait, so it happens before the open lock is taken.
	c.forgetMuxAIChat(convID)
	s := &c.muxai
	s.historyMu.Lock()
	defer s.historyMu.Unlock()
	c.forgetMuxAIChat(convID)
	return c.Store.DeleteConversation(c.ctx, convID)
}

// muxAICancel stops the running turn; calls without a result get a synthetic cancelled result.
func (c *Core) muxAICancel() {
	s := &c.muxai
	s.mu.Lock()
	s.navigation = nil
	run := s.running
	if run != nil {
		run.navigation = muxAINavigationKey{}
	}
	s.mu.Unlock()
	if run != nil {
		run.cancel()
	}
}

func (c *Core) muxAINetworkInfo() *NetworkInfo {
	caps := networks.MuxAICapabilities
	return &NetworkInfo{ID: muxai.Network, DisplayName: muxai.Title, Running: true, State: "RUNNING",
		Capabilities: &caps,
		Flows: []LoginFlow{
			{ID: "chatgpt", Name: "Sign in with ChatGPT", Description: "Use your ChatGPT plan. Sign in in your browser."},
			{ID: "endpoint", Name: "OpenAI-compatible endpoint", Description: "A base URL and API key if required. Choose a model now or later.",
				Recommended: true, Reason: "Works with OpenAI and compatible providers"},
		}}
}

// handleMuxAI answers the muxai.* methods.
func (c *Core) handleMuxAI(method string, raw json.RawMessage) (any, error) {
	p, err := parse[struct {
		ID          string                    `json:"id"`
		Label       string                    `json:"label"`
		BaseURL     string                    `json:"base_url"`
		Model       string                    `json:"model"`
		Key         string                    `json:"key"`
		KeyAction   string                    `json:"key_action"`
		Certificate *muxAIEndpointCertificate `json:"certificate"`
		Kind        string                    `json:"kind"`
		ApprovalID  string                    `json:"approval_id"`
		Decision    string                    `json:"decision"`
	}](raw)
	if err != nil {
		return nil, err
	}
	switch method {
	case "muxai.open":
		h, err := c.muxAIHistory()
		if err != nil {
			return nil, err
		}
		return map[string]any{"conversation_id": h.ConvID}, nil
	case "muxai.providers":
		ps, sel := c.muxAIProviders()
		ps = append(ps, c.muxAIGraniteProviderView())
		return map[string]any{"providers": ps, "selected": sel}, nil
	case "muxai.granite.download":
		return nil, c.startMuxAIGraniteDownload()
	case "muxai.granite.cancel":
		c.cancelMuxAIGraniteDownload()
		return nil, nil
	case "muxai.add_endpoint":
		base, err := validEndpointURL(p.BaseURL)
		if err != nil {
			return nil, err
		}
		if p.Certificate != nil && !muxAIEndpointReplacementMatches(nil, p.Certificate) {
			return nil, errMuxAICertificateChanged
		}
		approved, err := approveMuxAIEndpointCertificate(c.ctx, base, p.Certificate)
		if err != nil {
			return nil, err
		}
		// Local servers such as Ollama or LM Studio need no key; OpenAI always does.
		if u, err := url.Parse(base); err == nil && u.Host == "api.openai.com" && strings.TrimSpace(p.Key) == "" {
			return nil, errors.New("enter your OpenAI API key")
		}
		prov := muxAIProvider{ID: newMuxAIProviderID(), Kind: "endpoint", Label: strings.TrimSpace(p.Label),
			BaseURL: base, Model: strings.TrimSpace(p.Model), Ready: true, Created: time.Now().UnixMilli(),
			endpointTrust: approved}
		if prov.Label == "" {
			if u, err := url.Parse(base); err == nil {
				prov.Label = u.Hostname()
			}
		}
		if k := strings.TrimSpace(p.Key); k != "" {
			if err := c.secrets.Put(endpointSecretKey(prov.ID), k); err != nil {
				return nil, err
			}
		}
		c.muxai.providersMu.Lock()
		ps, _, err := c.muxAIProvidersForEditLocked()
		if err == nil {
			err = c.saveMuxAIProviders(append(ps, prov))
		}
		c.muxai.providersMu.Unlock()
		if err != nil {
			_ = c.secrets.Delete(prov.endpointKey())
			return nil, err
		}
		if _, err := c.muxAIHistory(); err != nil {
			return nil, err
		}
		c.publishNetwork(muxai.Network)
		return prov, nil
	case "muxai.update_endpoint":
		prov, err := c.updateMuxAIEndpoint(p.ID, p.Label, p.BaseURL, p.Model, p.KeyAction, p.Key, p.Certificate)
		if err != nil {
			return nil, err
		}
		c.publishNetwork(muxai.Network)
		return prov, nil
	case "muxai.endpoint_certificate":
		cert, err := c.muxAIEndpointCertificate(p.ID, p.BaseURL)
		if err != nil {
			return nil, err
		}
		return map[string]any{"certificate": cert}, nil
	case "muxai.trust_endpoint_certificate":
		if err := c.trustMuxAIEndpointCertificate(p.ID, p.Certificate); err != nil {
			return nil, err
		}
		c.publishNetwork(muxai.Network)
		return nil, nil
	case "muxai.new_chatgpt":
		// The ChatGPT sign-in API keys its begin, wait and cancel on this ID; muxAIProviderReady
		// adds the provider when sign-in succeeds.
		return map[string]string{"id": newMuxAIProviderID()}, nil
	case "muxai.remove":
		ps, _ := c.muxAIProviders()
		idx := slices.IndexFunc(ps, func(x muxAIProvider) bool { return x.ID == p.ID })
		if idx < 0 {
			return nil, errors.New("no such mux assistant account")
		}
		if ps[idx].Kind == "chatgpt" {
			// Revokes at OpenAI when it can; the local tokens are deleted either way.
			if err := c.chatgptSignOut(c.ctx, p.ID); err != nil {
				return nil, err
			}
		}
		ps, err = c.removeMuxAIProvider(p.ID)
		if err != nil {
			return nil, err
		}
		c.publishNetwork(muxai.Network)
		return ps, nil
	case "muxai.select":
		return nil, c.selectMuxAIProvider(p.ID, strings.TrimSpace(p.Model))
	case "muxai.set_model":
		return nil, c.setMuxAIModel(p.ID, p.Model)
	case "muxai.models":
		models, current, err := c.muxAIModels(c.ctx, p.ID)
		if err != nil {
			var challenge *muxAIEndpointCertificateRequired
			if errors.As(err, &challenge) {
				return map[string]any{"certificate": challenge.certificate}, nil
			}
			return nil, err
		}
		if models == nil {
			models = []muxai.ModelInfo{}
		}
		return map[string]any{"models": models, "current": current}, nil
	case "muxai.discover_models":
		base, err := validEndpointURL(p.BaseURL)
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(c.ctx, muxAIModelsTimeout)
		defer cancel()
		key, trust, err := c.muxAIEndpointDraft(p.ID, base, p.KeyAction, p.Key)
		if err != nil {
			return nil, err
		}
		if p.Certificate != nil {
			if !muxAIEndpointReplacementMatches(trust, p.Certificate) {
				return nil, errMuxAICertificateChanged
			}
			trust, err = approveMuxAIEndpointCertificate(ctx, base, p.Certificate)
			if err != nil {
				return nil, err
			}
		}
		client, err := muxAIEndpointTLSClient(base, trust, muxAIModelsTimeout)
		if err != nil {
			return nil, err
		}
		if trust != nil {
			defer client.CloseIdleConnections()
		}
		models, base, err := muxai.DiscoverModels(ctx, client, base, key)
		if err != nil {
			certErr := muxAIEndpointModelError(base, trust, err)
			var challenge *muxAIEndpointCertificateRequired
			if errors.As(certErr, &challenge) {
				return map[string]any{"certificate": challenge.certificate}, nil
			}
			if certErr != nil {
				// Only an explicit editor test can offer a replacement. Its credential-free
				// probe verifies the new certificate before the user sees it.
				if p.ID != "" && p.Certificate == nil && trust != nil {
					if replacement, probeErr := checkMuxAIEndpointCertificate(ctx, base, nil); probeErr == nil && replacement != nil {
						candidate := replacement.certificate()
						previous := trust.certificate().SHA256
						if candidate.SHA256 != previous {
							candidate.ReplacesSHA256 = previous
							return map[string]any{"certificate": candidate}, nil
						}
					}
				}
				return nil, certErr
			}
			return nil, modelListError(err, key)
		}
		if models == nil {
			models = []muxai.ModelInfo{}
		}
		return map[string]any{"models": models, "base_url": base}, nil
	case "muxai.decide":
		if p.Decision != "approve" && p.Decision != "decline" {
			return nil, errors.New("decision must be approve or decline")
		}
		return nil, c.muxAIDecide(p.ApprovalID, p.Decision)
	case "muxai.cancel":
		c.muxAICancel()
		return nil, nil
	case "muxai.usage":
		id, _, err := c.Store.ConversationIDByNativeID(c.ctx, muxai.ConversationNativeID)
		if err != nil {
			return nil, err
		}
		out := struct {
			ConversationID int64 `json:"conversation_id"`
			muxai.Stats
		}{ConversationID: id}
		if id > 0 {
			history := muxai.History{Store: c.Store, ConvID: id}
			out.Stats, err = history.Stats(c.ctx)
		}
		return out, err
	}
	return nil, fmt.Errorf("unknown method %s", method)
}

func (c *Core) muxAIProviderReady(ctx context.Context, id, label string) error {
	return c.muxAIProviderReadyForGrant(ctx, id, label, "")
}

// muxAIProviderReadyForGrant adds or refreshes the provider snapshot after an explicit sign-in.
func (c *Core) muxAIProviderReadyForGrant(_ context.Context, id, label, grant string) error {
	if !strings.HasPrefix(id, muxai.Network+":") || id == muxai.HostAccountID || id == muxAIGraniteID {
		return errors.New("invalid mux assistant account")
	}
	c.muxai.providersMu.Lock()
	ps, _, err := c.muxAIProvidersForEditLocked()
	if err != nil {
		c.muxai.providersMu.Unlock()
		return err
	}
	if i := slices.IndexFunc(ps, func(x muxAIProvider) bool { return x.ID == id }); i >= 0 {
		if ps[i].Kind != "chatgpt" {
			c.muxai.providersMu.Unlock()
			return errors.New("invalid ChatGPT account")
		}
		ps[i].Ready, ps[i].Label, ps[i].credentialID = true, label, grant
	} else {
		ps = append(ps, muxAIProvider{ID: id, Kind: "chatgpt", Label: label, Ready: true,
			Created: time.Now().UnixMilli(), credentialID: grant})
	}
	err = c.saveMuxAIProviders(ps)
	c.muxai.providersMu.Unlock()
	if err != nil {
		return err
	}
	if _, err := c.muxAIHistory(); err != nil {
		return err
	}
	c.publishNetwork(muxai.Network)
	return nil
}

func muxAIConversation(conv *store.Conversation) bool {
	return conv != nil && conv.Network == muxai.Network
}

// expireMuxAIAfterRestart closes what a previous run of Core left open: pending approvals cannot
// be honoured after a restart, so their cards say so and their calls get a result.
func (c *Core) expireMuxAIAfterRestart(h *muxai.History) {
	items, err := h.Items(c.ctx)
	if err != nil {
		return
	}
	for _, it := range items {
		if it.Kind != muxai.KindCard {
			continue
		}
		var card struct {
			Card     string          `json:"card"`
			State    string          `json:"state"`
			Approval json.RawMessage `json:"approval"`
		}
		if json.Unmarshal(it.Result, &card) != nil || card.Card != "approval" || card.State != "pending" {
			continue
		}
		it.Text = strings.Replace(it.Text,
			prompts.MustRender("tool-runtime/responses/cards/approval-prefix.mustache", map[string]any{"state": "needed"}),
			prompts.MustRender("tool-runtime/responses/cards/approval-prefix.mustache", map[string]any{"state": "expired"}), 1)
		it.Result = renderMuxAIApprovalData("expired", card.Approval)
		_ = h.UpdateCard(c.ctx, it)
	}
	_ = muxai.CloseOpenCalls(c.ctx, h, "expired", prompts.MustRender("tool-runtime/responses/cards/restarted-call.mustache", nil))
}
