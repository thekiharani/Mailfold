package gsvc

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

func TestBuildMIMEWithAttachmentsAndRandomBoundary(t *testing.T) {
	in := SendInput{
		From:    "me@example.com",
		To:      "you@example.com",
		Subject: "Report",
		Text:    "See attached",
		HTML:    `<div dir="ltr"><div>See attached</div></div>`,
		Attachments: []SendAttachment{
			{
				Filename: "hello.txt",
				MimeType: "text/plain",
				Data:     base64.StdEncoding.EncodeToString([]byte("hello world")),
			},
		},
	}

	raw1 := string(buildMIME(in))
	raw2 := string(buildMIME(in))

	if raw1 == raw2 {
		t.Error("expected random MIME boundaries across calls")
	}
	if !strings.Contains(raw1, "Content-Type: multipart/mixed;") {
		t.Errorf("missing multipart/mixed header:\n%s", raw1)
	}
	if !strings.Contains(raw1, "multipart/alternative;") {
		t.Errorf("missing nested multipart/alternative:\n%s", raw1)
	}
	if !strings.Contains(raw1, `filename=hello.txt`) && !strings.Contains(raw1, `filename="hello.txt"`) {
		t.Errorf("missing attachment filename:\n%s", raw1)
	}
	wantB64 := base64.StdEncoding.EncodeToString([]byte("hello world"))
	if !bytes.Contains([]byte(raw1), []byte(wantB64)) {
		t.Errorf("missing attachment base64 payload:\n%s", raw1)
	}
}
