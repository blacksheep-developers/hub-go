# The Black Sheep Hub API for Go

Work with one StepStone agent's CRM: contacts, tasks, deals, appointments, campaigns and lead lists.

[Documentation](https://theblacksheephub.com/developers/docs) · [Get a key](https://theblacksheephub.com/developers)

## Install

```bash
go get github.com/blacksheep-developers/hub-go
```

Needs Go 1.23 or newer.

## Use it

```go
import hub "github.com/blacksheep-developers/hub-go"

client := hub.NewClient(os.Getenv("HUB_API_KEY"))

for contact, err := range client.Contacts.All(ctx, &hub.ContactsListParams{Q: hub.Ptr("Garcia")}) {
    if err != nil {
        return err
    }
    fmt.Println(contact.ID, contact.FirstName)
}
```

A `bsk_test_` key works with made-up data. A `bsk_live_` key works with the agent's real CRM, once the agent and StepStone have approved your app. Keep keys on your server, never in a web page or a phone app.

## Add and change

```go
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
```

## Errors

```go
_, err := client.Contacts.Get(ctx, 404)
var refused *hub.Error
if errors.As(err, &refused) {
    fmt.Println(refused.Status, refused.Code, refused.Message, refused.RequestID)
}
```

Calls that are safe to repeat are tried up to two more times when the Hub is busy or cannot be reached.

## Buying leads

```go
key := "order-1042" // your own order number: send it again if you retry
order, err := client.Lists.Buy(ctx, 7, hub.BuyLeads{MaxLeads: 10}, hub.IdempotencyKey(key))
if err != nil {
    return err
}
fmt.Println(order.Bought, order.CostCents)
```

This spends the agent's money. The key makes sure one order is placed once, however many times you send it.

## Webhooks

```go
// body: the raw request body. signature: the Hub-Signature header.
event, err := hub.VerifyWebhook(body, signature, secret)
if err != nil {
    return err
}
fmt.Println(event.Type, event.Data.ID)
```

An error here means the notice did not come from the Hub: answer 400 and ignore it.

## Changing this library

It is made from the API's own description, so changes made here are overwritten. Tell us about a problem in Issues. MIT license.
