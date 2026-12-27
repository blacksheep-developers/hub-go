package hub

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Version of this library.
const Version = "1.0.0"

// DefaultBaseURL is the live API.
const DefaultBaseURL = "https://theblacksheephub.com/api/developer/v1"

// Error is what the API said when it refused, or that it could not be reached (Status 0, Code
// "connection").
type Error struct {
	Status  int
	Code    string
	Message string
	// Field is the value that was refused, if one was.
	Field string
	// RequestID is what to send us with a question.
	RequestID string
	cause     error
}

func (e *Error) Error() string { return e.Message }

func (e *Error) Unwrap() error { return e.cause }

// Option changes how a client works.
type Option func(*transport)

// WithBaseURL points the client somewhere other than DefaultBaseURL.
func WithBaseURL(base string) Option {
	return func(t *transport) { t.base = strings.TrimRight(base, "/") }
}

// WithHTTPClient uses your own http.Client. It must not follow redirects.
func WithHTTPClient(c *http.Client) Option { return func(t *transport) { t.client = c } }

// WithMaxRetries sets the extra tries when that is safe. It is 2 unless you say.
func WithMaxRetries(n int) Option { return func(t *transport) { t.retries = n } }

// CallOption changes one call.
type CallOption func(*call)

// IdempotencyKey does the call once even if you send it twice. One is made for you otherwise.
func IdempotencyKey(key string) CallOption { return func(c *call) { c.key = key } }

// Ptr is a pointer to a value, for the optional ones.
func Ptr[T any](value T) *T { return &value }

type call struct {
	query url.Values
	body  any
	clear []string
	key   string
}

type transport struct {
	apiKey  string
	base    string
	client  *http.Client
	retries int
}

func newTransport(apiKey string, options []Option) *transport {
	t := &transport{apiKey: apiKey, base: DefaultBaseURL, retries: 2, client: &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
	for _, option := range options {
		option(t)
	}
	return t
}

func newKey() string {
	raw := make([]byte, 16)
	_, _ = rand.Read(raw)
	return hex.EncodeToString(raw)
}

func (c call) with(options []CallOption) call {
	c.key = newKey()
	for _, option := range options {
		option(&c)
	}
	return c
}

func (c call) encode() ([]byte, error) {
	if c.body == nil {
		return nil, nil
	}
	raw, err := json.Marshal(c.body)
	if err != nil || len(c.clear) == 0 {
		return raw, err
	}
	all := map[string]any{}
	if err := json.Unmarshal(raw, &all); err != nil {
		return nil, err
	}
	for _, name := range c.clear {
		all[name] = nil
	}
	return json.Marshal(all)
}

func (t *transport) send(ctx context.Context, method, path string, c call, out any) error {
	if t.apiKey == "" {
		return errors.New("hub: pass your API key to NewClient")
	}
	body, err := c.encode()
	if err != nil {
		return err
	}
	target := t.base + path
	if len(c.query) > 0 {
		target += "?" + c.query.Encode()
	}
	repeatable := method == http.MethodGet || method == http.MethodPatch || c.key != ""
	for tried := 0; ; tried++ {
		last := tried >= t.retries
		status, text, header, err := t.once(ctx, method, target, body, c.key)
		if err != nil {
			if last || !repeatable || ctx.Err() != nil {
				return &Error{Code: "connection", Message: "Could not reach the Black Sheep Hub.", cause: err}
			}
		} else if status >= 200 && status < 300 {
			if out == nil || len(text) == 0 {
				return nil
			}
			return json.Unmarshal(text, out)
		}
		wait, _ := strconv.Atoi(header.Get("Retry-After"))
		if err == nil {
			again := status == 429 || status == 503 || (repeatable && (status == 502 || status == 504))
			if !again || last || wait > 60 {
				return refusal(status, text, header)
			}
		}
		pause := time.Duration(wait) * time.Second
		if wait <= 0 {
			pause = 500 * time.Millisecond << tried
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pause):
		}
	}
}

func (t *transport) once(ctx context.Context, method, target string, body []byte, key string) (int, []byte, http.Header, error) {
	request, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return 0, nil, http.Header{}, err
	}
	request.Header.Set("Authorization", "Bearer "+t.apiKey)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "blacksheep-hub-go/"+Version)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		request.Header.Set("Idempotency-Key", key)
	}
	response, err := t.client.Do(request)
	if err != nil {
		return 0, nil, http.Header{}, err
	}
	defer func() { _ = response.Body.Close() }()
	text, err := io.ReadAll(response.Body)
	return response.StatusCode, text, response.Header, err
}

func refusal(status int, text []byte, header http.Header) error {
	var said struct {
		Error struct {
			Code      string `json:"code"`
			Message   string `json:"message"`
			Field     string `json:"field"`
			RequestID string `json:"request_id"`
		} `json:"error"`
	}
	_ = json.Unmarshal(text, &said) // not ours when it fails: a proxy's page
	e := &Error{Status: status, Code: said.Error.Code, Message: said.Error.Message,
		Field: said.Error.Field, RequestID: said.Error.RequestID}
	if e.Code == "" {
		e.Code = "server_error"
	}
	if e.Message == "" {
		e.Message = fmt.Sprintf("The Black Sheep Hub answered %d.", status)
	}
	if e.RequestID == "" {
		e.RequestID = header.Get("X-Request-Id")
	}
	return e
}

// pages gives every row of a paged list, asking for the next page only when it is needed.
func pages[T any](ctx context.Context, t *transport, path string, query url.Values) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		asked := url.Values{}
		for name, values := range query {
			asked[name] = values
		}
		for {
			var page struct {
				Data       []T     `json:"data"`
				NextCursor *string `json:"next_cursor"`
			}
			if err := t.send(ctx, http.MethodGet, path, call{query: asked}, &page); err != nil {
				var none T
				yield(none, err)
				return
			}
			for _, row := range page.Data {
				if !yield(row, nil) {
					return
				}
			}
			if page.NextCursor == nil || *page.NextCursor == "" {
				return
			}
			asked.Set("cursor", *page.NextCursor)
		}
	}
}

// WebhookEvent is one notice the Hub sent you.
type WebhookEvent struct {
	ID         string    `json:"id"`
	Type       string    `json:"type"`
	OccurredAt time.Time `json:"occurred_at"`
	Data       struct {
		ID int64 `json:"id"`
	} `json:"data"`
}

// VerifyWebhook checks that a webhook came from the Hub and reads it. payload is the raw request
// body, before any JSON parsing. Notices older than five minutes are refused.
func VerifyWebhook(payload []byte, signature, secret string) (*WebhookEvent, error) {
	return verifyWebhookAt(payload, signature, secret, time.Now())
}

func verifyWebhookAt(payload []byte, signature, secret string, now time.Time) (*WebhookEvent, error) {
	bad := func(why string) error { return &Error{Code: "bad_signature", Message: why} }
	var at, given string
	for _, part := range strings.Split(signature, ",") {
		name, value, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch name {
		case "t":
			at = value
		case "v1":
			given = value
		}
	}
	sent, err := strconv.ParseInt(at, 10, 64)
	want, hexErr := hex.DecodeString(given)
	if err != nil || hexErr != nil || len(want) == 0 {
		return nil, bad("The Hub-Signature header is missing or not readable.")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(at + "."))
	mac.Write(payload)
	if !hmac.Equal(mac.Sum(nil), want) {
		return nil, bad("The signature does not match.")
	}
	if age := now.Unix() - sent; age > 300 || age < -300 {
		return nil, bad("The webhook is too old.")
	}
	event := &WebhookEvent{}
	return event, json.Unmarshal(payload, event)
}
