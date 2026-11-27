package push

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

const fcmScope = "https://www.googleapis.com/auth/firebase.messaging"

// ErrInvalidToken is a token Firebase won't deliver to again (the app was uninstalled, or the
// token replaced): it should be forgotten.
var ErrInvalidToken = errors.New("push token is no longer valid")

// Message is one push to one device.
type Message struct {
	Token    string
	Title    string
	Body     string
	ImageURL string
	// Data reaches the app with it (e.g. where tapping it goes). Values only, no nesting.
	Data map[string]string
}

// Sender delivers one push message.
type Sender interface {
	Send(ctx context.Context, m *Message) error
}

// FCM sends through Firebase Cloud Messaging's HTTP v1 API, as the Firebase project's
// service account.
type FCM struct {
	projectID string
	// AndroidChannel is the notification channel Android shows them in.
	androidChannel string
	client         *http.Client
	endpoint       string
}

// NewFCM reads the service account key (CredentialsJSON, else the file at CredentialsFile)
// and returns a sender for its project.
func NewFCM(ctx context.Context, cfg *Config) (*FCM, error) {
	key := []byte(cfg.CredentialsJSON)
	if len(key) == 0 && cfg.CredentialsFile != "" {
		var err error
		if key, err = os.ReadFile(cfg.CredentialsFile); err != nil {
			return nil, fmt.Errorf("failed to read the Firebase credentials file: %w", err)
		}
	}
	if len(key) == 0 {
		return nil, errors.New("no Firebase credentials: set CredentialsJSON or CredentialsFile")
	}
	creds, err := google.CredentialsFromJSONWithType(ctx, key, google.ServiceAccount, fcmScope)
	if err != nil {
		return nil, fmt.Errorf("failed to read the Firebase credentials: %w", err)
	}
	projectID := cfg.ProjectID
	if projectID == "" {
		projectID = creds.ProjectID
	}
	if projectID == "" {
		return nil, errors.New("no Firebase project id: set ProjectID")
	}
	return &FCM{
		projectID:      projectID,
		androidChannel: cfg.AndroidChannel,
		client: &http.Client{
			Timeout:   15 * time.Second,
			Transport: &oauth2.Transport{Source: creds.TokenSource},
		},
		endpoint: fmt.Sprintf("https://fcm.googleapis.com/v1/projects/%s/messages:send", projectID),
	}, nil
}

type fcmRequest struct {
	Message fcmMessage `json:"message"`
}

type fcmMessage struct {
	Token        string            `json:"token"`
	Notification fcmNotification   `json:"notification"`
	Data         map[string]string `json:"data,omitempty"`
	Android      fcmAndroid        `json:"android"`
	APNS         fcmAPNS           `json:"apns"`
}

type fcmNotification struct {
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
	Image string `json:"image,omitempty"`
}

type fcmAndroid struct {
	Priority     string                 `json:"priority"`
	Notification fcmAndroidNotification `json:"notification"`
}

type fcmAndroidNotification struct {
	ChannelID string `json:"channel_id,omitempty"`
}

type fcmAPNS struct {
	Payload fcmAPNSPayload `json:"payload"`
}

type fcmAPNSPayload struct {
	APS fcmAPS `json:"aps"`
}

type fcmAPS struct {
	Sound          string `json:"sound"`
	MutableContent int    `json:"mutable-content,omitempty"`
}

type fcmError struct {
	Error struct {
		Code    int    `json:"code"`
		Status  string `json:"status"`
		Message string `json:"message"`
		Details []struct {
			Type      string `json:"@type"`
			ErrorCode string `json:"errorCode"`
		} `json:"details"`
	} `json:"error"`
}

func (f *FCM) Send(ctx context.Context, m *Message) error {
	msg := fcmMessage{
		Token:        m.Token,
		Notification: fcmNotification{Title: m.Title, Body: m.Body, Image: m.ImageURL},
		Data:         m.Data,
		Android: fcmAndroid{
			Priority:     "high",
			Notification: fcmAndroidNotification{ChannelID: f.androidChannel},
		},
		APNS: fcmAPNS{Payload: fcmAPNSPayload{APS: fcmAPS{Sound: "default"}}},
	}
	if m.ImageURL != "" {
		// Lets iOS fetch the image to show with it.
		msg.APNS.Payload.APS.MutableContent = 1
	}
	body, err := json.Marshal(fcmRequest{Message: msg})
	if err != nil {
		return fmt.Errorf("failed to encode push message: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := f.client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to reach Firebase: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	var e fcmError
	_ = json.Unmarshal(raw, &e)
	for _, d := range e.Error.Details {
		if d.ErrorCode == "UNREGISTERED" {
			return ErrInvalidToken
		}
	}
	// A malformed token, as opposed to a malformed message.
	if resp.StatusCode == http.StatusNotFound ||
		(e.Error.Status == "INVALID_ARGUMENT" && bytes.Contains(raw, []byte("registration token"))) {
		return ErrInvalidToken
	}
	return fmt.Errorf("firebase: %d %s: %s", resp.StatusCode, e.Error.Status, e.Error.Message)
}
