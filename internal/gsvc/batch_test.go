package gsvc

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/oauth2"
)

func writeBatchSubResponse(b *bytes.Buffer, boundary, contentID string, status int, jsonBody string) {
	fmt.Fprintf(b, "--%s\r\n", boundary)
	b.WriteString("Content-Type: application/http\r\n")
	fmt.Fprintf(b, "Content-ID: <response-%s>\r\n\r\n", contentID)
	fmt.Fprintf(b, "HTTP/1.1 %d %s\r\nContent-Type: application/json\r\n\r\n%s\r\n", status, http.StatusText(status), jsonBody)
}

func TestBatchGetMessages(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		const b = "resp_boundary"
		var out bytes.Buffer
		// Return out-of-order and include a 404 to verify ordering + skipping.
		writeBatchSubResponse(&out, b, "item-2", http.StatusOK,
			`{"id":"m2","threadId":"t2","snippet":"world","labelIds":["INBOX"],"internalDate":"1735000002000","payload":{"headers":[{"name":"From","value":"bob@example.com"},{"name":"Subject","value":"Second"}]}}`)
		writeBatchSubResponse(&out, b, "item-1", http.StatusNotFound,
			`{"error":{"code":404,"message":"not found"}}`)
		writeBatchSubResponse(&out, b, "item-0", http.StatusOK,
			`{"id":"m0","threadId":"t0","snippet":"hello","labelIds":["INBOX","UNREAD"],"internalDate":"1735000000000","payload":{"headers":[{"name":"From","value":"alice@example.com"},{"name":"To","value":"me@example.com"},{"name":"Subject","value":"First"},{"name":"Date","value":"Mon, 1 Jan 2025"}]}}`)
		fmt.Fprintf(&out, "--%s--\r\n", b)
		w.Header().Set("Content-Type", "multipart/mixed; boundary="+b)
		_, _ = w.Write(out.Bytes())
	}))
	defer srv.Close()

	prev := batchEndpoint
	batchEndpoint = srv.URL
	defer func() { batchEndpoint = prev }()

	ts := oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "test"})
	msgs, err := BatchGetMessages(context.Background(), ts, []string{"m0", "m1", "m2"})
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 {
		t.Fatalf("got %d msgs, want 2: %+v", len(msgs), msgs)
	}
	if msgs[0].ID != "m0" || msgs[0].InternalDate != 1735000000000 || msgs[0].From != "alice@example.com" || msgs[0].Subject != "First" {
		t.Errorf("msgs[0] unexpected: %+v", msgs[0])
	}
	if msgs[1].ID != "m2" || msgs[1].InternalDate != 1735000002000 || msgs[1].Subject != "Second" {
		t.Errorf("msgs[1] unexpected: %+v", msgs[1])
	}
}

func TestBatchGetMessagesRejectsIncompleteResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const boundary = "partial"
		var out bytes.Buffer
		writeBatchSubResponse(&out, boundary, "item-0", http.StatusOK, `{"id":"m0"}`)
		fmt.Fprintf(&out, "--%s--\r\n", boundary)
		w.Header().Set("Content-Type", "multipart/mixed; boundary="+boundary)
		_, _ = w.Write(out.Bytes())
	}))
	defer srv.Close()
	prev := batchEndpoint
	batchEndpoint = srv.URL
	defer func() { batchEndpoint = prev }()
	ts := oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "test"})
	if _, err := BatchGetMessages(t.Context(), ts, []string{"m0", "m1"}); err == nil {
		t.Fatal("missing response was treated as a deleted message")
	}
}

func TestBatchGetLabels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const b = "lbl_boundary"
		var out bytes.Buffer
		writeBatchSubResponse(&out, b, "item-0", http.StatusOK,
			`{"id":"INBOX","name":"INBOX","type":"system","messagesTotal":120,"messagesUnread":7,"threadsUnread":5}`)
		writeBatchSubResponse(&out, b, "item-1", http.StatusOK,
			`{"id":"Label_1","name":"Work","type":"user","messagesTotal":10,"messagesUnread":2,"threadsUnread":2}`)
		fmt.Fprintf(&out, "--%s--\r\n", b)
		w.Header().Set("Content-Type", "multipart/mixed; boundary="+b)
		_, _ = w.Write(out.Bytes())
	}))
	defer srv.Close()

	prev := batchEndpoint
	batchEndpoint = srv.URL
	defer func() { batchEndpoint = prev }()

	ts := oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "test"})
	labels, err := BatchGetLabels(context.Background(), ts, []string{"INBOX", "Label_1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(labels) != 2 {
		t.Fatalf("got %d labels, want 2", len(labels))
	}
	if labels[0].ID != "INBOX" || labels[0].MessagesTotal != 120 || labels[0].MessagesUnread != 7 {
		t.Errorf("labels[0] unexpected: %+v", labels[0])
	}
	if labels[1].ID != "Label_1" || labels[1].Name != "Work" || labels[1].MessagesUnread != 2 {
		t.Errorf("labels[1] unexpected: %+v", labels[1])
	}
}

func TestBatchRetriesSubRequest429(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		const b = "retry_boundary"
		var out bytes.Buffer
		if calls == 1 {
			writeBatchSubResponse(&out, b, "item-0", http.StatusOK,
				`{"id":"m0","threadId":"t0","labelIds":["INBOX"],"internalDate":"1735000000000"}`)
			writeBatchSubResponse(&out, b, "item-1", http.StatusTooManyRequests,
				`{"error":{"code":429,"message":"Too many concurrent requests for user."}}`)
		} else {
			writeBatchSubResponse(&out, b, "item-0", http.StatusOK,
				`{"id":"m1","threadId":"t1","labelIds":["INBOX"],"internalDate":"1735000001000"}`)
		}
		fmt.Fprintf(&out, "--%s--\r\n", b)
		w.Header().Set("Content-Type", "multipart/mixed; boundary="+b)
		_, _ = w.Write(out.Bytes())
	}))
	defer srv.Close()

	prev := batchEndpoint
	batchEndpoint = srv.URL
	defer func() { batchEndpoint = prev }()

	ts := oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "test"})
	msgs, err := BatchGetMessages(context.Background(), ts, []string{"m0", "m1"})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Errorf("calls = %d, want 2", calls)
	}
	if len(msgs) != 2 || msgs[0].ID != "m0" || msgs[1].ID != "m1" {
		t.Fatalf("unexpected msgs: %+v", msgs)
	}
}
