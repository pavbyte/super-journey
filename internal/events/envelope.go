package events

import (
	"encoding/json"
	"time"
)

type Envelope struct {
	SchemaVersion int             `json:"schema_version"`
	EventID       string          `json:"event_id"`
	ProjectID     string          `json:"project_id"`
	SourceID      string          `json:"source_id"`
	SourceType    string          `json:"source_type"`
	ConfigVersion int             `json:"config_version"`
	ReceivedAt    time.Time       `json:"received_at"`
	CorrelationID string          `json:"correlation_id"`
	OriginEventID *string         `json:"origin_event_id"`
	Metadata      map[string]any  `json:"metadata"`
	Payload       json.RawMessage `json:"payload"`
}

type NormalizedChild struct {
	SchemaVersion int            `json:"schema_version"`
	ChildID       string         `json:"child_id"`
	ParentEventID string         `json:"parent_event_id"`
	ProjectID     string         `json:"project_id"`
	SourceID      string         `json:"source_id"`
	ConfigVersion int            `json:"config_version"`
	CorrelationID string         `json:"correlation_id"`
	EntityKey     string         `json:"entity_key"`
	Mapped        map[string]any `json:"mapped"`
	ReceivedAt    time.Time      `json:"received_at"`
}

// ActionCommand references the immutable action input in tenant Postgres.
// No request bodies, headers or credential references are trusted from Kafka.
type ActionCommand struct {
	SchemaVersion int    `json:"schema_version"`
	ProjectID     string `json:"project_id"`
	JobID         string `json:"job_id"`
}

const (
	TopicActions    = "ingestra.actions.outbound"
	TopicRaw1d      = "ingestra.raw.1d"
	TopicRaw3d      = "ingestra.raw.3d"
	TopicRaw7d      = "ingestra.raw.7d"
	TopicRaw30d     = "ingestra.raw.30d"
	TopicNormalized = "ingestra.events.normalized"
	TopicDLQ        = "ingestra.events.dlq"
)

func RawTopicForTier(tier string) string {
	switch tier {
	case "1d":
		return TopicRaw1d
	case "3d":
		return TopicRaw3d
	case "30d":
		return TopicRaw30d
	default:
		return TopicRaw7d
	}
}
