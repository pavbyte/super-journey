-- +goose Up
ALTER TABLE poll_schedules DROP CONSTRAINT poll_schedules_interval_sec_check,
    ADD CONSTRAINT poll_schedules_interval_sec_check CHECK (interval_sec >= 1);

-- +goose Down
ALTER TABLE poll_schedules DROP CONSTRAINT poll_schedules_interval_sec_check,
    ADD CONSTRAINT poll_schedules_interval_sec_check CHECK (interval_sec >= 5);
