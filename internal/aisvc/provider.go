// Package aisvc provides a provider-agnostic AI assistant for thread summaries,
// smart replies, and inline draft generation (OpenRouter first; extensible to
// OpenAI, Anthropic, and Gemini).
package aisvc

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/thekiharani/Mailfold/internal/config"
)

const maxContextChars = 12000

// ChatMessage is a single role/content turn sent to an LLM provider.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatRequest configures a completion call.
type ChatRequest struct {
	Messages    []ChatMessage
	JSON        bool
	Temperature float64
	MaxTokens   int
}

// Provider is implemented by each upstream LLM backend (openrouter, openai, anthropic, gemini).
type Provider interface {
	Name() string
	Model() string
	Complete(ctx context.Context, req ChatRequest) (string, error)
}

// ThreadMessageInput is the sanitized, plain-text representation of one email in a thread.
type ThreadMessageInput struct {
	From string
	To   string
	Date string
	Body string
}

// ThreadSummaryResult is the structured summary cached per thread.
type ThreadSummaryResult struct {
	Summary     string   `json:"summary"`
	KeyPoints   []string `json:"key_points"`
	ActionItems []string `json:"action_items"`
}

// DraftInput describes an AI draft or rewrite request.
type DraftInput struct {
	Instruction  string
	AccountEmail string
	Subject      string
	CurrentDraft string
	Thread       []ThreadMessageInput
}

