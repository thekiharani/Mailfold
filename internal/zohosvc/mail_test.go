package zohosvc

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/thekiharani/Mailfold/internal/config"
	"github.com/thekiharani/Mailfold/internal/gsvc"
)

type memTokenStore struct {
	tok *oauth2.Token
}

func (m *memTokenStore) Get(context.Context, string) (*oauth2.Token, error) {
	return m.tok, nil
}
func (m *memTokenStore) UpdateToken(_ context.Context, _ string, tok *oauth2.Token) error {
	m.tok = tok
	return nil
}

func TestZohoMailClientEndToEnd(t *testing.T) {
	refreshed := false
	sentAction := ""
	sentPath := ""
	var putModes []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/oauth/v2/token":
			refreshed = true
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "fresh_tok",
				"expires_in":   3600,
			})
		case r.URL.Path == "/api/accounts":
			if r.Header.Get("Authorization") != "Zoho-oauthtoken init_tok" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"accountId":      "44001122",
						"mailboxAddress": "joseph@noria.co.ke",
						"emailAddress": []map[string]any{
							{"mailId": "alias@noria.co.ke", "isPrimary": false, "isAlias": true},
							{"mailId": "joseph@noria.co.ke", "isPrimary": true, "isAlias": false},
						},
					},
					{
						"accountId": "44001133",
						"emailAddress": []map[string]any{
							{"mailId": "billing@noria.co.ke", "isPrimary": true, "isAlias": false},
						},
					},
				},
			})
		case r.URL.Path == "/api/accounts/44001122/folders":
			// First call with stale_tok triggers 401 refresh retry.
			if r.Header.Get("Authorization") == "Zoho-oauthtoken stale_tok" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"folderId": 1001, "folderName": "Inbox", "folderType": "Inbox", "path": "/Inbox", "unreadCount": 3, "messageCount": 42},
					{"folderId": "1098", "folderName": "Notification", "folderType": "Inbox", "path": "/Notification", "unreadCount": 2, "messageCount": 10},
					{"folderId": "1099", "folderName": "Inbox", "folderType": "Inbox", "parentFolderId": "1001", "path": "/Inbox/Inbox", "unreadCount": 0, "messageCount": 1},
					{"folderId": "1002", "folderName": "Sent", "folderType": "Sent", "path": "/Sent", "unreadCount": 0, "messageCount": 12},
					{"folderId": "1005", "folderName": "Trash", "folderType": "Trash", "path": "/Trash", "unreadCount": 0, "messageCount": 1},
					{"folderId": "9001", "folderName": "Billing", "folderType": "Custom", "path": "/Billing", "unreadCount": 1, "messageCount": 4},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/accounts/44001122/messages/view":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"messageId":    5001,
						"threadId":     5001,
						"fromAddress":  "alice@example.com",
						"sender":       "Alice",
						"toAddress":    "joseph@noria.co.ke",
						"subject":      "Invoice",
						"summary":      "Here&#39;s the invoice",
						"receivedTime": "1735000000000",
						"status":       "0",
						"flagid":       "important",
					},
					{
						"messageId":    5002,
						"threadId":     5002,
						"fromAddress":  "bob@example.com",
						"sender":       "Bob",
						"toAddress":    "&lt;joseph@noria.co.ke&gt;",
						"subject":      "Receipt &amp; Note",
						"summary":      "Thanks!",
						"receivedTime": "1735000001000",
						"status":       "1",
						"status2":      "0",
						"flagid":       "flag_not_set",
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/accounts/44001122/folders/1001/messages/5001/content":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"content":    "<p>Full HTML body</p>",
					"mailFormat": "html",
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/accounts/44001122/folders/1001/messages/5001/attachmentinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"attachments": []map[string]any{
						{"attachmentId": 77, "attachmentName": "inv.pdf", "attachmentSize": 2048},
					},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/accounts/44001122/messages/5001":
			sentPath = r.URL.Path
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			sentAction = body["action"]
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{"messageId": "5002", "threadId": "5001"},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/api/accounts/44001122/updatemessage":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if m, ok := body["mode"].(string); ok {
				putModes = append(putModes, m)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"status": map[string]any{"code": 200}})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	st := &memTokenStore{tok: &oauth2.Token{
		AccessToken:  "stale_tok",
		RefreshToken: "ref_tok",
		Expiry:       time.Now().Add(time.Hour),
	}}
	client := New(&config.ZohoConfig{
		ClientID:     "cid",
		ClientSecret: "csec",
		RedirectURI:  "http://localhost/cb",
		AccountsURL:  srv.URL,
		MailURL:      srv.URL,
	}, st)
	ctx := context.Background()

	accs, err := client.ListAccountsWithToken(ctx, "init_tok")
	if err != nil || len(accs) != 2 ||
		accs[0].AccountKey != "44001122" || accs[0].EmailAddress != "joseph@noria.co.ke" ||
		accs[1].AccountKey != "44001133" || accs[1].EmailAddress != "billing@noria.co.ke" {
		t.Fatalf("ListAccountsWithToken = %+v, %v", accs, err)
	}

	labels, fmap, err := client.ListFolders(ctx, "joseph@noria.co.ke", "44001122")
	if err != nil || !refreshed {
		t.Fatalf("ListFolders err=%v refreshed=%v", err, refreshed)
	}
	if fmap["INBOX"] != "1001" || fmap["SENT"] != "1002" || fmap["TRASH"] != "1005" || fmap["9001"] != "9001" || fmap["1098"] != "1098" || fmap["1099"] != "1099" {
		t.Errorf("unexpected folderMap: %+v", fmap)
	}
	if len(labels) != 6 || labels[0].ID != "INBOX" || labels[0].MessagesUnread != 3 {
		t.Errorf("unexpected labels: %+v", labels)
	}
	seenLabelIDs := make(map[string]bool, len(labels))
	for _, l := range labels {
		if seenLabelIDs[l.ID] {
			t.Errorf("duplicate label ID %q in %+v", l.ID, labels)
		}
		seenLabelIDs[l.ID] = true
		if (l.ID == "1098" || l.ID == "1099") && l.Type != "user" {
			t.Errorf("expected duplicate/subfolder %q to be user label, got %q", l.ID, l.Type)
		}
	}

	msgs, err := client.ListFolderMessages(ctx, "joseph@noria.co.ke", "44001122", "1001", "INBOX", 1, 20)
	if err != nil || len(msgs) != 2 {
		t.Fatalf("ListFolderMessages = %+v, %v", msgs, err)
	}
	m := msgs[0]
	if m.ID != "5001" || m.InternalDate != 1735000000000 || m.Snippet != "Here's the invoice" {
		t.Errorf("msg unexpected: %+v", m)
	}
	if !slices.Contains(m.LabelIDs, "UNREAD") || !slices.Contains(m.LabelIDs, "STARRED") || !slices.Contains(m.LabelIDs, "INBOX") {
		t.Errorf("msg labels unexpected: %v", m.LabelIDs)
	}
	m2 := msgs[1]
	if slices.Contains(m2.LabelIDs, "UNREAD") || slices.Contains(m2.LabelIDs, "STARRED") {
		t.Errorf("read message with status2=0 should not be UNREAD or STARRED: %v", m2.LabelIDs)
	}
	if m2.To != "<joseph@noria.co.ke>" || m2.Subject != "Receipt & Note" {
		t.Errorf("html entities not unescaped in msg2: %+v", m2)
	}

	full, err := client.GetMessage(ctx, "joseph@noria.co.ke", "44001122", "1001", "5001", &m)
	if err != nil || full.HTML != "<p>Full HTML body</p>" || len(full.Attachments) != 1 || full.Attachments[0].Filename != "inv.pdf" {
		t.Fatalf("GetMessage = %+v, %v", full, err)
	}

	id, tid, err := client.Send(ctx, "joseph@noria.co.ke", "44001122", gsvc.SendInput{
		From: "joseph@noria.co.ke", To: "alice@example.com", Subject: "Re: Invoice",
		HTML: "<p>Paid</p>", ThreadID: "5001", ReplyToMsgID: "5001", Action: "reply",
	})
	if err != nil || id != "5002" || tid != "5001" || sentAction != "reply" || sentPath != "/api/accounts/44001122/messages/5001" {
		t.Fatalf("Send = (%s, %s, %v) action=%q path=%q", id, tid, err, sentAction, sentPath)
	}

	if err := client.ModifyMessages(ctx, "joseph@noria.co.ke", "44001122", []string{"5001"}, []string{"STARRED"}, []string{"UNREAD"}, fmap); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(putModes, "markAsRead") || !slices.Contains(putModes, "setFlag") {
		t.Errorf("unexpected putModes: %v", putModes)
	}
}

