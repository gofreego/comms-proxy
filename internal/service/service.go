package service

import (
	"context"

	"github.com/gofreego/comms-proxy/api/commsproxy_v1"
	"github.com/gofreego/comms-proxy/internal/channels"
	"github.com/gofreego/comms-proxy/internal/channels/inapp"
	"github.com/gofreego/comms-proxy/internal/channels/push"
	"github.com/gofreego/comms-proxy/internal/models/dao"
	"github.com/gofreego/goutils/logger"
)

type Config struct {
	// DefaultApp is the inbox an Inbox request reads when it names no app.
	DefaultApp string `yaml:"DefaultApp"`
	// Push is the Firebase project push notifications go out through.
	Push push.Config `yaml:"Push"`
}

type Repository interface {
	inapp.Store
	push.Store
	// UpsertPushDevice saves a device token for its profile, moving it if it was another's.
	UpsertPushDevice(ctx context.Context, d *dao.PushDevice) error
	// DeletePushDevice removes a token if it's the profile's.
	DeletePushDevice(ctx context.Context, app, token string, profileID int64) error
	// ListInAppNotifications returns a profile's notifications in an app, newest first.
	ListInAppNotifications(ctx context.Context, app string, profileID int64, unreadOnly bool, limit, offset int) ([]*dao.InAppNotification, error)
	CountUnreadInAppNotifications(ctx context.Context, app string, profileID int64) (int32, error)
	// MarkInAppNotificationRead marks one of the profile's notifications read and returns its
	// app, or found=false if the profile has no such notification.
	MarkInAppNotificationRead(ctx context.Context, id string, profileID, readAt int64) (app string, found bool, err error)
	MarkAllInAppNotificationsRead(ctx context.Context, app string, profileID, readAt int64) error
}

// Service implements both APIs: Notifier (internal sends) and Inbox (a user's in-app
// notifications).
type Service struct {
	commsproxy_v1.UnimplementedNotifierServer
	commsproxy_v1.UnimplementedInboxServer

	cfg  *Config
	repo Repository
	// channels are the mediums that can deliver today. A requested channel that's missing
	// here is reported as unavailable.
	channels map[commsproxy_v1.Channel]channels.Channel
	// push is the push channel when it's on (also in channels); nil when off.
	push *push.Channel
}

func NewService(ctx context.Context, cfg *Config, repo Repository) *Service {
	var sender push.Sender
	if cfg.Push.Enabled {
		fcm, err := push.NewFCM(ctx, &cfg.Push)
		if err != nil {
			// Everything else still works; pushes are reported as unavailable.
			logger.Error(ctx, "push notifications are off: %v", err)
		} else {
			sender = fcm
		}
	}
	return newService(cfg, repo, sender)
}

// newService builds the service around a push sender (nil: push off).
func newService(cfg *Config, repo Repository, sender push.Sender) *Service {
	s := &Service{
		cfg:  cfg,
		repo: repo,
		channels: map[commsproxy_v1.Channel]channels.Channel{
			commsproxy_v1.Channel_IN_APP: inapp.New(repo),
		},
	}
	if sender != nil {
		s.push = push.New(repo, sender)
		s.channels[commsproxy_v1.Channel_PUSH] = s.push
	}
	return s
}

func (s *Service) app(requested string) string {
	if requested != "" {
		return requested
	}
	return s.cfg.DefaultApp
}
