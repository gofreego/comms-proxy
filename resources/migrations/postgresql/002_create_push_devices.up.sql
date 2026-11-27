-- Devices that get push notifications: one row per device token, for the profile signed in on
-- it. Registering a token again (another profile on the same phone) moves the row.
CREATE TABLE push_devices (
    app VARCHAR(50) NOT NULL,
    token TEXT NOT NULL,
    profile_id BIGINT NOT NULL,
    platform VARCHAR(20) NOT NULL DEFAULT '',
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL,
    PRIMARY KEY (app, token)
);

-- A send looks up each recipient profile's devices.
CREATE INDEX idx_push_devices_profile ON push_devices (app, profile_id);