func TestZohoArchiveRestoreUploadAndValidation(t *testing.T) {
	var modes []string
	var movedTo []string
	uploaded := false
	sentHasAtt := false

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/api/accounts/42/updatemessage":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if m, ok := body["mode"].(string); ok {
				modes = append(modes, m)
			}
			if d, ok := body["destfolderId"].(string); ok {
				movedTo = append(movedTo, d)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"status": map[string]any{"code": 200}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/accounts/42/messages/attachments":
			uploaded = true
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"storeName": "st1", "attachmentName": "a.txt", "attachmentPath": "/compose/a.txt"},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/accounts/42/messages":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if atts, ok := body["attachments"].([]any); ok && len(atts) == 1 {
				sentHasAtt = true
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{"messageId": "7001", "threadId": "7001"},
			})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	st := &memTokenStore{tok: &oauth2.Token{AccessToken: "tok", Expiry: time.Now().Add(time.Hour)}}
	client := New(&config.ZohoConfig{
		ClientID: "cid", ClientSecret: "csec", RedirectURI: "http://localhost/cb",
		AccountsURL: srv.URL, MailURL: srv.URL,
	}, st)
	ctx := context.Background()
	fmap := map[string]string{"INBOX": "1001", "TRASH": "1005"}

	if err := client.ModifyMessages(ctx, "u@noria.co.ke", "42", []string{"5001"}, nil, []string{"INBOX"}, fmap); err != nil {
		t.Fatal(err)
	}
	if err := client.ModifyMessages(ctx, "u@noria.co.ke", "42", []string{"5001"}, []string{"INBOX"}, []string{"TRASH"}, fmap); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(modes, "archiveMails") || !slices.Contains(movedTo, "1001") {
		t.Errorf("expected archiveMails and restore to 1001, got modes=%v movedTo=%v", modes, movedTo)
	}

	if _, _, err := client.Send(ctx, "u@noria.co.ke", "42", gsvc.SendInput{To: "not-an-email"}); err == nil {
		t.Error("expected invalid recipient error")
	}

	_, _, err := client.Send(ctx, "u@noria.co.ke", "42", gsvc.SendInput{
		From: "u@noria.co.ke", To: "bob@example.com", Subject: "Hi",
		HTML: "<div>Hi</div>",
		Attachments: []gsvc.SendAttachment{
			{Filename: "a.txt", MimeType: "text/plain", Data: base64.StdEncoding.EncodeToString([]byte("hi"))},
		},
	})
	if err != nil || !uploaded || !sentHasAtt {
		t.Fatalf("Send with attachment err=%v uploaded=%v sentHasAtt=%v", err, uploaded, sentHasAtt)
	}
}

