package dialer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"anycall-switch/internal/text"
)

// DefaultElevenLabsAPI is the provider's public address. Tests point
// ANYCALL_ELEVENLABS_API (or the elevenlabs_base_url setting) at a fake.
const DefaultElevenLabsAPI = "https://api.elevenlabs.io"

// ErrNoKey means no ElevenLabs API key has been saved under AI Setup.
var ErrNoKey = errors.New("No ElevenLabs API key is set. Add it under AI Setup.")

// ProviderError is a refusal from ElevenLabs, with its message for the person.
type ProviderError struct {
	Status int
	Msg    string
}

func (e ProviderError) Error() string {
	if e.Status == http.StatusUnauthorized {
		return "ElevenLabs refused the API key (" + e.Msg + ")."
	}
	return fmt.Sprintf("ElevenLabs answered %d: %s", e.Status, e.Msg)
}

// ElevenLabs is a small client for the parts of the ElevenLabs API the switch uses:
// account check, voices, text to speech, conversational agents and their conversations.
type ElevenLabs struct {
	Base string
	Key  string
	HTTP *http.Client
}

// NewElevenLabs reads the key and address from settings. The environment variable wins over the setting.
func NewElevenLabs(set map[string]string) *ElevenLabs {
	base := strings.TrimSpace(os.Getenv("ANYCALL_ELEVENLABS_API"))
	if base == "" {
		base = strings.TrimSpace(set["elevenlabs_base_url"])
	}
	if base == "" {
		base = DefaultElevenLabsAPI
	}
	return &ElevenLabs{Base: strings.TrimRight(base, "/"), Key: set["elevenlabs_api_key"], HTTP: &http.Client{Timeout: 45 * time.Second}}
}

