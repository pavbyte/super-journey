package events

import (
	"context"
	"encoding/json"
	"time"

	"github.com/ingestra/ingestra/internal/kafka"
	"github.com/ingestra/ingestra/internal/storage"
)

// PublishRaw records the pinned config before the broker can deliver it.
// Only update broker metadata on success: mapping may already have finished.
func PublishRaw(ctx context.Context, db *storage.DB, client *kafka.Client, env Envelope, tier string) error {
	value, err := json.Marshal(env)
	if err != nil {
		return err
	}
	meta, _ := json.Marshal(env.Metadata)
	topic := RawTopicForTier(tier)
	physical := client.Topic(topic)
	if err := db.AdmitEvent(ctx, &storage.EventRow{
		EventID: env.EventID, ProjectID: env.ProjectID, SourceID: env.SourceID, SourceType: env.SourceType,
		ConfigVersion: env.ConfigVersion, ReceivedAt: env.ReceivedAt, CorrelationID: env.CorrelationID,
		Status: "accepted", KafkaTopic: &physical, Metadata: meta,
	}); err != nil {
		return err
	}
	part, off, err := client.Produce(ctx, topic, []byte(env.SourceID), value, map[string]string{
		"event_id": env.EventID, "correlation_id": env.CorrelationID,
	})
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err != nil {
		_, _ = db.Pool.Exec(finish, `UPDATE event_index SET status='broker_failed'
			WHERE event_id=$1 AND project_id=$2 AND status='accepted'`, env.EventID, env.ProjectID)
		return err
	}
	_, _ = db.Pool.Exec(finish, `UPDATE event_index SET kafka_partition=$3,kafka_offset=$4
		WHERE event_id=$1 AND project_id=$2`, env.EventID, env.ProjectID, part, off)
	return nil
}
