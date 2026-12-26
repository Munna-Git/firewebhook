-- The retention job finds old events by creation time.
CREATE INDEX events_created_at_idx ON events (created_at);
