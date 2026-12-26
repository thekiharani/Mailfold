package zohosvc

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/mail"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/thekiharani/Mailfold/internal/gsvc"
)

// flexString decodes JSON strings or numbers (Zoho returns IDs inconsistently across endpoints).
type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		*f = ""
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		var str string
		if err := json.Unmarshal(b, &str); err != nil {
			return err
		}
		*f = flexString(str)
		return nil
	}
	*f = flexString(s)
	return nil
}

// flexInt64 decodes JSON numbers or quoted numeric strings.
type flexInt64 int64

func (f *flexInt64) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return nil // tolerate malformed timestamps gracefully
	}
	*f = flexInt64(n)
	return nil
}

// Account represents a mailbox registered in Zoho Mail.
type Account struct {
	AccountKey   string // Zoho Mail accountId
	EmailAddress string
}

type zohoAccountRow struct {
	AccountID        flexString      `json:"accountId"`
	PrimaryEmail     string          `json:"primaryEmailAddress"`
	MailboxEmail     string          `json:"mailboxAddress"`
	EmailAddress     json.RawMessage `json:"emailAddress"`
	IncomingUserName string          `json:"incomingUserName"`
}

func extractZohoEmail(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return ""
	}
	if strings.HasPrefix(s, `"`) {
		var str string
		if err := json.Unmarshal(raw, &str); err != nil {
			return ""
		}
		return strings.TrimSpace(str)
	}
	if strings.HasPrefix(s, "[") {
		var entries []struct {
			MailID    string `json:"mailId"`
			IsPrimary bool   `json:"isPrimary"`
		}
		if err := json.Unmarshal(raw, &entries); err != nil {
			return ""
		}
		first := ""
		for _, e := range entries {
			id := strings.TrimSpace(e.MailID)
			if id == "" {
				continue
			}
			if e.IsPrimary {
				return id
			}
			if first == "" {
				first = id
			}
		}
		return first
	}
	return ""
}

func (a zohoAccountRow) toAccount() Account {
	key := string(a.AccountID)
	email := a.PrimaryEmail
	if email == "" {
		email = a.MailboxEmail
	}
	if email == "" {
		email = extractZohoEmail(a.EmailAddress)
	}
	if email == "" {
		email = a.IncomingUserName
	}
	return Account{AccountKey: strings.TrimSpace(key), EmailAddress: strings.TrimSpace(email)}
}

// ListAccountsWithToken discovers all Zoho Mail mailboxes authorized by accessToken.
func (c *Client) ListAccountsWithToken(ctx context.Context, accessToken string) ([]Account, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.MailURL+"/api/accounts", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Zoho-oauthtoken "+accessToken)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var buf struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&buf); err != nil {
		return nil, fmt.Errorf("zoho list accounts decode: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("zoho list accounts http %d", resp.StatusCode)
	}

	var rows []zohoAccountRow
	if err := json.Unmarshal(buf.Data, &rows); err != nil {
		var wrapped struct {
			Accounts []zohoAccountRow `json:"accounts"`
		}
		if err2 := json.Unmarshal(buf.Data, &wrapped); err2 == nil && len(wrapped.Accounts) > 0 {
			rows = wrapped.Accounts
		} else {
			var single zohoAccountRow
			if err3 := json.Unmarshal(buf.Data, &single); err3 != nil {
				return nil, fmt.Errorf("zoho parse accounts payload: %w", err)
			}
			rows = []zohoAccountRow{single}
		}
	}

	out := make([]Account, 0, len(rows))
	for _, r := range rows {
		acc := r.toAccount()
		if acc.AccountKey != "" && acc.EmailAddress != "" {
			out = append(out, acc)
		}
	}
	return out, nil
}

type zohoFolder struct {
	FolderID       flexString `json:"folderId"`
	FolderName     string     `json:"folderName"`
	FolderType     string     `json:"folderType"`
	Path           string     `json:"path"`
	ParentFolderID flexString `json:"parentFolderId"`
	UnreadCount    flexInt64  `json:"unreadCount"`
	MessageCount   flexInt64  `json:"messageCount"`
}

