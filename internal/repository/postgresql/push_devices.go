package postgresql

import (
	"context"
	"fmt"

	"github.com/gofreego/comms-proxy/internal/models/dao"
	"github.com/lib/pq"
)

// UpsertPushDevice saves a device's token for its profile. A token already saved (the same
// device, maybe another profile now) moves to this profile.
func (r *Repository) UpsertPushDevice(ctx context.Context, d *dao.PushDevice) error {
	_, err := r.conn.ExecContext(ctx, `
		INSERT INTO push_devices (app, token, profile_id, platform, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $5)
		ON CONFLICT (app, token) DO UPDATE
		SET profile_id = EXCLUDED.profile_id, platform = EXCLUDED.platform, updated_at = EXCLUDED.updated_at`,
		d.App, d.Token, d.ProfileID, d.Platform, d.UpdatedAt)
	if err != nil {
		return fmt.Errorf("failed to save push device: %w", err)
	}
	return nil
}

// DeletePushDevice removes a token if it's the profile's; otherwise does nothing.
func (r *Repository) DeletePushDevice(ctx context.Context, app, token string, profileID int64) error {
	if _, err := r.conn.ExecContext(ctx,
		`DELETE FROM push_devices WHERE app = $1 AND token = $2 AND profile_id = $3`, app, token, profileID); err != nil {
		return fmt.Errorf("failed to delete push device: %w", err)
	}
	return nil
}

// ListPushDevices returns the devices of the given profiles in an app.
func (r *Repository) ListPushDevices(ctx context.Context, app string, profileIDs []int64) ([]*dao.PushDevice, error) {
	if len(profileIDs) == 0 {
		return nil, nil
	}
	rows, err := r.conn.QueryContext(ctx, `
		SELECT app, token, profile_id, platform, created_at, updated_at
		FROM push_devices WHERE app = $1 AND profile_id = ANY($2::bigint[])`, app, pq.Array(profileIDs))
	if err != nil {
		return nil, fmt.Errorf("failed to list push devices: %w", err)
	}
	defer rows.Close()

	var out []*dao.PushDevice
	for rows.Next() {
		var d dao.PushDevice
		if err := rows.Scan(&d.App, &d.Token, &d.ProfileID, &d.Platform, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, fmt.Errorf("failed to decode push device: %w", err)
		}
		out = append(out, &d)
	}
	return out, rows.Err()
}

// DeletePushTokens removes tokens Firebase says are no longer valid (the app was uninstalled,
// or the token replaced).
func (r *Repository) DeletePushTokens(ctx context.Context, app string, tokens []string) error {
	if len(tokens) == 0 {
		return nil
	}
	if _, err := r.conn.ExecContext(ctx,
		`DELETE FROM push_devices WHERE app = $1 AND token = ANY($2::text[])`, app, pq.Array(tokens)); err != nil {
		return fmt.Errorf("failed to delete push tokens: %w", err)
	}
	return nil
}
