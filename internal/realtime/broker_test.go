package realtime

import (
	"testing"
	"time"
)

func TestBrokerSubscribePublishAndUnsubscribe(t *testing.T) {
	b := NewBroker(nil)
	ch, unsub := b.Subscribe("post:42", "user:7")
	if b.SubscriberCount("post:42") != 1 || b.SubscriberCount("user:7") != 1 {
		t.Fatalf("unexpected subscriber count")
	}

	b.Publish(Message{
		Channel: "post:42",
		Event:   "new_reply",
		Data:    map[string]any{"comment_id": 99},
	})

	select {
	case msg := <-ch:
		if msg.Event != "new_reply" || msg.Channel != "post:42" {
			t.Fatalf("unexpected message: %+v", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for realtime message")
	}

	unsub()
	if b.SubscriberCount("post:42") != 0 || b.SubscriberCount("user:7") != 0 {
		t.Fatalf("subscribers not cleaned up after unsubscribe")
	}
}
