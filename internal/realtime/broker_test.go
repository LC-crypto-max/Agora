package realtime

import (
	"encoding/json"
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

func TestBrokerOnlineUserPresenceDeduplicatesAndExcludesGuests(t *testing.T) {
	b := NewBroker(nil)
	b.SetDisconnectGracePeriod(0)
	if b.OnlineUserCount() != 0 {
		t.Fatalf("expected 0 online initially, got %d", b.OnlineUserCount())
	}

	// Guest or demo/bot connection should NOT increment real online count.
	_, unsubGuest := b.SubscribeWithUser(0, false, "lounge")
	_, unsubDemo := b.SubscribeWithUser(1, false, "lounge")
	if b.OnlineUserCount() != 0 {
		t.Fatalf("guests and demo accounts must not count as online humans, got %d", b.OnlineUserCount())
	}

	// Real user 10 opens two browser tabs -> counts as 1 person.
	_, unsubU1Tab1 := b.SubscribeWithUser(10, true, "lounge")
	_, unsubU1Tab2 := b.SubscribeWithUser(10, true, "lounge")
	if b.OnlineUserCount() != 1 {
		t.Fatalf("expected 1 deduplicated online user, got %d", b.OnlineUserCount())
	}

	// Second real user 20 connects -> counts as 2.
	_, unsubU2 := b.SubscribeWithUser(20, true, "lounge")
	if b.OnlineUserCount() != 2 {
		t.Fatalf("expected 2 online users, got %d", b.OnlineUserCount())
	}

	unsubU1Tab1()
	if b.OnlineUserCount() != 2 {
		t.Fatalf("closing 1 of 2 tabs should keep user online, got %d", b.OnlineUserCount())
	}
	unsubU1Tab2()
	if b.OnlineUserCount() != 1 {
		t.Fatalf("closing all tabs for user 10 should drop count to 1, got %d", b.OnlineUserCount())
	}
	unsubU2()
	unsubGuest()
	unsubDemo()
	if b.OnlineUserCount() != 0 {
		t.Fatalf("expected 0 online after everyone disconnects, got %d", b.OnlineUserCount())
	}
}

func TestBrokerPgNotificationSkipsSelfOriginEcho(t *testing.T) {
	b := NewBroker(nil)
	ch, unsub := b.Subscribe("lounge")
	defer unsub()

	// Self-originated echo from pg_notify must be ignored (already dispatched locally).
	selfRaw, err := json.Marshal(Message{
		Channel:  "lounge",
		Event:    "lounge_msg",
		OriginID: b.instanceID,
		Data:     map[string]any{"body": "echo"},
	})
	if err != nil {
		t.Fatal(err)
	}
	b.handlePgNotification(string(selfRaw))
	select {
	case got := <-ch:
		t.Fatalf("expected self-origin echo to be skipped, got %+v", got)
	case <-time.After(60 * time.Millisecond):
	}

	// Foreign-origin notification from another node must be dispatched.
	foreignRaw, err := json.Marshal(Message{
		Channel:  "lounge",
		Event:    "lounge_msg",
		OriginID: "remote-instance-01",
		Data:     map[string]any{"body": "from-peer"},
	})
	if err != nil {
		t.Fatal(err)
	}
	b.handlePgNotification(string(foreignRaw))
	select {
	case got := <-ch:
		if got.Event != "lounge_msg" || got.OriginID != "" {
			t.Fatalf("unexpected foreign message: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for foreign-origin message")
	}
}

func TestBrokerGracePeriodPreventsPageNavigationFlickerAndSupportsExplicitLogout(t *testing.T) {
	b := NewBroker(nil)
	b.SetDisconnectGracePeriod(120 * time.Millisecond)

	observerCh, unsubObs := b.Subscribe("lounge")
	defer unsubObs()

	// Two real users connect.
	_, unsubU1 := b.SubscribeWithProfile(OnlineUser{ID: 10, Username: "liyicheng", DisplayName: "liyicheng"}, true, "lounge")
	_, unsubU2 := b.SubscribeWithProfile(OnlineUser{ID: 20, Username: "Melongua", DisplayName: "Melongua"}, true, "lounge")
	defer unsubU2()
	if b.OnlineUserCount() != 2 {
		t.Fatalf("expected 2 online, got %d", b.OnlineUserCount())
	}
	// Drain initial join broadcasts.
	for len(observerCh) > 0 {
		<-observerCh
	}

	// Simulate User 1 clicking Home: old SSE disconnects, new SSE connects 30ms later.
	unsubU1()
	if b.OnlineUserCount() != 2 {
		t.Fatalf("disconnect grace period must prevent 2->1 flicker during navigation, got %d", b.OnlineUserCount())
	}
	time.Sleep(30 * time.Millisecond)
	_, unsubU1New := b.SubscribeWithProfile(OnlineUser{ID: 10, Username: "liyicheng", DisplayName: "liyicheng"}, true, "lounge")
	if b.OnlineUserCount() != 2 {
		t.Fatalf("expected steady count 2 after reconnect, got %d", b.OnlineUserCount())
	}
	// Wait past grace period to verify cancelled timer does NOT drop User 1!
	time.Sleep(150 * time.Millisecond)
	if b.OnlineUserCount() != 2 {
		t.Fatalf("stale timer should have been cancelled on reconnect, got %d", b.OnlineUserCount())
	}
	select {
	case msg := <-observerCh:
		t.Fatalf("expected zero presence flicker broadcasts during navigation, got %+v", msg)
	default:
	}

	// Now User 1 actually closes the tab and does NOT reconnect -> drops cleanly to 1 after grace period.
	unsubU1New()
	time.Sleep(180 * time.Millisecond)
	if b.OnlineUserCount() != 1 {
		t.Fatalf("expected count to drop to 1 after grace period expiry, got %d", b.OnlineUserCount())
	}

	// Explicit logout (MarkUserOffline) drops User 2 IMMEDIATELY without waiting for grace period.
	b.MarkUserOffline(20)
	if b.OnlineUserCount() != 0 {
		t.Fatalf("expected explicit logout to drop count to 0 immediately, got %d", b.OnlineUserCount())
	}

	// TouchUser pre-registers SSR viewer so initial render and subsequent SSE match with zero 0->1 jump.
	b.TouchUser(OnlineUser{ID: 10, Username: "liyicheng", DisplayName: "liyicheng"})
	if b.OnlineUserCount() != 1 {
		t.Fatalf("expected TouchUser to report 1 online immediately, got %d", b.OnlineUserCount())
	}
	time.Sleep(180 * time.Millisecond)
	if b.OnlineUserCount() != 0 {
		t.Fatalf("expected TouchUser without SSE follow-up to expire cleanly to 0, got %d", b.OnlineUserCount())
	}
}