func canonicalFolderID(f zohoFolder) (id string, isSystem bool) {
	parent := strings.TrimSpace(string(f.ParentFolderID))
	if parent != "" && parent != "-1" && parent != "0" {
		return "", false
	}
	if strings.Contains(strings.Trim(strings.TrimSpace(f.Path), "/"), "/") {
		return "", false
	}
	key := strings.ToLower(strings.TrimSpace(f.FolderName))
	if key == "" {
		key = strings.ToLower(strings.TrimSpace(f.FolderType))
	}
	switch key {
	case "inbox":
		return "INBOX", true
	case "sent", "sent mail":
		return "SENT", true
	case "draft", "drafts":
		return "DRAFT", true
	case "spam", "junk":
		return "SPAM", true
	case "trash", "deleted", "deleted items", "bin":
		return "TRASH", true
	case "archive":
		return "ARCHIVE", true
	default:
		return "", false
	}
}

// ListFolders returns canonicalized labels/folders plus a canonicalID -> zohoFolderID map.
func (c *Client) ListFolders(ctx context.Context, email, accountID string) ([]gsvc.Label, map[string]string, error) {
	path := fmt.Sprintf("/api/accounts/%s/folders", url.PathEscape(accountID))
	raw, _, err := c.doRequest(ctx, email, http.MethodGet, path, nil, "application/json")
	if err != nil {
		return nil, nil, err
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, nil, err
	}

	var folders []zohoFolder
	if err := json.Unmarshal(env.Data, &folders); err != nil {
		var wrapped struct {
			Folders []zohoFolder `json:"folders"`
		}
		if err2 := json.Unmarshal(env.Data, &wrapped); err2 != nil {
			return nil, nil, err
		}
		folders = wrapped.Folders
	}

	labels := make([]gsvc.Label, 0, len(folders))
	folderMap := make(map[string]string, len(folders))
	seen := make(map[string]struct{}, len(folders))
	for _, f := range folders {
		fid := string(f.FolderID)
		if fid == "" {
			continue
		}
		canonID, isSys := canonicalFolderID(f)
		labelType := "user"
		if isSys && folderMap[canonID] == "" {
			labelType = "system"
		} else {
			canonID = fid
		}
		if _, dup := seen[canonID]; dup {
			continue
		}
		seen[canonID] = struct{}{}
		folderMap[canonID] = fid
		labels = append(labels, gsvc.Label{
			ID:             canonID,
			Name:           f.FolderName,
			Type:           labelType,
			MessagesTotal:  int64(f.MessageCount),
			MessagesUnread: int64(f.UnreadCount),
			ThreadsUnread:  int64(f.UnreadCount),
		})
	}
	return labels, folderMap, nil
}

type zohoMessage struct {
	MessageID    flexString `json:"messageId"`
	ThreadID     flexString `json:"threadId"`
	FolderID     flexString `json:"folderId"`
	FromAddress  string     `json:"fromAddress"`
	Sender       string     `json:"sender"`
	ToAddress    string     `json:"toAddress"`
	CcAddress    string     `json:"ccAddress"`
	Subject      string     `json:"subject"`
	Summary      string     `json:"summary"`
	ReceivedTime flexInt64  `json:"receivedTime"`
	SentDateGMT  flexInt64  `json:"sentDateInGMT"`
	Status       flexString `json:"status"`
	Status2      flexString `json:"status2"`
	IsRead       *bool      `json:"isRead"`
	FlagID       flexString `json:"flagid"`
}

func (m zohoMessage) toMessage(canonicalLabel string) gsvc.Message {
	id := string(m.MessageID)
	tid := string(m.ThreadID)
	if tid == "" {
		tid = id
	}
	from := strings.TrimSpace(html.UnescapeString(m.FromAddress))
	sender := strings.TrimSpace(html.UnescapeString(m.Sender))
	if sender != "" && from != "" && !strings.EqualFold(sender, from) && !strings.Contains(from, "<") {
		from = fmt.Sprintf("%s <%s>", sender, from)
	} else if from == "" {
		from = sender
	}

	ts := int64(m.ReceivedTime)
	if ts == 0 {
		ts = int64(m.SentDateGMT)
	}

	labels := []string{}
	if canonicalLabel != "" {
		labels = append(labels, canonicalLabel)
	}
	var unread bool
	if m.IsRead != nil {
		unread = !*m.IsRead
	} else {
		unread = string(m.Status) == "0"
	}
	if unread {
		labels = append(labels, "UNREAD")
	}
	flag := strings.TrimSpace(string(m.FlagID))
	if flag != "" && flag != "flag_not_set" && flag != "0" {
		labels = append(labels, "STARRED")
	}

	return gsvc.Message{
		ID:           id,
		ThreadID:     tid,
		From:         from,
		To:           strings.TrimSpace(html.UnescapeString(m.ToAddress)),
		Subject:      strings.TrimSpace(html.UnescapeString(m.Subject)),
		Snippet:      strings.TrimSpace(html.UnescapeString(m.Summary)),
		LabelIDs:     labels,
		InternalDate: ts,
	}
}

