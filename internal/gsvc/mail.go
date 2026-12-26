package gsvc

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"mime"
	"net/http"
	"net/mail"
	"net/url"
	"slices"
	"sort"
	"strings"

	"golang.org/x/oauth2"
	gmail "google.golang.org/api/gmail/v1"
	"google.golang.org/api/googleapi"
)

// ErrHistoryExpired is returned when startHistoryId is too old for incremental sync.
var ErrHistoryExpired = errors.New("gmail history expired")

type Attachment struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
	MimeType string `json:"mime_type"`
	Size     int64  `json:"size"`
}

// FullMessage is a message with its decoded body.
type FullMessage struct {
	Message
	Cc          string       `json:"cc,omitzero"`
	Bcc         string       `json:"bcc,omitzero"`
	ReplyTo     string       `json:"reply_to,omitzero"`
	MessageID   string       `json:"message_id,omitzero"`
	References  string       `json:"references,omitzero"`
	HTML        string       `json:"html,omitzero"`
	Text        string       `json:"text,omitzero"`
	Attachments []Attachment `json:"attachments"`
}

func toFullMessage(msg *gmail.Message) *FullMessage {
	labels := make([]string, len(msg.LabelIds))
	copy(labels, msg.LabelIds)
	out := &FullMessage{
		Message: Message{
			ID:           msg.Id,
			ThreadID:     msg.ThreadId,
			Snippet:      html.UnescapeString(msg.Snippet),
			LabelIDs:     labels,
			InternalDate: msg.InternalDate,
		},
		Attachments: []Attachment{},
	}
	if msg.Payload == nil {
		return out
	}
	for _, h := range msg.Payload.Headers {
		switch strings.ToLower(h.Name) {
		case "from":
			out.From = h.Value
		case "to":
			out.To = h.Value
		case "cc":
			out.Cc = h.Value
		case "bcc":
			out.Bcc = h.Value
		case "reply-to":
			out.ReplyTo = h.Value
		case "subject":
			out.Subject = h.Value
		case "date":
			out.Date = h.Value
		case "message-id":
			out.MessageID = h.Value
		case "references":
			out.References = h.Value
		}
	}
	walkParts(msg.Payload, out)
	return out
}

// GetMessage fetches a message with its full body.
func GetMessage(ctx context.Context, ts oauth2.TokenSource, id string) (*FullMessage, error) {
	svc, err := newGmail(ctx, ts)
	if err != nil {
		return nil, err
	}
	msg, err := svc.Users.Messages.Get("me", id).Format("full").Context(ctx).Do()
	if err != nil {
		return nil, err
	}
	return toFullMessage(msg), nil
}

// GetThread fetches every message in a Gmail conversation thread with full bodies.
func GetThread(ctx context.Context, ts oauth2.TokenSource, threadID string) (*ThreadDetail, error) {
	svc, err := newGmail(ctx, ts)
	if err != nil {
		return nil, err
	}
	t, err := svc.Users.Threads.Get("me", threadID).Format("full").Context(ctx).Do()
	if err != nil {
		return nil, err
	}
	msgs := make([]FullMessage, 0, len(t.Messages))
	labelSet := make(map[string]struct{})
	var labels []string
	subject := ""
	for _, gm := range t.Messages {
		fm := toFullMessage(gm)
		if subject == "" && strings.TrimSpace(fm.Subject) != "" {
			subject = fm.Subject
		}
		for _, lid := range fm.LabelIDs {
			if _, seen := labelSet[lid]; !seen {
				labelSet[lid] = struct{}{}
				labels = append(labels, lid)
			}
		}
		msgs = append(msgs, *fm)
	}
	sort.Slice(msgs, func(i, j int) bool {
		if msgs[i].InternalDate == msgs[j].InternalDate {
			return msgs[i].ID < msgs[j].ID
		}
		return msgs[i].InternalDate < msgs[j].InternalDate
	})
	if labels == nil {
		labels = []string{}
	}
	return &ThreadDetail{
		ID:       t.Id,
		Subject:  subject,
		LabelIDs: labels,
		Messages: msgs,
	}, nil
}

// ModifyThread adds/removes labels on every message in a thread.
func ModifyThread(ctx context.Context, ts oauth2.TokenSource, threadID string, add, remove []string) error {
	svc, err := newGmail(ctx, ts)
	if err != nil {
		return err
	}
	_, err = svc.Users.Threads.Modify("me", threadID, &gmail.ModifyThreadRequest{
		AddLabelIds:    add,
		RemoveLabelIds: remove,
	}).Context(ctx).Do()
	return err
}

