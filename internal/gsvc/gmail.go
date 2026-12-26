package gsvc

import (
	"context"
	"html"
	"slices"

	"golang.org/x/oauth2"
	gmail "google.golang.org/api/gmail/v1"
)

type Message struct {
	ID       string `json:"id"`
	ThreadID string `json:"thread_id"`
	From     string `json:"from,omitzero"`
	To       string `json:"to,omitzero"`
	Subject  string `json:"subject,omitzero"`
	Date     string `json:"date,omitzero"`
	Snippet  string `json:"snippet,omitzero"`
	// LabelIDs always serializes (never null) so clients can treat it as an array.
	LabelIDs     []string `json:"label_ids"`
	InternalDate int64    `json:"internal_date,omitzero"` // unix millis
}

type MessagePage struct {
	NextPageToken      string
	ResultSizeEstimate int64
	Messages           []Message
}

type ThreadSummary struct {
	ID           string   `json:"id"`
	LatestMsgID  string   `json:"latest_msg_id"`
	MessageIDs   []string `json:"message_ids"`
	MessageCount int      `json:"message_count"`
	Participants []string `json:"participants"`
	To           string   `json:"to,omitzero"`
	Subject      string   `json:"subject,omitzero"`
	Snippet      string   `json:"snippet,omitzero"`
	InternalDate int64    `json:"internal_date"`
	LabelIDs     []string `json:"label_ids"`
	HasUnread    bool     `json:"has_unread"`
	HasStarred   bool     `json:"has_starred"`
	Account      string   `json:"account,omitempty"`
	Provider     string   `json:"provider,omitempty"`
}

type ThreadPage struct {
	NextPageToken      string
	ResultSizeEstimate int64
	Threads            []ThreadSummary
}

type ThreadDetail struct {
	ID       string        `json:"id"`
	Subject  string        `json:"subject"`
	LabelIDs []string      `json:"label_ids"`
	Messages []FullMessage `json:"messages"`
}

func toMessage(msg *gmail.Message) Message {
	labels := make([]string, len(msg.LabelIds))
	copy(labels, msg.LabelIds)
	out := Message{
		ID:           msg.Id,
		ThreadID:     msg.ThreadId,
		Snippet:      html.UnescapeString(msg.Snippet),
		LabelIDs:     labels,
		InternalDate: msg.InternalDate,
	}
	if msg.Payload != nil {
		for _, h := range msg.Payload.Headers {
			switch h.Name {
			case "From":
				out.From = h.Value
			case "To":
				out.To = h.Value
			case "Subject":
				out.Subject = h.Value
			case "Date":
				out.Date = h.Value
			}
		}
	}
	return out
}

// ListMessageIDs returns only message IDs and pagination info for a query/label filter.
func ListMessageIDs(ctx context.Context, ts oauth2.TokenSource, limit int64, pageToken, query string, labelIDs []string) (ids []string, nextPageToken string, estimate int64, err error) {
	svc, err := newGmail(ctx, ts)
	if err != nil {
		return nil, "", 0, err
	}

	call := svc.Users.Messages.List("me").
		MaxResults(limit).
		Fields("messages(id),nextPageToken,resultSizeEstimate").
		Context(ctx)
	if pageToken != "" {
		call = call.PageToken(pageToken)
	}
	if query != "" {
		call = call.Q(query)
	}
	if len(labelIDs) > 0 {
		call = call.LabelIds(labelIDs...)
	}
	if slices.Contains(labelIDs, "TRASH") || slices.Contains(labelIDs, "SPAM") {
		call = call.IncludeSpamTrash(true)
	}
	res, err := call.Do()
	if err != nil {
		return nil, "", 0, err
	}

	ids = make([]string, 0, len(res.Messages))
	for _, m := range res.Messages {
		if m.Id != "" {
			ids = append(ids, m.Id)
		}
	}
	return ids, res.NextPageToken, res.ResultSizeEstimate, nil
}

// ListMessages lists messages and fetches their metadata via the Gmail HTTP Batch API.
func ListMessages(ctx context.Context, ts oauth2.TokenSource, limit int64, pageToken, query string, labelIDs []string) (*MessagePage, error) {
	ids, next, est, err := ListMessageIDs(ctx, ts, limit, pageToken, query, labelIDs)
	if err != nil {
		return nil, err
	}
	items, err := BatchGetMessages(ctx, ts, ids)
	if err != nil {
		return nil, err
	}
	return &MessagePage{
		NextPageToken:      next,
		ResultSizeEstimate: est,
		Messages:           items,
	}, nil
}
