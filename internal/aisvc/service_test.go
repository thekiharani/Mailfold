package aisvc

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/thekiharani/Mailfold/internal/config"
)

func TestOpenRouterServiceEndToEnd(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"message": "bad key"}})
			return
		}
		var req openRouterRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		prompt := req.Messages[0].Content
		var content string
		switch {
		case strings.Contains(prompt, "Summarize"):
			content = "```json\n{\"summary\":\"Invoice approved.\",\"key_points\":[\"Total $500\"],\"action_items\":[\"Pay by Friday\"]}\n```"
		case strings.Contains(prompt, "quick one-click"):
			content = `{"replies":["Sounds good!","Thanks, I will review.","Can we discuss tomorrow?"]}`
		default:
			content = `{"subject":"Re: Pricing","body":"Hi Alice,\n\nHappy to proceed.\n"}`
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"content": content}}},
		})
	}))
	defer srv.Close()

	svc, err := New(&config.AIConfig{
		Provider: "openrouter",
		APIKey:   "sk-test",
		Model:    "anthropic/claude-haiku-5.5",
		BaseURL:  srv.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	msgs := []ThreadMessageInput{{From: "alice@example.com", To: "me@example.com", Date: "Fri", Body: "Please pay $500 by Friday."}}

	sum, err := svc.SummarizeThread(ctx, "Invoice", msgs)
	if err != nil || sum.Summary != "Invoice approved." || len(sum.KeyPoints) != 1 || len(sum.ActionItems) != 1 {
		t.Fatalf("SummarizeThread = %+v, %v", sum, err)
	}

	replies, err := svc.SuggestReplies(ctx, "me@example.com", "Invoice", msgs)
	if err != nil || len(replies) != 3 || replies[0] != "Sounds good!" {
		t.Fatalf("SuggestReplies = %+v, %v", replies, err)
	}

	draft, err := svc.DraftReply(ctx, DraftInput{
		Instruction:  "Accept warmly",
		AccountEmail: "me@example.com",
		Subject:      "Re: Pricing",
		Thread:       msgs,
	})
	if err != nil || !strings.Contains(draft.Body, "Happy to proceed.") || draft.Subject != "Re: Pricing" {
		t.Fatalf("DraftReply = %+v, %v", draft, err)
	}

	badSvc, _ := New(&config.AIConfig{Provider: "openrouter", APIKey: "wrong", BaseURL: srv.URL})
	if _, err := badSvc.SummarizeThread(ctx, "Invoice", msgs); err == nil {
		t.Error("expected error on 401")
	}
}
