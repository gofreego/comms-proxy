package push

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/gofreego/comms-proxy/internal/models/dao"
)

type fakeStore struct {
	devices []*dao.PushDevice
	deleted []string
}

func (f *fakeStore) ListPushDevices(_ context.Context, app string, profiles []int64) ([]*dao.PushDevice, error) {
	var out []*dao.PushDevice
	for _, d := range f.devices {
		for _, p := range profiles {
			if d.App == app && d.ProfileID == p {
				out = append(out, d)
			}
		}
	}
	return out, nil
}

func (f *fakeStore) DeletePushTokens(_ context.Context, _ string, tokens []string) error {
	f.deleted = append(f.deleted, tokens...)
	return nil
}

type fakeSender struct {
	mu   sync.Mutex
	sent []*Message
	errs map[string]error
}

func (f *fakeSender) Send(_ context.Context, m *Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.errs[m.Token]; err != nil {
		return err
	}
	f.sent = append(f.sent, m)
	return nil
}

func TestSendDelivered(t *testing.T) {
	store := &fakeStore{devices: []*dao.PushDevice{
		{App: "zshala", Token: "a1", ProfileID: 1},
		{App: "zshala", Token: "a2", ProfileID: 1}, // uninstalled
		{App: "zshala", Token: "b1", ProfileID: 2}, // Firebase down for it
		{App: "other", Token: "x", ProfileID: 3},
	}}
	sender := &fakeSender{errs: map[string]error{"a2": ErrInvalidToken, "b1": errors.New("503")}}
	c := New(store, sender)

	n := &dao.Notification{App: "zshala", Category: "homework", Title: "New homework", Link: "/institute?id=1"}
	r := c.SendDelivered(context.Background(), n,
		[]dao.Recipient{{ProfileID: 1}, {ProfileID: 2}, {ProfileID: 3}, {ProfileID: 1}, {Phone: "+91"}},
		map[int64]string{1: "inbox-1"})

	if r.Sent != 1 || r.Failed != 1 || r.Skipped != 3 || r.Err == nil {
		t.Fatalf("result = %+v; want sent 1 (profile 1), failed 1 (2), skipped 3 (3, repeat, no profile)", r)
	}
	if len(store.deleted) != 1 || store.deleted[0] != "a2" {
		t.Fatalf("deleted %v; want the uninstalled token", store.deleted)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("sent %d messages, want 1", len(sender.sent))
	}
	m := sender.sent[0]
	if m.Token != "a1" || m.Title != "New homework" || m.Data[DataLink] != "/institute?id=1" ||
		m.Data[DataNotificationID] != "inbox-1" || m.Data[DataProfileID] != "1" || m.Data[DataCategory] != "homework" {
		t.Fatalf("message = %+v", m)
	}
}
