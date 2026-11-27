package service

import (
	"context"
	"time"

	"github.com/gofreego/comms-proxy/api/commsproxy_v1"
	"github.com/gofreego/comms-proxy/internal/channels"
	"github.com/gofreego/comms-proxy/internal/models/dao"
	"github.com/gofreego/goutils/logger"
)

// Send delivers the notification on each requested channel in turn. Channels are independent:
// one that's unavailable or fails is reported in its result and the others still go out.
func (s *Service) Send(ctx context.Context, req *commsproxy_v1.SendRequest) (*commsproxy_v1.SendResponse, error) {
	if err := req.ValidateAll(); err != nil {
		return nil, err
	}

	n := &dao.Notification{
		App:       req.App,
		Category:  req.Category,
		Title:     req.Title,
		Body:      req.Body,
		Link:      req.Link,
		ImageURL:  req.ImageUrl,
		Data:      req.Data,
		DedupKey:  req.DedupKey,
		CreatedAt: time.Now().UnixMilli(),
	}
	recipients := make([]dao.Recipient, 0, len(req.Recipients))
	for _, r := range req.Recipients {
		recipients = append(recipients, dao.Recipient{ProfileID: r.ProfileId, Phone: r.Phone, Email: r.Email})
	}

	results := make([]*commsproxy_v1.ChannelResult, 0, len(req.Channels))
	done := make(map[commsproxy_v1.Channel]bool, len(req.Channels))
	for _, ch := range req.Channels {
		if done[ch] {
			continue
		}
		done[ch] = true

		channel, ok := s.channels[ch]
		if !ok {
			results = append(results, &commsproxy_v1.ChannelResult{
				Channel: ch,
				Skipped: int32(len(recipients)),
				Error:   "channel not available yet",
			})
			continue
		}
		r := channel.Send(ctx, n, recipients)
		if ch == commsproxy_v1.Channel_IN_APP {
			s.mirrorToPush(ctx, req, n, recipients, r.Delivered)
		}
		result := &commsproxy_v1.ChannelResult{
			Channel: ch,
			Sent:    int32(r.Sent),
			Skipped: int32(r.Skipped),
			Failed:  int32(r.Failed),
		}
		if r.Err != nil {
			logger.Error(ctx, "Send: %s channel error (app=%s category=%s): %v", ch, req.App, req.Category, r.Err)
			result.Error = "delivery failed"
		}
		results = append(results, result)
	}
	return &commsproxy_v1.SendResponse{Results: results, Message: "success"}, nil
}

// mirrorTimeout bounds a mirrored push's delivery, which outlives the request.
const mirrorTimeout = 2 * time.Minute

// mirrorToPush also pushes an in-app notification, when push is on and set to mirror and the
// send didn't ask for push itself: to just the profiles whose inbox newly got it, so a
// deduplicated repeat isn't pushed again. It goes out in the background; the caller doesn't
// wait on Firebase.
func (s *Service) mirrorToPush(ctx context.Context, req *commsproxy_v1.SendRequest, n *dao.Notification, recipients []dao.Recipient, delivered map[int64]string) {
	if s.push == nil || !s.cfg.Push.MirrorInApp || len(delivered) == 0 {
		return
	}
	for _, ch := range req.Channels {
		if ch == commsproxy_v1.Channel_PUSH {
			return
		}
	}
	to := make([]dao.Recipient, 0, len(delivered))
	for _, r := range recipients {
		if _, ok := delivered[r.ProfileID]; ok {
			to = append(to, r)
		}
	}
	bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), mirrorTimeout)
	go func() {
		defer cancel()
		logPush(bg, req, s.push.SendDelivered(bg, n, to, delivered))
	}()
}

func logPush(ctx context.Context, req *commsproxy_v1.SendRequest, r channels.Result) {
	if r.Err != nil {
		logger.Error(ctx, "push (app=%s category=%s): sent %d, skipped %d, failed %d: %v",
			req.App, req.Category, r.Sent, r.Skipped, r.Failed, r.Err)
	}
}
