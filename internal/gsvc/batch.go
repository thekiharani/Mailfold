package gsvc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/oauth2"
	gmail "google.golang.org/api/gmail/v1"
)

const (
	// Gmail executes sub-requests in a batch concurrently and enforces a strict
	// per-user concurrency limit (~15-20). Keeping chunks small and sequential
	// avoids HTTP 429 "Too many concurrent requests for user" errors.
	batchMaxItems   = 15
	batchMaxRetries = 3
	messageFields   = "id,threadId,snippet,labelIds,internalDate,payload/headers"
	labelFields     = "id,name,type,messagesTotal,messagesUnread,threadsUnread"
)

// batchEndpoint is overridable in tests.
var batchEndpoint = "https://gmail.googleapis.com/batch/gmail/v1"

type batchPartResult struct {
	status int
	body   []byte
}

// executeBatch posts a multipart/mixed batch of GET sub-requests and returns each
// sub-response aligned to the original paths slice.
func executeBatch(ctx context.Context, client *http.Client, paths []string) ([]batchPartResult, error) {
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			timer := time.NewTimer(250 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
		}

		results, retryable, err := executeBatchOnce(ctx, client, paths)
		if err == nil {
			return results, nil
		}
		lastErr = err
		if !retryable {
			return nil, err
		}
	}
	return nil, lastErr
}

func executeBatchOnce(ctx context.Context, client *http.Client, paths []string) ([]batchPartResult, bool, error) {
	const boundary = "batch_gmail_api_v1"
	var buf bytes.Buffer
	for i, p := range paths {
		fmt.Fprintf(&buf, "--%s\r\n", boundary)
		buf.WriteString("Content-Type: application/http\r\n")
		fmt.Fprintf(&buf, "Content-ID: <item-%d>\r\n\r\n", i)
		fmt.Fprintf(&buf, "GET %s HTTP/1.1\r\n\r\n", p)
	}
	fmt.Fprintf(&buf, "--%s--\r\n", boundary)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, batchEndpoint, &buf)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("Content-Type", "multipart/mixed; boundary="+boundary)

	resp, err := client.Do(req)
	if err != nil {
		return nil, ctx.Err() == nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, true, fmt.Errorf("gmail batch http %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, false, fmt.Errorf("gmail batch http %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	mediaType, params, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || !strings.HasPrefix(mediaType, "multipart/") || params["boundary"] == "" {
		return nil, false, fmt.Errorf("unexpected gmail batch content-type %q", resp.Header.Get("Content-Type"))
	}

	results := make([]batchPartResult, len(paths))
	mr := multipart.NewReader(resp.Body, params["boundary"])
	seq := 0
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, false, fmt.Errorf("read batch part: %w", err)
		}
		idx := parseBatchContentID(part.Header.Get("Content-ID"), seq, len(paths))
		seq++

		subResp, err := http.ReadResponse(bufio.NewReader(part), nil)
		if err != nil {
			return nil, false, fmt.Errorf("parse batch sub-response %d: %w", idx, err)
		}
		body, readErr := io.ReadAll(subResp.Body)
		_ = subResp.Body.Close()
		if readErr != nil {
			return nil, false, fmt.Errorf("read batch sub-response %d body: %w", idx, readErr)
		}
		if idx >= 0 && idx < len(results) {
			results[idx] = batchPartResult{status: subResp.StatusCode, body: body}
		}
	}
	return results, false, nil
}

func parseBatchContentID(contentID string, fallback, n int) int {
	id := strings.TrimSpace(contentID)
	id = strings.TrimPrefix(id, "<")
	id = strings.TrimSuffix(id, ">")
	id = strings.TrimPrefix(id, "response-")
	if rawIdx, ok := strings.CutPrefix(id, "item-"); ok {
		if idx, err := strconv.Atoi(rawIdx); err == nil && idx >= 0 && idx < n {
			return idx
		}
	}
	return fallback
}

func isRateLimitBody(status int, body []byte) bool {
	if status == http.StatusTooManyRequests || status >= 500 {
		return true
	}
	return status == http.StatusForbidden && bytes.Contains(body, []byte("rateLimit"))
}

