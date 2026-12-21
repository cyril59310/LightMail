package events

import "testing"

func closed(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

func TestHubDisconnect(t *testing.T) {
	h := NewHub()
	_, a1, cancelA := h.SubscribeSession(1, "a")
	_, b1, _ := h.SubscribeSession(1, "b")
	_, o1, _ := h.SubscribeSession(2, "a")
	defer cancelA()

	h.DisconnectSession(1, "b")
	if closed(a1) || !closed(b1) || closed(o1) {
		t.Fatal("DisconnectSession must end only the streams of that session and user")
	}
	h.DisconnectSession(1, "b") // idempotent

	_, a2, _ := h.SubscribeSession(1, "a")
	_, c1, _ := h.SubscribeSession(1, "c")
	h.Disconnect(1, "a")
	if closed(a1) || closed(a2) || !closed(c1) {
		t.Fatal("Disconnect must keep the streams of the kept session")
	}
	h.Disconnect(1, "")
	if !closed(a1) || !closed(a2) || closed(o1) {
		t.Fatal("Disconnect with no kept session must end every stream of the user only")
	}
}

func TestHubStreamLimit(t *testing.T) {
	h := NewHub()
	var dones []<-chan struct{}
	for range MaxStreamsPerUser {
		_, d, _ := h.SubscribeSession(1, "s")
		dones = append(dones, d)
	}
	ch, newest, cancel := h.SubscribeSession(1, "s")
	if !closed(dones[0]) || closed(dones[1]) || closed(newest) {
		t.Fatal("a stream beyond the limit must end the oldest one")
	}
	if n := h.Subscribers(); n != MaxStreamsPerUser {
		t.Fatalf("subscribers = %d, want %d", n, MaxStreamsPerUser)
	}
	h.Publish(1, Event{Type: TypeFolders})
	if ev := <-ch; ev.Type != TypeFolders {
		t.Fatal("event not delivered")
	}
	cancel()
	if n := h.Subscribers(); n != MaxStreamsPerUser-1 {
		t.Fatalf("after cancel: %d subscribers", n)
	}
}
