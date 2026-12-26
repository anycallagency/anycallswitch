package anycall

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// Any Call AI.
// With ai_provider = "anycall" the switch keeps its AI agents in the customer's Any Call account,
// using the same API key as SMS and eSIM. A call reaches an agent when the switch sends it to its
// Any Call trunk as AI<agent id>; Any Call checks that the agent belongs to the account of the line
// the call came in on, then bills the AI minutes to that account under its AI plan.

// AIAgent is one agent in the Any Call account.
type AIAgent struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Provider     string `json:"provider"`
	VoiceID      string `json:"voice_id"`
	Language     string `json:"language"`
	Model        string `json:"llm_model"`
	FirstMessage string `json:"first_message"`
	Prompt       string `json:"system_prompt"`
	Transfer     string `json:"transfer_number"`
	MaxSeconds   int    `json:"max_duration_sec"`
	Enabled      any    `json:"enabled"`
	Dial         string `json:"dial"`
}

// AIVoice is one voice Any Call offers.
type AIVoice struct {
	ID         string `json:"voice_id"`
	Name       string `json:"name"`
	Accent     string `json:"accent"`
	PreviewURL string `json:"preview_url"`
}

// AIModel is one AI model choice ("" = the default).
type AIModel struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// AIPlan is the account's AI plan.
type AIPlan struct {
	Name          string `json:"name"`
	Status        string `json:"status"`
	MonthlyFee    Amount `json:"monthly_fee"`
	PerMin        Amount `json:"per_min_rate"`
	IncludedLeft  int    `json:"included_minutes_left"`
	NextBill      string `json:"next_bill_date"`
	Currency      string `json:"currency"`
	MaxConcurrent int    `json:"max_concurrent"`
}

// AIInfo is GET ai: the account's agents, voices, models and AI plan.
type AIInfo struct {
	Agents     []AIAgent `json:"agents"`
	Voices     []AIVoice `json:"voices"`
	Models     []AIModel `json:"models"`
	Plan       *AIPlan   `json:"plan"`
	PlanActive bool      `json:"plan_active"`
	Configured bool      `json:"configured"`
	Max        int       `json:"max"`
}

// AI reads the account's AI agents, voices and plan.
func (c *Client) AI(ctx context.Context) (AIInfo, error) {
	var out AIInfo
	err := c.Call(ctx, "GET", "/ai", nil, &out)
	for i, v := range out.Voices { // samples are served from Any Call's own address
		if strings.HasPrefix(v.PreviewURL, "/") {
			out.Voices[i].PreviewURL = c.Site() + v.PreviewURL
		}
	}
	return out, err
}

// Site is the Any Call web address the API lives under.
func (c *Client) Site() string {
	if u, err := url.Parse(c.Base); err == nil && u.Scheme != "" && u.Host != "" {
		return u.Scheme + "://" + u.Host
	}
	return "https://anycallagency.org"
}

// AIAgentSpec is what the switch sends for an agent.
type AIAgentSpec struct {
	Name         string `json:"name"`
	Provider     string `json:"provider"` // "standard", or "custom" for Any Call's own voices ("windows:ava_hd")
	Prompt       string `json:"system_prompt"`
	FirstMessage string `json:"first_message"`
	Language     string `json:"language"`
	VoiceID      string `json:"voice_id"`
	Model        string `json:"llm_model,omitempty"`
	Transfer     string `json:"transfer_number"`
	MaxSeconds   int    `json:"max_duration_sec"`
	Enabled      bool   `json:"enabled"`
}

// SaveAIAgent creates the agent (id 0) or changes it, and answers its Any Call id.
func (c *Client) SaveAIAgent(ctx context.Context, id int64, s AIAgentSpec) (int64, error) {
	if s.Provider == "" {
		s.Provider = "standard"
		if strings.Contains(s.VoiceID, ":") {
			s.Provider = "custom"
		}
	}
	path := "/ai/agents"
	if id > 0 {
		path += "/" + strconv.FormatInt(id, 10)
	}
	var out struct {
		ID int64 `json:"id"`
	}
	if err := c.Call(ctx, "POST", path, s, &out); err != nil {
		return 0, err
	}
	if out.ID == 0 {
		out.ID = id
	}
	if out.ID == 0 {
		return 0, fmt.Errorf("Any Call did not say which agent it made")
	}
	return out.ID, nil
}

// DeleteAIAgent removes the agent from the Any Call account.
func (c *Client) DeleteAIAgent(ctx context.Context, id int64) error {
	return c.Call(ctx, "DELETE", "/ai/agents/"+strconv.FormatInt(id, 10), nil, nil)
}

// AICall is one AI call in the Any Call account's AI call log.
type AICall struct {
	ID        int64  `json:"id"`
	AgentID   int64  `json:"agent_id"`
	Direction string `json:"direction"`
	DID       string `json:"did"`
	Caller    string `json:"caller"`
	Status    string `json:"status"`
	StartedAt string `json:"started_at"`
	EndedAt   string `json:"ended_at"`
	Billsec   int    `json:"billsec"`
	Charge    Amount `json:"charge"`
}

// AICalls reads one page of the AI call log, newest first.
func (c *Client) AICalls(ctx context.Context, page int) ([]AICall, error) {
	var out struct {
		Calls []AICall `json:"calls"`
	}
	err := c.Call(ctx, "GET", fmt.Sprintf("/ai/calls?page=%d&page_size=100", max(page, 1)), nil, &out)
	return out.Calls, err
}

// RemoteAIID reads the Any Call agent id kept in ai_agents.remote_id ("ac:12" -> 12).
func RemoteAIID(remote string) int64 {
	n, _ := strconv.ParseInt(strings.TrimPrefix(remote, "ac:"), 10, 64)
	return n
}