func sleepBackoff(ctx context.Context, attempt int) error {
	delay := time.Duration(300*(1<<attempt)) * time.Millisecond
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func runBatches(ctx context.Context, ts oauth2.TokenSource, paths []string) ([]batchPartResult, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	client := httpClient(ts)
	out := make([]batchPartResult, len(paths))

	// First pass: execute in small sequential chunks to stay under Gmail's concurrency limit.
	for start := 0; start < len(paths); start += batchMaxItems {
		end := min(start+batchMaxItems, len(paths))
		res, err := executeBatch(ctx, client, paths[start:end])
		if err != nil {
			return nil, err
		}
		copy(out[start:end], res)
	}

	// Retry only sub-requests that hit rate limits (429/userRateLimitExceeded) or 5xx.
	for attempt := 0; attempt < batchMaxRetries; attempt++ {
		var retryIdx []int
		var retryPaths []string
		for i, r := range out {
			if r.status == 0 || isRateLimitBody(r.status, r.body) {
				retryIdx = append(retryIdx, i)
				retryPaths = append(retryPaths, paths[i])
			}
		}
		if len(retryIdx) == 0 {
			break
		}
		if err := sleepBackoff(ctx, attempt); err != nil {
			return nil, err
		}
		// Use smaller chunks when backing off after a rate limit.
		step := max(1, min(batchMaxItems/2, 8))
		for start := 0; start < len(retryPaths); start += step {
			end := min(start+step, len(retryPaths))
			res, err := executeBatch(ctx, client, retryPaths[start:end])
			if err != nil {
				return nil, err
			}
			for j, r := range res {
				out[retryIdx[start+j]] = r
			}
		}
	}

	return out, nil
}

// BatchGetMessages fetches message metadata for ids using the Gmail HTTP Batch API,
// preserving input order and skipping 404 (deleted) messages.
func BatchGetMessages(ctx context.Context, ts oauth2.TokenSource, ids []string) ([]Message, error) {
	if len(ids) == 0 {
		return []Message{}, nil
	}
	paths := make([]string, len(ids))
	for i, id := range ids {
		paths[i] = fmt.Sprintf(
			"/gmail/v1/users/me/messages/%s?format=metadata&metadataHeaders=From&metadataHeaders=To&metadataHeaders=Subject&metadataHeaders=Date&fields=%s",
			url.PathEscape(id),
			messageFields,
		)
	}

	results, err := runBatches(ctx, ts, paths)
	if err != nil {
		return nil, err
	}

	out := make([]Message, 0, len(ids))
	for i, r := range results {
		if r.status == http.StatusNotFound {
			continue
		}
		if r.status == 0 {
			return nil, fmt.Errorf("missing batch response for message %s", ids[i])
		}
		if r.status < 200 || r.status >= 300 {
			return nil, fmt.Errorf("batch message %s http %d: %s", ids[i], r.status, strings.TrimSpace(string(r.body)))
		}
		var gm gmail.Message
		// Standard encoding/json (v1) is required for gmail.Message's ",string" struct tags.
		if err := json.Unmarshal(r.body, &gm); err != nil {
			return nil, fmt.Errorf("decode message %s: %w", ids[i], err)
		}
		if gm.Id != ids[i] {
			return nil, fmt.Errorf("batch message %s returned unexpected ID %q", ids[i], gm.Id)
		}
		out = append(out, toMessage(&gm))
	}
	return out, nil
}

// BatchGetLabels fetches label counts for ids using the Gmail HTTP Batch API,
// preserving input order and skipping 404 labels.
func BatchGetLabels(ctx context.Context, ts oauth2.TokenSource, ids []string) ([]Label, error) {
	if len(ids) == 0 {
		return []Label{}, nil
	}
	paths := make([]string, len(ids))
	for i, id := range ids {
		paths[i] = fmt.Sprintf(
			"/gmail/v1/users/me/labels/%s?fields=%s",
			url.PathEscape(id),
			labelFields,
		)
	}

	results, err := runBatches(ctx, ts, paths)
	if err != nil {
		return nil, err
	}

	out := make([]Label, 0, len(ids))
	for i, r := range results {
		if r.status == http.StatusNotFound || r.status == 0 {
			continue
		}
		if r.status < 200 || r.status >= 300 {
			return nil, fmt.Errorf("batch label %s http %d: %s", ids[i], r.status, strings.TrimSpace(string(r.body)))
		}
		var gl gmail.Label
		if err := json.Unmarshal(r.body, &gl); err != nil {
			return nil, fmt.Errorf("decode label %s: %w", ids[i], err)
		}
		out = append(out, Label{
			ID:             gl.Id,
			Name:           gl.Name,
			Type:           gl.Type,
			MessagesTotal:  gl.MessagesTotal,
			MessagesUnread: gl.MessagesUnread,
			ThreadsUnread:  gl.ThreadsUnread,
		})
	}
	return out, nil
}