// TrashThread moves a thread to trash (or restores it).
func TrashThread(ctx context.Context, ts oauth2.TokenSource, threadID string, restore bool) error {
	svc, err := newGmail(ctx, ts)
	if err != nil {
		return err
	}
	if restore {
		_, err = svc.Users.Threads.Untrash("me", threadID).Context(ctx).Do()
	} else {
		_, err = svc.Users.Threads.Trash("me", threadID).Context(ctx).Do()
	}
	return err
}

func walkParts(p *gmail.MessagePart, out *FullMessage) {
	switch {
	case p.Filename != "" && p.Body != nil && p.Body.AttachmentId != "":
		out.Attachments = append(out.Attachments, Attachment{
			ID: p.Body.AttachmentId, Filename: p.Filename, MimeType: p.MimeType, Size: p.Body.Size,
		})
	case p.MimeType == "text/html" && p.Body != nil && out.HTML == "":
		out.HTML = decodeBody(p.Body.Data)
	case p.MimeType == "text/plain" && p.Body != nil && out.Text == "":
		out.Text = decodeBody(p.Body.Data)
	}
	for _, c := range p.Parts {
		walkParts(c, out)
	}
}

func decodeBody(data string) string {
	if data == "" {
		return ""
	}
	b, err := base64.URLEncoding.DecodeString(data)
	if err != nil {
		b, err = base64.RawURLEncoding.DecodeString(data)
		if err != nil {
			return ""
		}
	}
	return string(b)
}

// GetAttachment returns the raw bytes of an attachment.
func GetAttachment(ctx context.Context, ts oauth2.TokenSource, msgID, attID string) ([]byte, error) {
	svc, err := newGmail(ctx, ts)
	if err != nil {
		return nil, err
	}
	a, err := svc.Users.Messages.Attachments.Get("me", msgID, attID).Context(ctx).Do()
	if err != nil {
		return nil, err
	}
	b, err := base64.URLEncoding.DecodeString(a.Data)
	if err != nil {
		return base64.RawURLEncoding.DecodeString(a.Data)
	}
	return b, nil
}

type Label struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Type           string `json:"type"`
	MessagesTotal  int64  `json:"messages_total"`
	MessagesUnread int64  `json:"messages_unread"`
	ThreadsUnread  int64  `json:"threads_unread"`
}

// ListLabels returns all labels with counts fetched via the Gmail HTTP Batch API.
func ListLabels(ctx context.Context, ts oauth2.TokenSource) ([]Label, error) {
	svc, err := newGmail(ctx, ts)
	if err != nil {
		return nil, err
	}
	res, err := svc.Users.Labels.List("me").Fields("labels(id,name,type)").Context(ctx).Do()
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(res.Labels))
	for _, l := range res.Labels {
		if l.Id != "" {
			ids = append(ids, l.Id)
		}
	}
	return BatchGetLabels(ctx, ts, ids)
}

// LabelDelta holds deduplicated label additions and removals for one message.
type LabelDelta struct {
	Added   []string
	Removed []string
}

// HistoryResult summarizes incremental changes since a startHistoryId.
type HistoryResult struct {
	HistoryID    uint64
	AddedIDs     []string
	DeletedIDs   []string
	LabelChanges map[string]LabelDelta
}

