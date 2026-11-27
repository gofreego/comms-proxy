package service

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/gofreego/comms-proxy/api/commsproxy_v1"
	"github.com/gofreego/comms-proxy/internal/channels/push"
	"github.com/gofreego/comms-proxy/internal/models/dao"
)

type recordingSender struct {
	mu   sync.Mutex
	sent []*push.Message
	got  chan struct{}
}

func (r *recordingSender) Send(_ context.Context, m *push.Message) error {
	r.mu.Lock()
	r.sent = append(r.sent, m)
	r.mu.Unlock()
	r.got <- struct{}{}
	return nil
}

func (r *recordingSender) wait(t *testing.T, n int) []*push.Message {
	t.Helper()
	for i := 0; i < n; i++ {
		select {
		case <-r.got:
		case <-time.After(2 * time.Second):
			t.Fatalf("got %d pushes, want %d", i, n)
		}
	}
	// Nothing more comes.
	select {
	case <-r.got:
		t.Fatal("got an extra push")
	case <-time.After(50 * time.Millisecond):
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]*push.Message(nil), r.sent...)
}

// An in-app send is also pushed, to the profiles whose inbox newly got it: a deduplicated
// repeat isn't pushed again.
func TestInAppMirrorsToPush(t *testing.T) {
	repo := &fakeRepo{devices: []*dao.PushDevice{
		{App: "zshala", Token: "t1", ProfileID: 1},
		{App: "zshala", Token: "t2", ProfileID: 2},
	}}
	sender := &recordingSender{got: make(chan struct{}, 10)}
	s := newService(&Config{DefaultApp: "zshala", Push: push.Config{Enabled: true, MirrorInApp: true}}, repo, sender)

	if _, err := s.Send(context.Background(), sendReq(commsproxy_v1.Channel_IN_APP)); err != nil {
		t.Fatal(err)
	}
	sent := sender.wait(t, 2)
	for _, m := range sent {
		if m.Title != "New quiz" || m.Data[push.DataNotificationID] == "" {
			t.Fatalf("push = %+v; want the notification with its inbox id", m)
		}
	}

	// The same dedup key again: no new inbox rows, no pushes.
	if _, err := s.Send(context.Background(), sendReq(commsproxy_v1.Channel_IN_APP)); err != nil {
		t.Fatal(err)
	}
	sender.wait(t, 0)
}

func TestNoMirrorWhenOff(t *testing.T) {
	repo := &fakeRepo{devices: []*dao.PushDevice{{App: "zshala", Token: "t1", ProfileID: 1}}}
	sender := &recordingSender{got: make(chan struct{}, 10)}
	s := newService(&Config{DefaultApp: "zshala", Push: push.Config{Enabled: true}}, repo, sender)

	if _, err := s.Send(context.Background(), sendReq(commsproxy_v1.Channel_IN_APP)); err != nil {
		t.Fatal(err)
	}
	sender.wait(t, 0)
}