func parseZohoMessages(raw []byte) ([]zohoMessage, error) {
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, err
	}
	if len(env.Data) == 0 || string(env.Data) == "null" {
		return []zohoMessage{}, nil
	}
	var msgs []zohoMessage
	if err := json.Unmarshal(env.Data, &msgs); err != nil {
		var wrapped struct {
			Messages []zohoMessage `json:"messages"`
		}
		if err2 := json.Unmarshal(env.Data, &wrapped); err2 != nil {
			return nil, err
		}
		msgs = wrapped.Messages
	}
	return msgs, nil
}

// ListFolderMessages fetches a page of messages for one folder via Direct Zoho Mail API v1.
func (c *Client) ListFolderMessages(ctx context.Context, email, accountID, zohoFolderID, canonicalLabel string, start, limit int) ([]gsvc.Message, error) {
	if start < 1 {
		start = 1
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := url.Values{
		"folderId":      {zohoFolderID},
		"start":         {strconv.Itoa(start)},
		"limit":         {strconv.Itoa(limit)},
		"includeto":     {"true"},
		"threadedMails": {"false"},
	}
	path := fmt.Sprintf("/api/accounts/%s/messages/view?%s", url.PathEscape(accountID), q.Encode())
	raw, _, err := c.doRequest(ctx, email, http.MethodGet, path, nil, "application/json")
	if err != nil {
		return nil, err
	}
	rows, err := parseZohoMessages(raw)
	if err != nil {
		return nil, err
	}
	out := make([]gsvc.Message, 0, len(rows))
	for _, r := range rows {
		if string(r.MessageID) == "" {
			continue
		}
		out = append(out, r.toMessage(canonicalLabel))
	}
	return out, nil
}

func translateSearchQuery(q string) string {
	trimmed := strings.TrimSpace(q)
	switch strings.ToLower(trimmed) {
	case "is:unread":
		return "newMails"
	case "is:starred":
		return "flagged"
	case "has:attachment":
		return "has:attachment"
	case "in:sent":
		return "sender:me"
	default:
		return "entire:" + trimmed
	}
}

// SearchMessages queries the Direct Zoho Mail search API and maps results to gsvc.Message.
func (c *Client) SearchMessages(ctx context.Context, email, accountID, query string, start, limit int, reverseFolderMap map[string]string) ([]gsvc.Message, error) {
	if start < 1 {
		start = 1
	}
	if limit <= 0 || limit > 200 {
		limit = 30
	}
	q := url.Values{
		"searchKey": {translateSearchQuery(query)},
		"start":     {strconv.Itoa(start)},
		"limit":     {strconv.Itoa(limit)},
	}
	path := fmt.Sprintf("/api/accounts/%s/messages/search?%s", url.PathEscape(accountID), q.Encode())
	raw, _, err := c.doRequest(ctx, email, http.MethodGet, path, nil, "application/json")
	if err != nil {
		return nil, err
	}
	rows, err := parseZohoMessages(raw)
	if err != nil {
		return nil, err
	}
	out := make([]gsvc.Message, 0, len(rows))
	for _, r := range rows {
		if string(r.MessageID) == "" {
			continue
		}
		canon := reverseFolderMap[string(r.FolderID)]
		out = append(out, r.toMessage(canon))
	}
	return out, nil
}

// GetMessage fetches a message body and attachment metadata via Direct Zoho Mail API v1.
func (c *Client) GetMessage(ctx context.Context, email, accountID, folderID, msgID string, meta *gsvc.Message) (*gsvc.FullMessage, error) {
	base := fmt.Sprintf("/api/accounts/%s/folders/%s/messages/%s",
		url.PathEscape(accountID), url.PathEscape(folderID), url.PathEscape(msgID))

	var baseMsg gsvc.Message
	if meta != nil {
		baseMsg = *meta
	} else {
		rawMeta, _, err := c.doRequest(ctx, email, http.MethodGet, base+"/details", nil, "application/json")
		if err != nil {
			return nil, err
		}
		var env struct {
			Data zohoMessage `json:"data"`
		}
		if err := json.Unmarshal(rawMeta, &env); err != nil {
			return nil, err
		}
		baseMsg = env.Data.toMessage("")
	}

	rawContent, _, err := c.doRequest(ctx, email, http.MethodGet, base+"/content?includeBlockContent=true", nil, "application/json")
	if err != nil {
		return nil, err
	}
	var contentEnv struct {
		Data struct {
			Content    string `json:"content"`
			MailFormat string `json:"mailFormat"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rawContent, &contentEnv); err != nil {
		return nil, err
	}

	full := &gsvc.FullMessage{
		Message:     baseMsg,
		Attachments: []gsvc.Attachment{},
	}
	if strings.EqualFold(contentEnv.Data.MailFormat, "plaintext") {
		full.Text = contentEnv.Data.Content
	} else {
		full.HTML = contentEnv.Data.Content
	}

	// Attachment info lookup is best-effort (404 / empty means no attachments).
	if rawAtt, _, err := c.doRequest(ctx, email, http.MethodGet, base+"/attachmentinfo", nil, "application/json"); err == nil {
		type zohoAttachmentRow struct {
			AttachmentID   flexString `json:"attachmentId"`
			AttachmentName string     `json:"attachmentName"`
			AttachmentSize flexInt64  `json:"attachmentSize"`
			ContentType    string     `json:"contentType"`
		}
		var attEnv struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(rawAtt, &attEnv); err == nil && len(attEnv.Data) > 0 && string(attEnv.Data) != "null" {
			var rows []zohoAttachmentRow
			if err := json.Unmarshal(attEnv.Data, &rows); err != nil {
				var wrapped struct {
					Attachments []zohoAttachmentRow `json:"attachments"`
				}
				if err2 := json.Unmarshal(attEnv.Data, &wrapped); err2 == nil {
					rows = wrapped.Attachments
				}
			}
			for _, a := range rows {
				aid := string(a.AttachmentID)
				if aid == "" {
					continue
				}
				full.Attachments = append(full.Attachments, gsvc.Attachment{
					ID:       aid,
					Filename: a.AttachmentName,
					MimeType: a.ContentType,
					Size:     int64(a.AttachmentSize),
				})
			}
		}
	}
	return full, nil
}

// GetAttachment downloads raw bytes for a Zoho Mail message attachment.
func (c *Client) GetAttachment(ctx context.Context, email, accountID, folderID, msgID, attID string) ([]byte, error) {
	path := fmt.Sprintf("/api/accounts/%s/folders/%s/messages/%s/attachments/%s",
		url.PathEscape(accountID), url.PathEscape(folderID), url.PathEscape(msgID), url.PathEscape(attID))
	data, _, err := c.doRequest(ctx, email, http.MethodGet, path, nil, "application/octet-stream")
	return data, err
}

type zohoUploadedAttachment struct {
	StoreName      string `json:"storeName"`
	AttachmentName string `json:"attachmentName"`
	AttachmentPath string `json:"attachmentPath"`
}

func (c *Client) uploadAttachment(ctx context.Context, email, accountID string, att gsvc.SendAttachment) (zohoUploadedAttachment, error) {
	rawData, err := base64.StdEncoding.DecodeString(strings.TrimSpace(att.Data))
	if err != nil {
		return zohoUploadedAttachment{}, fmt.Errorf("invalid attachment %q: %w", att.Filename, err)
	}
	filename := strings.TrimSpace(att.Filename)
	if filename == "" {
		filename = "attachment"
	}
	path := fmt.Sprintf("/api/accounts/%s/messages/attachments?uploadType=multipart&isInline=false", url.PathEscape(accountID))
	raw, _, err := c.doMultipartFile(ctx, email, path, "attach", filename, rawData)
	if err != nil {
		return zohoUploadedAttachment{}, err
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return zohoUploadedAttachment{}, fmt.Errorf("zoho upload decode: %w", err)
	}
	var list []zohoUploadedAttachment
	if err := json.Unmarshal(env.Data, &list); err != nil || len(list) == 0 {
		var single zohoUploadedAttachment
		if err2 := json.Unmarshal(env.Data, &single); err2 != nil || single.StoreName == "" {
			return zohoUploadedAttachment{}, fmt.Errorf("zoho upload returned no attachment metadata")
		}
		return single, nil
	}
	return list[0], nil
}

// Send sends a new email or native reply/replyall/forward through Zoho Mail.
func (c *Client) Send(ctx context.Context, email, accountID string, in gsvc.SendInput) (id, threadID string, err error) {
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

	body := map[string]any{
		"fromAddress": in.From,
		"toAddress":   in.To,
		"subject":     in.Subject,
		"content":     in.HTML,
		"mailFormat":  "html",
	}
	if in.HTML == "" {
		body["content"] = in.Text
		body["mailFormat"] = "plaintext"
	}
	if in.Cc != "" {
		body["ccAddress"] = in.Cc
	}
	if in.Bcc != "" {
		body["bccAddress"] = in.Bcc
	}
	if len(in.Attachments) > 0 {
		uploaded := make([]zohoUploadedAttachment, 0, len(in.Attachments))
		for _, att := range in.Attachments {
			u, err := c.uploadAttachment(ctx, email, accountID, att)
			if err != nil {
				return "", "", err
			}
			uploaded = append(uploaded, u)
		}
		body["attachments"] = uploaded
	}

	path := fmt.Sprintf("/api/accounts/%s/messages", url.PathEscape(accountID))
	if in.ReplyToMsgID != "" && (in.Action == "reply" || in.Action == "replyall" || in.Action == "forward") {
		path = fmt.Sprintf("%s/%s", path, url.PathEscape(in.ReplyToMsgID))
		body["action"] = in.Action
	}

	raw, _, err := c.doRequest(ctx, email, http.MethodPost, path, body, "application/json")
	if err != nil {
		return "", "", err
	}
	var env struct {
		Data struct {
			MessageID flexString `json:"messageId"`
			ThreadID  flexString `json:"threadId"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &env)
	sentID := string(env.Data.MessageID)
	sentThread := string(env.Data.ThreadID)
	if sentThread == "" {
		if in.ThreadID != "" {
			sentThread = in.ThreadID
		} else {
			sentThread = sentID
		}
	}
	return sentID, sentThread, nil
}

func zohoMsgIDs(ids []string) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		if n, err := strconv.ParseInt(strings.TrimSpace(id), 10, 64); err == nil {
			out[i] = n
		} else {
			out[i] = id
		}
	}
	return out
}