// ListHistory fetches incremental changes after startHistoryID.
// It returns ErrHistoryExpired if Google reports HTTP 404 (history too old).
func ListHistory(ctx context.Context, ts oauth2.TokenSource, startHistoryID uint64) (*HistoryResult, error) {
	svc, err := newGmail(ctx, ts)
	if err != nil {
		return nil, err
	}

	result := &HistoryResult{
		HistoryID:    startHistoryID,
		LabelChanges: make(map[string]LabelDelta),
	}
	addedSet := make(map[string]struct{})
	deletedSet := make(map[string]struct{})

	pageToken := ""
	for {
		call := svc.Users.History.List("me").
			StartHistoryId(startHistoryID).
			HistoryTypes("messageAdded", "messageDeleted", "labelAdded", "labelRemoved").
			MaxResults(500).
			Fields("historyId,nextPageToken,history(messagesAdded/message/id,messagesDeleted/message/id,labelsAdded(message/id,labelIds),labelsRemoved(message/id,labelIds))").
			Context(ctx)
		if pageToken != "" {
			call = call.PageToken(pageToken)
		}
		res, err := call.Do()
		if err != nil {
			var gerr *googleapi.Error
			if errors.As(err, &gerr) && gerr.Code == http.StatusNotFound {
				return nil, ErrHistoryExpired
			}
			return nil, err
		}
		if res.HistoryId > result.HistoryID {
			result.HistoryID = res.HistoryId
		}
		for _, h := range res.History {
			for _, ma := range h.MessagesAdded {
				if ma.Message != nil && ma.Message.Id != "" {
					id := ma.Message.Id
					delete(deletedSet, id)
					addedSet[id] = struct{}{}
				}
			}
			for _, md := range h.MessagesDeleted {
				if md.Message != nil && md.Message.Id != "" {
					id := md.Message.Id
					delete(addedSet, id)
					deletedSet[id] = struct{}{}
				}
			}
			for _, la := range h.LabelsAdded {
				if la.Message == nil || la.Message.Id == "" {
					continue
				}
				d := result.LabelChanges[la.Message.Id]
				for _, lid := range la.LabelIds {
					d.Removed = removeStr(d.Removed, lid)
					if !slices.Contains(d.Added, lid) {
						d.Added = append(d.Added, lid)
					}
				}
				result.LabelChanges[la.Message.Id] = d
			}
			for _, lr := range h.LabelsRemoved {
				if lr.Message == nil || lr.Message.Id == "" {
					continue
				}
				d := result.LabelChanges[lr.Message.Id]
				for _, lid := range lr.LabelIds {
					d.Added = removeStr(d.Added, lid)
					if !slices.Contains(d.Removed, lid) {
						d.Removed = append(d.Removed, lid)
					}
				}
				result.LabelChanges[lr.Message.Id] = d
			}
		}
		if res.NextPageToken == "" {
			break
		}
		pageToken = res.NextPageToken
	}

	result.AddedIDs = make([]string, 0, len(addedSet))
	for id := range addedSet {
		result.AddedIDs = append(result.AddedIDs, id)
	}
	result.DeletedIDs = make([]string, 0, len(deletedSet))
	for id := range deletedSet {
		result.DeletedIDs = append(result.DeletedIDs, id)
		delete(result.LabelChanges, id)
	}
	return result, nil
}

func removeStr(list []string, target string) []string {
	idx := slices.Index(list, target)
	if idx == -1 {
		return list
	}
	return slices.Delete(list, idx, idx+1)
}

// ModifyMessages adds/removes labels on many messages (archive, star, read/unread, spam).
func ModifyMessages(ctx context.Context, ts oauth2.TokenSource, ids, add, remove []string) error {
	svc, err := newGmail(ctx, ts)
	if err != nil {
		return err
	}
	return svc.Users.Messages.BatchModify("me", &gmail.BatchModifyMessagesRequest{
		Ids: ids, AddLabelIds: add, RemoveLabelIds: remove,
	}).Context(ctx).Do()
}

// TrashMessage moves a message to the trash (or restores it).
func TrashMessage(ctx context.Context, ts oauth2.TokenSource, id string, restore bool) error {
	svc, err := newGmail(ctx, ts)
	if err != nil {
		return err
	}
	if restore {
		_, err = svc.Users.Messages.Untrash("me", id).Context(ctx).Do()
	} else {
		_, err = svc.Users.Messages.Trash("me", id).Context(ctx).Do()
	}
	return err
}

// SendAttachment is a base64-encoded file attached to an outgoing message.
type SendAttachment struct {
	Filename string `json:"filename"`
	MimeType string `json:"mime_type"`
	Data     string `json:"data"`
}

type SendInput struct {
	From         string           `json:"from"`
	To           string           `json:"to"`
	Cc           string           `json:"cc"`
	Bcc          string           `json:"bcc"`
	Subject      string           `json:"subject"`
	HTML         string           `json:"html"`
	Text         string           `json:"text"`
	ThreadID     string           `json:"thread_id"`
	InReplyTo    string           `json:"in_reply_to"`
	References   string           `json:"references"`
	ReplyToMsgID string           `json:"reply_to_msg_id"`
	Action       string           `json:"action"`
	Attachments  []SendAttachment `json:"attachments,omitempty"`
}

// RevokeToken performs a best-effort Google OAuth token revocation.
func RevokeToken(ctx context.Context, tok *oauth2.Token) error {
	if tok == nil {
		return nil
	}
	tokenVal := tok.RefreshToken
	if tokenVal == "" {
		tokenVal = tok.AccessToken
	}
	if tokenVal == "" {
		return nil
	}
	form := url.Values{"token": {tokenVal}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://oauth2.googleapis.com/revoke", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := (&http.Client{Transport: sharedTransport}).Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("google token revoke http %d", resp.StatusCode)
	}
	return nil
}

