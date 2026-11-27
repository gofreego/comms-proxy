package service

import (
	"context"
	"strings"
	"time"

	"github.com/gofreego/comms-proxy/api/commsproxy_v1"
	"github.com/gofreego/comms-proxy/internal/models/dao"
	"github.com/gofreego/goutils/customerrors"
	"github.com/gofreego/goutils/logger"
)

// RegisterDevice saves the caller's device token, so pushes for their profile reach it. The
// same token (the same phone) registered by another profile moves to that one: a device gets
// the pushes of the profile signed in on it.
func (s *Service) RegisterDevice(ctx context.Context, req *commsproxy_v1.RegisterDeviceRequest) (*commsproxy_v1.DeviceResponse, error) {
	if err := req.ValidateAll(); err != nil {
		return nil, err
	}
	profileID, err := getProfileID(ctx)
	if err != nil {
		return nil, err
	}
	platform := ""
	if req.Platform != commsproxy_v1.DevicePlatform_DEVICE_PLATFORM_UNSPECIFIED {
		platform = strings.ToLower(req.Platform.String())
	}
	if err := s.repo.UpsertPushDevice(ctx, &dao.PushDevice{
		App:       s.app(req.App),
		Token:     req.Token,
		ProfileID: profileID,
		Platform:  platform,
		UpdatedAt: time.Now().UnixMilli(),
	}); err != nil {
		logger.Error(ctx, "RegisterDevice: %v", err)
		return nil, customerrors.ERROR_INTERNAL_SERVER_ERROR
	}
	return &commsproxy_v1.DeviceResponse{Message: "success"}, nil
}

// UnregisterDevice stops pushes to the caller's device, e.g. on sign-out.
func (s *Service) UnregisterDevice(ctx context.Context, req *commsproxy_v1.UnregisterDeviceRequest) (*commsproxy_v1.DeviceResponse, error) {
	if err := req.ValidateAll(); err != nil {
		return nil, err
	}
	profileID, err := getProfileID(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.repo.DeletePushDevice(ctx, s.app(req.App), req.Token, profileID); err != nil {
		logger.Error(ctx, "UnregisterDevice: %v", err)
		return nil, customerrors.ERROR_INTERNAL_SERVER_ERROR
	}
	return &commsproxy_v1.DeviceResponse{Message: "success"}, nil
}