// ModifyMessages applies read/unread, flag/star, trash, restore, spam, and archive changes via /updatemessage.
func (c *Client) ModifyMessages(ctx context.Context, email, accountID string, ids, add, remove []string, folderMap map[string]string) error {
	if len(ids) == 0 {
		return nil
	}
	msgIDs := zohoMsgIDs(ids)
	path := fmt.Sprintf("/api/accounts/%s/updatemessage", url.PathEscape(accountID))
	put := func(payload map[string]any) error {
		_, _, err := c.doRequest(ctx, email, http.MethodPut, path, payload, "application/json")
		return err
	}

	if slices.Contains(remove, "UNREAD") {
		if err := put(map[string]any{"mode": "markAsRead", "messageId": msgIDs}); err != nil {
			return err
		}
	}
	if slices.Contains(add, "UNREAD") {
		if err := put(map[string]any{"mode": "markAsUnread", "messageId": msgIDs}); err != nil {
			return err
		}
	}
	if slices.Contains(add, "STARRED") {
		if err := put(map[string]any{"mode": "setFlag", "messageId": msgIDs, "flagid": "important"}); err != nil {
			return err
		}
	}
	if slices.Contains(remove, "STARRED") {
		if err := put(map[string]any{"mode": "setFlag", "messageId": msgIDs, "flagid": "flag_not_set"}); err != nil {
			return err
		}
	}
	if slices.Contains(add, "TRASH") {
		if dest := folderMap["TRASH"]; dest != "" {
			if err := put(map[string]any{"mode": "moveMessage", "messageId": msgIDs, "destfolderId": dest}); err != nil {
				return err
			}
		}
	} else if slices.Contains(add, "SPAM") {
		if err := put(map[string]any{"mode": "moveToSpam", "messageId": msgIDs}); err != nil {
			return err
		}
	} else if slices.Contains(add, "INBOX") {
		if dest := folderMap["INBOX"]; dest != "" {
			if err := put(map[string]any{"mode": "moveMessage", "messageId": msgIDs, "destfolderId": dest}); err != nil {
				return err
			}
		}
	} else if slices.Contains(remove, "INBOX") {
		if dest := folderMap["ARCHIVE"]; dest != "" {
			if err := put(map[string]any{"mode": "moveMessage", "messageId": msgIDs, "destfolderId": dest}); err != nil {
				return err
			}
		} else {
			if err := put(map[string]any{"mode": "archiveMails", "messageId": msgIDs}); err != nil {
				return err
			}
		}
	}
	return nil
}
