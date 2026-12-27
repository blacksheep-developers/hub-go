package hub

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"
)

func testClient(key string, options ...Option) *Client {
	return NewClient(key, append([]Option{WithBaseURL(os.Getenv("HUB_TEST_URL"))}, options...)...)
}

func refused(t *testing.T, err error) *Error {
	t.Helper()
	var said *Error
	if !errors.As(err, &said) {
		t.Fatalf("not refused as it should be: %v", err)
	}
	return said
}

func TestEveryCall(t *testing.T) {
	every(t, testClient("bsk_test_full"))
	every(t, testClient("bsk_test_empty"))
}

func TestPages(t *testing.T) {
	var ids []int64
	for contact, err := range testClient("bsk_test_full").Contacts.All(context.Background(), &ContactsListParams{Limit: Ptr(int64(2))}) {
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, contact.ID)
	}
	if !slices.Equal(ids, []int64{1, 2, 3, 4, 5}) {
		t.Fatal(ids)
	}
}

func TestLeftOutAndEmptied(t *testing.T) {
	client := testClient("bsk_test_full")
	made, err := client.Contacts.Create(context.Background(), ContactCreate{FirstName: "Zoë"})
	if err != nil || made.Phone == nil {
		t.Fatal(made, err)
	}
	changed, err := client.Contacts.Update(context.Background(), 3, ContactUpdate{City: Ptr("Waco"), Clear: []string{"phone"}})
	if err != nil || changed.Phone != nil || *changed.City != "Waco" || changed.Email == nil {
		t.Fatal(changed, err)
	}
}

func TestRefusal(t *testing.T) {
	_, err := testClient("bsk_test_full").Contacts.Get(context.Background(), 404)
	said := refused(t, err)
	if said.Status != 404 || said.Code != "not_found" || said.Field != "contact_id" || said.RequestID != "req_mock" {
		t.Fatalf("%+v", said)
	}
	_, err = testClient("wrong").Contacts.Get(context.Background(), 7)
	if refused(t, err).Code != "unauthenticated" {
		t.Fatal(err)
	}
}

func TestTriesAgainOnlyWhenSafe(t *testing.T) {
	client := testClient("bsk_test_full")
	if _, err := client.Contacts.Get(context.Background(), 429); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Contacts.Create(context.Background(), ContactCreate{FirstName: "Flaky"}); err != nil {
		t.Fatal(err)
	}
	if err := client.Contacts.Delete(context.Background(), 502); refused(t, err).Message != "try 1" {
		t.Fatal(err)
	}
}

func TestCannotReachIt(t *testing.T) {
	client := NewClient("bsk_test_x", WithBaseURL("http://127.0.0.1:1"), WithMaxRetries(0))
	_, err := client.Contacts.Get(context.Background(), 7)
	if said := refused(t, err); said.Status != 0 || said.Code != "connection" {
		t.Fatalf("%+v", said)
	}
}

func TestWebhook(t *testing.T) {
	body := `{"id":"evt_1","type":"contact.created","occurred_at":"2027-03-04T15:30:00Z","data":{"id":7}}`
	sign := func(at time.Time) string {
		mac := hmac.New(sha256.New, []byte("whsec"))
		_, _ = fmt.Fprintf(mac, "%d.%s", at.Unix(), body)
		return fmt.Sprintf("t=%d,v1=%s", at.Unix(), hex.EncodeToString(mac.Sum(nil)))
	}
	event, err := VerifyWebhook([]byte(body), sign(time.Now()), "whsec")
	if err != nil || event.Data.ID != 7 {
		t.Fatal(event, err)
	}
	for _, bad := range [][2]string{{body + " ", sign(time.Now())}, {body, sign(time.Now().Add(-10 * time.Minute))}, {body, ""}} {
		_, err := VerifyWebhook([]byte(bad[0]), bad[1], "whsec")
		if refused(t, err).Code != "bad_signature" {
			t.Fatal(err)
		}
	}
}