// DraftResult is the generated email draft.
type DraftResult struct {
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// Service exposes high-level email AI operations backed by any Provider.
type Service struct {
	provider Provider
	endpoint string
}

// New constructs an AI Service from cfg.
func New(cfg *config.AIConfig) (*Service, error) {
	if cfg == nil || strings.TrimSpace(cfg.APIKey) == "" {
		return nil, fmt.Errorf("AI_API_KEY is required")
	}
	switch strings.ToLower(strings.TrimSpace(cfg.Provider)) {
	case "", "openrouter":
		provider := newOpenRouter(cfg)
		return &Service{provider: provider, endpoint: provider.baseURL}, nil
	default:
		return nil, fmt.Errorf("unsupported AI_PROVIDER %q (currently supported: openrouter)", cfg.Provider)
	}
}

// ProviderName returns the active provider identifier.
func (s *Service) ProviderName() string { return s.provider.Name() }

// ModelName returns the active model identifier.
func (s *Service) ModelName() string { return s.provider.Model() }

func (s *Service) Endpoint() string { return s.endpoint }

func formatThreadContext(subject string, msgs []ThreadMessageInput) string {
	var b strings.Builder
	if strings.TrimSpace(subject) != "" {
		fmt.Fprintf(&b, "Subject: %s\n\n", strings.TrimSpace(subject))
	}
	remaining := maxContextChars
	for i, m := range msgs {
		if remaining <= 0 {
			break
		}
		header := fmt.Sprintf("--- Message %d ---\nFrom: %s\nTo: %s\nDate: %s\n", i+1, m.From, m.To, m.Date)
		body := strings.TrimSpace(m.Body)
		if len(body) > 2500 {
			body = body[:2500] + "\n[truncated]"
		}
		chunk := header + body + "\n\n"
		if len(chunk) > remaining {
			chunk = chunk[:remaining]
		}
		b.WriteString(chunk)
		remaining -= len(chunk)
	}
	return b.String()
}

// extractJSON strips optional markdown code fences around JSON output.
func extractJSON(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "```") {
		if idx := strings.Index(s, "\n"); idx >= 0 {
			s = s[idx+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
		s = strings.TrimSpace(s)
	}
	if start := strings.Index(s, "{"); start >= 0 {
		if end := strings.LastIndex(s, "}"); end > start {
			return s[start : end+1]
		}
	}
	return s
}

// SummarizeThread generates a concise TL;DR, key points, and action items for a thread.
func (s *Service) SummarizeThread(ctx context.Context, subject string, msgs []ThreadMessageInput) (*ThreadSummaryResult, error) {
	if len(msgs) == 0 {
		return &ThreadSummaryResult{Summary: "", KeyPoints: []string{}, ActionItems: []string{}}, nil
	}
	sys := `You are a concise executive email assistant. Summarize the email thread strictly from the provided content.
Return ONLY valid JSON matching: {"summary":"1-2 sentence TL;DR","key_points":["short bullet"],"action_items":["specific next step or deadline"]}.
Keep arrays concise (0-4 items each). If there are no action items, return [].`

	raw, err := s.provider.Complete(ctx, ChatRequest{
		Messages: []ChatMessage{
			{Role: "system", Content: sys},
			{Role: "user", Content: formatThreadContext(subject, msgs)},
		},
		JSON:        true,
		Temperature: 0.2,
		MaxTokens:   500,
	})
	if err != nil {
		return nil, err
	}
	var res ThreadSummaryResult
	if err := json.Unmarshal([]byte(extractJSON(raw)), &res); err != nil {
		return nil, fmt.Errorf("parse ai summary json: %w", err)
	}
	if res.KeyPoints == nil {
		res.KeyPoints = []string{}
	}
	if res.ActionItems == nil {
		res.ActionItems = []string{}
	}
	return &res, nil
}

// SuggestReplies produces 3 brief, natural reply options for the latest message in a thread.
func (s *Service) SuggestReplies(ctx context.Context, accountEmail, subject string, msgs []ThreadMessageInput) ([]string, error) {
	if len(msgs) == 0 {
		return []string{}, nil
	}
	sys := fmt.Sprintf(`You are drafting quick one-click email replies on behalf of %s.
Return ONLY valid JSON matching: {"replies":["reply 1","reply 2","reply 3"]}.
Give exactly 3 distinct, natural, ready-to-send replies (each 1-2 short sentences, no placeholders, no greeting header repetition unless natural, no sign-off needed).`, accountEmail)

	raw, err := s.provider.Complete(ctx, ChatRequest{
		Messages: []ChatMessage{
			{Role: "system", Content: sys},
			{Role: "user", Content: formatThreadContext(subject, msgs)},
		},
		JSON:        true,
		Temperature: 0.5,
		MaxTokens:   400,
	})
	if err != nil {
		return nil, err
	}
	var payload struct {
		Replies []string `json:"replies"`
	}
	if err := json.Unmarshal([]byte(extractJSON(raw)), &payload); err != nil {
		return nil, fmt.Errorf("parse ai replies json: %w", err)
	}
	out := make([]string, 0, min(len(payload.Replies), 3))
	for _, r := range payload.Replies {
		if t := strings.TrimSpace(r); t != "" {
			out = append(out, t)
		}
		if len(out) == 3 {
			break
		}
	}
	return out, nil
}

// DraftReply writes or rewrites an email draft according to in.Instruction.
func (s *Service) DraftReply(ctx context.Context, in DraftInput) (*DraftResult, error) {
	sys := fmt.Sprintf(`You are an expert email writing assistant acting for %s.
Write clear, natural, human emails matching the user's instruction.
Do NOT include quoted previous emails in the body.
Return ONLY valid JSON matching: {"subject":"string","body":"plain text email body with clean paragraph breaks"}.`, in.AccountEmail)

	var user strings.Builder
	fmt.Fprintf(&user, "Instruction: %s\n", strings.TrimSpace(in.Instruction))
	if strings.TrimSpace(in.Subject) != "" {
		fmt.Fprintf(&user, "Current subject: %s\n", strings.TrimSpace(in.Subject))
	}
	if strings.TrimSpace(in.CurrentDraft) != "" {
		fmt.Fprintf(&user, "\nCurrent draft to refine:\n%s\n", strings.TrimSpace(in.CurrentDraft))
	}
	if len(in.Thread) > 0 {
		fmt.Fprintf(&user, "\nThread context:\n%s", formatThreadContext(in.Subject, in.Thread))
	}

	raw, err := s.provider.Complete(ctx, ChatRequest{
		Messages: []ChatMessage{
			{Role: "system", Content: sys},
			{Role: "user", Content: user.String()},
		},
		JSON:        true,
		Temperature: 0.4,
		MaxTokens:   800,
	})
	if err != nil {
		return nil, err
	}
	var res DraftResult
	if err := json.Unmarshal([]byte(extractJSON(raw)), &res); err != nil {
		return nil, fmt.Errorf("parse ai draft json: %w", err)
	}
	res.Body = strings.TrimSpace(res.Body)
	res.Subject = strings.TrimSpace(res.Subject)
	if res.Subject == "" {
		res.Subject = in.Subject
	}
	return &res, nil
}
