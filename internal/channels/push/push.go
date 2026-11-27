// Package push delivers notifications to the devices registered for each recipient profile,
// through Firebase Cloud Messaging (Android and iOS alike).
package push

import (
	"context"
	"errors"
	"strconv"
	"sync"

	"github.com/gofreego/comms-proxy/internal/channels"
	"github.com/gofreego/comms-proxy/internal/models/dao"
	"github.com/gofreego/goutils/logger"
)

// Config is the Firebase project pushes go out through.
type Config struct {
	// Enabled turns push on. Off, devices are still registered but nothing is pushed.
	Enabled bool `yaml:"Enabled"`
	// ProjectID is the Firebase project; empty: the service account's.
	ProjectID string `yaml:"ProjectID"`
	// The service account key (JSON) that may send through it: inline, or a file's path.
	CredentialsJSON string `yaml:"CredentialsJSON"`
	CredentialsFile string `yaml:"CredentialsFile"`
	// AndroidChannel is the notification channel Android shows them in; the app creates it.
	AndroidChannel string `yaml:"AndroidChannel"`
	// MirrorInApp also pushes every in-app notification, to the profiles whose inbox got it.
	MirrorInApp bool `yaml:"MirrorInApp"`
}

// Store reads devices, and forgets ones Firebase says are gone.
type Store interface {
	ListPushDevices(ctx context.Context, app string, profileIDs []int64) ([]*dao.PushDevice, error)
	DeletePushTokens(ctx context.Context, app string, tokens []string) error
}

// Data keys the app reads off a push.
const (
	DataLink           = "link"
	DataCategory       = "category"
	DataNotificationID = "notificationId"
	DataProfileID      = "profileId"
)

// parallel is how many pushes go out at once.
const parallel = 16

type Channel struct {
	store  Store
	sender Sender
}

func New(store Store, sender Sender) *Channel {
	return &Channel{store: store, sender: sender}
}

// Send pushes to every device of each recipient with a profile id. A recipient counts as sent
// if any of their devices got it, skipped with no device, and failed otherwise.
func (c *Channel) Send(ctx context.Context, n *dao.Notification, recipients []dao.Recipient) channels.Result {
	return c.SendDelivered(ctx, n, recipients, nil)
}

// SendDelivered is Send, with each profile's inbox row id (if any) in its push, so opening it
// can mark it read.
func (c *Channel) SendDelivered(ctx context.Context, n *dao.Notification, recipients []dao.Recipient, inboxIDs map[int64]string) channels.Result {
	profiles := make([]int64, 0, len(recipients))
	seen := make(map[int64]bool, len(recipients))
	for _, r := range recipients {
		if r.ProfileID > 0 && !seen[r.ProfileID] {
			seen[r.ProfileID] = true
			profiles = append(profiles, r.ProfileID)
		}
	}
	skipped := len(recipients) - len(profiles)
	if len(profiles) == 0 {
		return channels.Result{Skipped: skipped}
	}

	devices, err := c.store.ListPushDevices(ctx, n.App, profiles)
	if err != nil {
		return channels.Result{Skipped: skipped, Failed: len(profiles), Err: err}
	}

	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		reached  = make(map[int64]bool, len(profiles))
		tried    = make(map[int64]bool, len(profiles))
		invalid  []string
		firstErr error
		slots    = make(chan struct{}, parallel)
	)
	for _, d := range devices {
		tried[d.ProfileID] = true
		wg.Add(1)
		slots <- struct{}{}
		go func(d *dao.PushDevice) {
			defer func() { <-slots; wg.Done() }()
			err := c.sender.Send(ctx, message(n, d, inboxIDs[d.ProfileID]))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				reached[d.ProfileID] = true
			case errors.Is(err, ErrInvalidToken):
				invalid = append(invalid, d.Token)
			case firstErr == nil:
				firstErr = err
			}
		}(d)
	}
	wg.Wait()

	if len(invalid) > 0 {
		if err := c.store.DeletePushTokens(ctx, n.App, invalid); err != nil {
			logger.Error(ctx, "push: forgetting %d invalid tokens: %v", len(invalid), err)
		}
	}

	result := channels.Result{Skipped: skipped}
	for _, p := range profiles {
		switch {
		case reached[p]:
			result.Sent++
		case !tried[p]:
			result.Skipped++
		default:
			result.Failed++
		}
	}
	if result.Failed > 0 {
		result.Err = firstErr
	}
	return result
}

func message(n *dao.Notification, d *dao.PushDevice, inboxID string) *Message {
	data := make(map[string]string, len(n.Data)+4)
	for k, v := range n.Data {
		data[k] = v
	}
	data[DataCategory] = n.Category
	data[DataProfileID] = strconv.FormatInt(d.ProfileID, 10)
	if n.Link != "" {
		data[DataLink] = n.Link
	}
	if inboxID != "" {
		data[DataNotificationID] = inboxID
	}
	return &Message{
		Token:    d.Token,
		Title:    n.Title,
		Body:     n.Body,
		ImageURL: n.ImageURL,
		Data:     data,
	}
}