func (c *ElevenLabs) do(ctx context.Context, method, path string, body, out any) ([]byte, error) {
	if c.Key == "" {
		return nil, ErrNoKey
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("xi-api-key", c.Key)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		// the key travels only in a header, so the error text never holds it
		return nil, fmt.Errorf("could not reach ElevenLabs: %v", err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 300 {
		return nil, ProviderError{Status: res.StatusCode, Msg: providerMessage(raw, res.Status)}
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return nil, fmt.Errorf("ElevenLabs sent an answer the switch could not read: %w", err)
		}
	}
	return raw, nil
}

// providerMessage pulls the human message out of {"detail": "…"} or {"detail": {"message": "…"}}.
func providerMessage(raw []byte, fallback string) string {
	var e struct {
		Detail json.RawMessage `json:"detail"`
	}
	if json.Unmarshal(raw, &e) == nil && len(e.Detail) > 0 {
		var s string
		if json.Unmarshal(e.Detail, &s) == nil && s != "" {
			return clip(s, 200)
		}
		var d struct {
			Message string `json:"message"`
			Status  string `json:"status"`
		}
		if json.Unmarshal(e.Detail, &d) == nil && (d.Message != "" || d.Status != "") {
			return clip(strings.TrimSpace(d.Message+" "+d.Status), 200)
		}
		var list []struct {
			Msg string `json:"msg"`
		}
		if json.Unmarshal(e.Detail, &list) == nil && len(list) > 0 {
			return clip(list[0].Msg, 200)
		}
	}
	return fallback
}

func clip(s string, n int) string { return text.Cut(s, n) }

// Account is what the key check shows.
type Account struct {
	Tier           string `json:"tier"`
	CharacterCount int64  `json:"character_count"`
	CharacterLimit int64  `json:"character_limit"`
}

// Check tests the key.
func (c *ElevenLabs) Check(ctx context.Context) (Account, error) {
	var a Account
	_, err := c.do(ctx, "GET", "/v1/user/subscription", nil, &a)
	return a, err
}

// Voice is one voice from the account's voice list.
type Voice struct {
	ID         string            `json:"voice_id"`
	Name       string            `json:"name"`
	Category   string            `json:"category"`
	Labels     map[string]string `json:"labels"`
	PreviewURL string            `json:"preview_url"`
}

// Voices lists the voices the key can use.
func (c *ElevenLabs) Voices(ctx context.Context) ([]Voice, error) {
	var out struct {
		Voices []Voice `json:"voices"`
	}
	if _, err := c.do(ctx, "GET", "/v1/voices", nil, &out); err != nil {
		return nil, err
	}
	return out.Voices, nil
}

// Speech turns text into 8 kHz mono WAV audio that Asterisk can play.
func (c *ElevenLabs) Speech(ctx context.Context, voiceID, model, text string) ([]byte, error) {
	if voiceID == "" {
		return nil, errors.New("Pick a voice first.")
	}
	if model == "" {
		model = "eleven_multilingual_v2"
	}
	raw, err := c.do(ctx, "POST", "/v1/text-to-speech/"+url.PathEscape(voiceID)+"?output_format=ulaw_8000",
		map[string]any{"text": text, "model_id": model}, nil)
	if err != nil {
		return nil, err
	}
	if len(raw) < 800 {
		return nil, errors.New("ElevenLabs sent back no audio.")
	}
	return WAVFromULaw(raw), nil
}

// AgentSpec is what the switch keeps for one ElevenLabs conversational agent.
type AgentSpec struct {
	Name, Prompt, FirstMessage, Language, VoiceID, LLM, TransferNumber string
	MaxSeconds                                                         int
}

func (s AgentSpec) body() map[string]any {
	prompt := map[string]any{"prompt": s.Prompt}
	if s.LLM != "" {
		prompt["llm"] = s.LLM
	}
	if s.TransferNumber != "" {
		prompt["built_in_tools"] = map[string]any{"transfer_to_number": map[string]any{
			"name": "transfer_to_number", "description": "Transfer the caller to a person when they ask for one.",
			"params": map[string]any{"system_tool_type": "transfer_to_number", "transfers": []map[string]any{
				{"phone_number": "+" + strings.TrimPrefix(s.TransferNumber, "+"), "condition": "The caller asks to speak to a person."}}}}}
	}
	agent := map[string]any{"prompt": prompt, "first_message": s.FirstMessage, "language": s.Language}
	cfg := map[string]any{"agent": agent}
	if s.VoiceID != "" {
		cfg["tts"] = map[string]any{"voice_id": s.VoiceID}
	}
	if s.MaxSeconds > 0 {
		cfg["conversation"] = map[string]any{"max_duration_seconds": s.MaxSeconds}
	}
	return map[string]any{"name": s.Name, "conversation_config": cfg}
}

// CreateAgent makes the agent at ElevenLabs and returns its id.
func (c *ElevenLabs) CreateAgent(ctx context.Context, s AgentSpec) (string, error) {
	var out struct {
		AgentID string `json:"agent_id"`
	}
	if _, err := c.do(ctx, "POST", "/v1/convai/agents/create", s.body(), &out); err != nil {
		return "", err
	}
	if out.AgentID == "" {
		return "", errors.New("ElevenLabs did not return an agent id.")
	}
	return out.AgentID, nil
}

// UpdateAgent sends the agent's settings again.
func (c *ElevenLabs) UpdateAgent(ctx context.Context, id string, s AgentSpec) error {
	_, err := c.do(ctx, "PATCH", "/v1/convai/agents/"+url.PathEscape(id), s.body(), nil)
	return err
}

// DeleteAgent removes the agent at ElevenLabs. A missing agent counts as removed.
func (c *ElevenLabs) DeleteAgent(ctx context.Context, id string) error {
	_, err := c.do(ctx, "DELETE", "/v1/convai/agents/"+url.PathEscape(id), nil, nil)
	var pe ProviderError
	if errors.As(err, &pe) && pe.Status == http.StatusNotFound {
		return nil
	}
	return err
}

// Conversation is one call an agent took.
type Conversation struct {
	ID        string `json:"conversation_id"`
	AgentID   string `json:"agent_id"`
	StartUnix int64  `json:"start_time_unix_secs"`
	Duration  int    `json:"call_duration_secs"`
	Status    string `json:"status"`
	Summary   string `json:"transcript_summary"`
	Direction string `json:"direction"`
}

// Conversations lists an agent's calls that started after the given time (newest pages first).
func (c *ElevenLabs) Conversations(ctx context.Context, agentID string, after int64) ([]Conversation, error) {
	var all []Conversation
	cursor := ""
	for page := 0; page < 20; page++ {
		q := url.Values{"agent_id": {agentID}, "page_size": {"100"}}
		if after > 0 {
			q.Set("call_start_after_unix", strconv.FormatInt(after, 10))
		}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		var out struct {
			Conversations []Conversation `json:"conversations"`
			HasMore       bool           `json:"has_more"`
			NextCursor    string         `json:"next_cursor"`
		}
		if _, err := c.do(ctx, "GET", "/v1/convai/conversations?"+q.Encode(), nil, &out); err != nil {
			return all, err
		}
		all = append(all, out.Conversations...)
		if !out.HasMore || out.NextCursor == "" {
			break
		}
		cursor = out.NextCursor
	}
	return all, nil
}

// Turn is one line of a transcript.
type Turn struct {
	Role    string `json:"role"`
	Message string `json:"message"`
	Secs    int    `json:"time_in_call_secs"`
}

// ConversationDetail is a call's transcript and phone numbers.
type ConversationDetail struct {
	Status     string `json:"status"`
	Transcript []Turn `json:"transcript"`
	Metadata   struct {
		Duration          int    `json:"call_duration_secs"`
		TerminationReason string `json:"termination_reason"`
		PhoneCall         struct {
			Direction      string `json:"direction"`
			ExternalNumber string `json:"external_number"`
			AgentNumber    string `json:"agent_number"`
		} `json:"phone_call"`
	} `json:"metadata"`
	Analysis struct {
		Summary string `json:"transcript_summary"`
	} `json:"analysis"`
}

// ConversationInfo reads one call's transcript.
func (c *ElevenLabs) ConversationInfo(ctx context.Context, id string) (ConversationDetail, error) {
	var d ConversationDetail
	_, err := c.do(ctx, "GET", "/v1/convai/conversations/"+url.PathEscape(id), nil, &d)
	return d, err
}

// ConversationAudio is one call's recording, as ElevenLabs keeps it (MP3).
func (c *ElevenLabs) ConversationAudio(ctx context.Context, id string) ([]byte, error) {
	raw, err := c.do(ctx, "GET", "/v1/convai/conversations/"+url.PathEscape(id)+"/audio", nil, nil)
	if err != nil {
		return nil, err
	}
	if len(raw) < 100 {
		return nil, errors.New("ElevenLabs has no recording for this call.")
	}
	return raw, nil
}