// Send sends a message built from in. Returns the new message ID and thread ID.
func Send(ctx context.Context, ts oauth2.TokenSource, in SendInput) (id, threadID string, err error) {
	if _, err := mail.ParseAddressList(in.To); err != nil {
		return "", "", fmt.Errorf("invalid recipient: %w", err)
	}
	for _, f := range []string{in.Cc, in.Bcc} {
		if f != "" {
			if _, err := mail.ParseAddressList(f); err != nil {
				return "", "", fmt.Errorf("invalid recipient: %w", err)
			}
		}
	}
	svc, err := newGmail(ctx, ts)
	if err != nil {
		return "", "", err
	}
	raw := buildMIME(in)
	m := &gmail.Message{
		Raw:      base64.URLEncoding.EncodeToString(raw),
		ThreadId: in.ThreadID,
	}
	sent, err := svc.Users.Messages.Send("me", m).Context(ctx).Do()
	if err != nil {
		return "", "", err
	}
	return sent.Id, sent.ThreadId, nil
}

// safeHeader strips CR/LF to prevent header injection.
func safeHeader(s string) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(s)
}

func randomBoundary(prefix string) string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

func buildMIME(in SendInput) []byte {
	var b bytes.Buffer
	h := func(k, v string) {
		if v != "" {
			fmt.Fprintf(&b, "%s: %s\r\n", k, safeHeader(v))
		}
	}
	h("From", in.From)
	h("To", in.To)
	h("Cc", in.Cc)
	h("Bcc", in.Bcc)
	h("Subject", mime.QEncoding.Encode("utf-8", in.Subject))
	h("In-Reply-To", in.InReplyTo)
	h("References", in.References)
	h("MIME-Version", "1.0")

	writeBodyPart := func(w *bytes.Buffer) {
		if in.HTML == "" {
			w.WriteString("Content-Type: text/plain; charset=\"UTF-8\"\r\n")
			w.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
			w.WriteString(wrap76(base64.StdEncoding.EncodeToString([]byte(in.Text))))
			return
		}
		altBoundary := randomBoundary("=_alt")
		fmt.Fprintf(w, "Content-Type: multipart/alternative; boundary=\"%s\"\r\n\r\n", altBoundary)
		part := func(ctype, body string) {
			fmt.Fprintf(w, "--%s\r\nContent-Type: %s; charset=\"UTF-8\"\r\nContent-Transfer-Encoding: base64\r\n\r\n%s",
				altBoundary, ctype, wrap76(base64.StdEncoding.EncodeToString([]byte(body))))
		}
		part("text/plain", in.Text)
		part("text/html", in.HTML)
		fmt.Fprintf(w, "--%s--\r\n", altBoundary)
	}

	if len(in.Attachments) == 0 {
		writeBodyPart(&b)
		return b.Bytes()
	}

	mixBoundary := randomBoundary("=_mix")
	fmt.Fprintf(&b, "Content-Type: multipart/mixed; boundary=\"%s\"\r\n\r\n", mixBoundary)
	fmt.Fprintf(&b, "--%s\r\n", mixBoundary)
	writeBodyPart(&b)

	for _, att := range in.Attachments {
		rawData, err := base64.StdEncoding.DecodeString(strings.TrimSpace(att.Data))
		if err != nil {
			continue
		}
		mimeType := safeHeader(att.MimeType)
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		filename := safeHeader(att.Filename)
		if filename == "" {
			filename = "attachment"
		}
		disp := mime.FormatMediaType("attachment", map[string]string{"filename": filename})
		ctype := mime.FormatMediaType(mimeType, map[string]string{"name": filename})
		if ctype == "" {
			ctype = "application/octet-stream"
		}
		fmt.Fprintf(&b, "--%s\r\nContent-Type: %s\r\nContent-Disposition: %s\r\nContent-Transfer-Encoding: base64\r\n\r\n%s",
			mixBoundary, ctype, disp, wrap76(base64.StdEncoding.EncodeToString(rawData)))
	}
	fmt.Fprintf(&b, "--%s--\r\n", mixBoundary)
	return b.Bytes()
}

func wrap76(s string) string {
	var b strings.Builder
	for len(s) > 76 {
		b.WriteString(s[:76])
		b.WriteString("\r\n")
		s = s[76:]
	}
	b.WriteString(s)
	b.WriteString("\r\n")
	return b.String()
}

// Profile returns the account's address, totals and current historyId.
type Profile struct {
	Email         string `json:"email"`
	MessagesTotal int64  `json:"messages_total"`
	ThreadsTotal  int64  `json:"threads_total"`
	HistoryID     uint64 `json:"history_id"`
}

func GetProfile(ctx context.Context, ts oauth2.TokenSource) (*Profile, error) {
	svc, err := newGmail(ctx, ts)
	if err != nil {
		return nil, err
	}
	p, err := svc.Users.GetProfile("me").Context(ctx).Do()
	if err != nil {
		return nil, err
	}
	return &Profile{
		Email:         p.EmailAddress,
		MessagesTotal: p.MessagesTotal,
		ThreadsTotal:  p.ThreadsTotal,
		HistoryID:     p.HistoryId,
	}, nil
}