func TestZohoAttachmentInfoArrayAndSingleAccount(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/accounts":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"accountId": "99",
					"emailAddress": []map[string]any{
						{"mailId": "solo@noria.co.ke", "isPrimary": false},
						{"mailId": "primary@noria.co.ke", "isPrimary": true},
					},
				},
			})
		case "/api/accounts/99/folders/10/messages/20/content":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"content":    "hello",
					"mailFormat": "plaintext",
				},
			})
		case "/api/accounts/99/folders/10/messages/20/attachmentinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"attachmentId": "88", "attachmentName": "doc.pdf", "attachmentSize": "1024"},
				},
			})
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	st := &memTokenStore{tok: &oauth2.Token{
		AccessToken: "tok",
		Expiry:      time.Now().Add(time.Hour),
	}}
	client := New(&config.ZohoConfig{
		ClientID:     "cid",
		ClientSecret: "csec",
		RedirectURI:  "http://localhost/cb",
		AccountsURL:  srv.URL,
		MailURL:      srv.URL,
	}, st)
	ctx := context.Background()

	accs, err := client.ListAccountsWithToken(ctx, "tok")
	if err != nil || len(accs) != 1 || accs[0].AccountKey != "99" || accs[0].EmailAddress != "primary@noria.co.ke" {
		t.Fatalf("ListAccountsWithToken single = %+v, %v", accs, err)
	}

	meta := gsvc.Message{ID: "20", ThreadID: "20"}
	full, err := client.GetMessage(ctx, "primary@noria.co.ke", "99", "10", "20", &meta)
	if err != nil || full.Text != "hello" || len(full.Attachments) != 1 || full.Attachments[0].ID != "88" || full.Attachments[0].Filename != "doc.pdf" || full.Attachments[0].Size != 1024 {
		t.Fatalf("GetMessage array attachments = %+v, %v", full, err)
	}
}
