package provider

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// client talks to the LogicMonitor REST API v3 (https://<company>.<domain>/santaba/rest).
type client struct {
	baseURL   string
	bearer    string
	accessID  string
	accessKey string
	reason    string // LM_CHANGE_REASON: sent as ?reason= on DataSource updates, shown in its Local History
	http      *http.Client

	// per Terraform run (one provider process), keyed by the path below /setting/datasources/: "<id>" holds a
	// DataSource's datapoint ids, "<id>/graphs" and "<id>/ographs" its graphs by id. A write under a key drops it.
	mu    sync.Mutex
	cache map[string]any
	loads singleflight.Group
}

// cached returns the value under key, loading it if absent; concurrent callers share one load.
func (c *client) cached(key string, load func() (any, error)) (any, error) {
	c.mu.Lock()
	v, ok := c.cache[key]
	c.mu.Unlock()
	if ok {
		return v, nil
	}
	v, err, _ := c.loads.Do(key, func() (any, error) {
		v, err := load()
		if err == nil {
			c.store(key, v)
		}
		return v, err
	})
	return v, err
}

func (c *client) store(key string, v any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cache == nil {
		c.cache = map[string]any{}
	}
	c.cache[key] = v
}

// forget drops the cache entry a write to path changes.
func (c *client) forget(path string) {
	rest, ok := strings.CutPrefix(path, "/setting/datasources/")
	if !ok {
		return
	}
	rest, _, _ = strings.Cut(rest, "?")
	parts := strings.SplitN(rest, "/", 3)
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.cache, strings.Join(parts[:min(len(parts), 2)], "/"))
}

// apiError is a non-2xx response.
type apiError struct {
	Method, Path string
	Status       int
	Body         string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("LogicMonitor API %s %s failed with status %d: %s", e.Method, e.Path, e.Status, e.Body)
}

func isNotFound(err error) bool {
	var e *apiError
	return errors.As(err, &e) && e.Status == http.StatusNotFound
}

func newClient(company, domain, bearer, accessID, accessKey, version string) *client {
	return &client{
		baseURL:   "https://" + company + "." + domain + "/santaba/rest",
		bearer:    bearer,
		accessID:  accessID,
		accessKey: accessKey,
		reason:    os.Getenv("LM_CHANGE_REASON"),
		http: &http.Client{Transport: &retryTransport{
			next:       &debugTransport{next: http.DefaultTransport},
			userAgent:  "logicmonitor-terraform-provider/v" + version,
			maxRetries: 6,
			baseDelay:  time.Second,
			maxDelay:   60 * time.Second,
		}},
	}
}

// do sends body (nil for none) as JSON to path (relative to /santaba/rest, may carry a query string) and decodes
// the response into out (nil to discard it).
func (c *client) do(ctx context.Context, method, path string, body, out any) error {
	if method != http.MethodGet {
		defer c.forget(path)
	}
	var data []byte
	if body != nil {
		buf := new(bytes.Buffer)
		enc := json.NewEncoder(buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(body); err != nil {
			return err
		}
		data = buf.Bytes()
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	if data != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearer)
	} else {
		resource, _, _ := strings.Cut(path, "?")
		req.Header.Set("Authorization", signLMv1(c.accessID, c.accessKey, method, data, resource, time.Now()))
	}
	req.Header.Set("X-Version", "3")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &apiError{Method: method, Path: path, Status: resp.StatusCode, Body: string(respBody)}
	}
	if out == nil || len(respBody) == 0 {
		return nil
	}
	return json.Unmarshal(respBody, out)
}

// signLMv1 builds the LMv1 Authorization header: base64 of the hex HMAC-SHA256 of method + epoch (ms) + body +
// resource path (without /santaba/rest and the query string), keyed with the access key.
func signLMv1(accessID, accessKey, method string, body []byte, resource string, now time.Time) string {
	epoch := strconv.FormatInt(now.UnixMilli(), 10)
	h := hmac.New(sha256.New, []byte(accessKey))
	h.Write([]byte(method + epoch))
	h.Write(body)
	h.Write([]byte(resource))
	sig := base64.StdEncoding.EncodeToString([]byte(hex.EncodeToString(h.Sum(nil))))
	return fmt.Sprintf("LMv1 %s:%s:%s", accessID, sig, epoch)
}

// retryTransport sets the User-Agent and retries HTTP 429, honouring Retry-After, else exponential backoff with
// jitter.
type retryTransport struct {
	next                http.RoundTripper
	userAgent           string
	maxRetries          int
	baseDelay, maxDelay time.Duration
}

func (t *retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req.Header.Set("User-Agent", t.userAgent)
	for attempt := 0; ; attempt++ {
		if attempt > 0 && req.GetBody != nil {
			body, err := req.GetBody()
			if err != nil {
				return nil, err
			}
			req.Body = body
		}
		resp, err := t.next.RoundTrip(req)
		if err != nil || resp.StatusCode != http.StatusTooManyRequests || attempt >= t.maxRetries {
			return resp, err
		}
		delay := t.backoff(attempt, resp.Header.Get("Retry-After"))
		log.Printf("[WARN] %s %s returned HTTP 429; retrying in %s (attempt %d/%d)", req.Method, req.URL.Path, delay, attempt+1, t.maxRetries)
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		select {
		case <-time.After(delay):
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
	}
}

func (t *retryTransport) backoff(attempt int, retryAfter string) time.Duration {
	if retryAfter = strings.TrimSpace(retryAfter); retryAfter != "" {
		if secs, err := strconv.Atoi(retryAfter); err == nil && secs >= 0 {
			return min(time.Duration(secs)*time.Second, t.maxDelay)
		}
		if when, err := http.ParseTime(retryAfter); err == nil && time.Until(when) > 0 {
			return min(time.Until(when), t.maxDelay)
		}
	}
	d := min(t.baseDelay*time.Duration(1<<uint(attempt)), t.maxDelay)
	return min(d+time.Duration(rand.Int63n(int64(d)/2+1)), t.maxDelay)
}

// debugTransport logs each request at DEBUG (TF_LOG=DEBUG): method, URL, status and request body. Headers are never
// logged, so neither the bearer token nor the LMv1 signature end up in a log.
type debugTransport struct{ next http.RoundTripper }

func (t *debugTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	body := ""
	if req.GetBody != nil {
		if rc, err := req.GetBody(); err == nil {
			b, _ := io.ReadAll(io.LimitReader(rc, 64<<10))
			rc.Close()
			body = string(b)
		}
	}
	resp, err := t.next.RoundTrip(req)
	switch {
	case err != nil:
		log.Printf("[DEBUG] LogicMonitor API %s %s: %v", req.Method, req.URL, err)
	case body != "":
		log.Printf("[DEBUG] LogicMonitor API %s %s -> %d, request body: %s", req.Method, req.URL, resp.StatusCode, body)
	default:
		log.Printf("[DEBUG] LogicMonitor API %s %s -> %d", req.Method, req.URL, resp.StatusCode)
	}
	return resp, err
}
