package hub_test

// The code shown in the README and at theblacksheephub.com/developers/docs. Tested with the rest.

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	hub "github.com/blacksheep-developers/hub-go"
)

func connect() *hub.Client {
	// sample: connect
	client := hub.NewClient(os.Getenv("HUB_API_KEY"))
	// sample end
	return client
}

func read(ctx context.Context, client *hub.Client) error {
	// sample: read
	for contact, err := range client.Contacts.All(ctx, &hub.ContactsListParams{Q: hub.Ptr("Garcia")}) {
		if err != nil {
			return err
		}
		fmt.Println(contact.ID, contact.FirstName)
	}
	// sample end
	return nil
}

func write(ctx context.Context, client *hub.Client) error {
	// sample: write
	contact, err := client.Contacts.Create(ctx, hub.ContactCreate{FirstName: "Ana", Email: hub.Ptr("ana@example.com")})
	if err != nil {
		return err
	}
	_, err = client.Tasks.Create(ctx, hub.TaskCreate{Title: "Call Ana", ContactID: &contact.ID, DueDate: hub.Ptr("2027-03-04")})
	if err != nil {
		return err
	}
	// Clear empties a value.
	_, err = client.Contacts.Update(ctx, contact.ID, hub.ContactUpdate{City: hub.Ptr("Waco"), Clear: []string{"phone"}})
	// sample end
	return err
}

func refusals(ctx context.Context, client *hub.Client) error {
	// sample: errors
	_, err := client.Contacts.Get(ctx, 404)
	var refused *hub.Error
	if errors.As(err, &refused) {
		fmt.Println(refused.Status, refused.Code, refused.Message, refused.RequestID)
	}
	// sample end
	return err
}

func buy(ctx context.Context, client *hub.Client) error {
	// sample: buy
	key := "order-1042" // your own order number: send it again if you retry
	order, err := client.Lists.Buy(ctx, 7, hub.BuyLeads{MaxLeads: 10}, hub.IdempotencyKey(key))
	if err != nil {
		return err
	}
	fmt.Println(order.Bought, order.CostCents)
	// sample end
	return nil
}

func webhook(body []byte, signature, secret string) error {
	// sample: webhook
	// body: the raw request body. signature: the Hub-Signature header.
	event, err := hub.VerifyWebhook(body, signature, secret)
	if err != nil {
		return err
	}
	fmt.Println(event.Type, event.Data.ID)
	// sample end
	return nil
}

func TestSamples(t *testing.T) {
	connect()
	ctx := context.Background()
	client := hub.NewClient("bsk_test_full", hub.WithBaseURL(os.Getenv("HUB_TEST_URL")))
	body := []byte(`{"id":"evt_1","type":"contact.created","occurred_at":"2027-03-04T15:30:00Z","data":{"id":7}}`)
	mac := hmac.New(sha256.New, []byte("whsec"))
	now := time.Now().Unix()
	_, _ = fmt.Fprintf(mac, "%d.%s", now, body)
	signature := fmt.Sprintf("t=%d,v1=%s", now, hex.EncodeToString(mac.Sum(nil)))
	for name, err := range map[string]error{
		"read": read(ctx, client), "write": write(ctx, client), "buy": buy(ctx, client),
		"webhook": webhook(body, signature, "whsec"), "examples": examples(ctx, client),
	} {
		if err != nil {
			t.Error(name, err)
		}
	}
	if refusals(ctx, client) == nil {
		t.Error("contact 404 was found")
	}
}
