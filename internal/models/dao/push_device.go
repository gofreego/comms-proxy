package dao

// PushDevice is one device that gets push notifications, for the profile signed in on it.
type PushDevice struct {
	App       string
	Token     string // Firebase Cloud Messaging registration token
	ProfileID int64
	Platform  string // "android", "ios" or "web"
	CreatedAt int64  // unix millis
	UpdatedAt int64  // unix millis
}
