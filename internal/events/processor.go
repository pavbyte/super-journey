package events

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/ingestra/ingestra/internal/ids"
	kafkaclient "github.com/ingestra/ingestra/internal/kafka"
	"github.com/ingestra/ingestra/internal/mapping"
	"github.com/ingestra/ingestra/internal/rules"
	"github.com/ingestra/ingestra/internal/sources"
	"github.com/ingestra/ingestra/internal/storage"
	"github.com/jackc/pgx/v5"
	"github.com/twmb/franz-go/pkg/kgo"
)

type Processor struct {
	DB    *storage.DB
	Kafka *kafkaclient.Client
	Log   *slog.Logger
}

// Run consumes raw topics using the provided consumer client.
func (p *Processor) Run(ctx context.Context, consumer *kafkaclient.Client) {
	consumer.Consume(ctx, p.Log, func(ctx context.Context, rec *kgo.Record) error {
		return p.handleRaw(ctx, consumer, rec)
	})
}

func (p *Processor) handleRaw(ctx context.Context, consumer *kafkaclient.Client, rec *kgo.Record) error {
	var env Envelope
	if err := json.Unmarshal(rec.Value, &env); err != nil {
		return p.toDLQ(ctx, rec, "invalid_envelope", err.Error())
	}
	if !consumer.Accepts(env.ProjectID) || !p.Kafka.Accepts(env.ProjectID) {
		return nil
	}
	draft, err := p.DB.EventSourceVersion(ctx, env.ProjectID, env.SourceID, env.ConfigVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return p.toDLQ(ctx, rec, "missing_config", err.Error())
	}
	if err != nil {
		return err
	}
	if draft.Mapping == nil {
		_, err = p.DB.Pool.Exec(ctx, `UPDATE event_index SET status='mapped' WHERE event_id=$1 AND project_id=$2`, env.EventID, env.ProjectID)
		return err
	}
	result, err := mapping.Apply(env.Payload, draft.Mapping)
	if err != nil {
		if _, updateErr := p.DB.Pool.Exec(ctx, `UPDATE event_index SET status='mapping_failed' WHERE event_id=$1 AND project_id=$2`, env.EventID, env.ProjectID); updateErr != nil {
			return updateErr
		}
		return p.toDLQ(ctx, rec, "mapping_error", err.Error())
	}
	for i, mapped := range result.Records {
		childID := ids.ChildID(env.EventID, env.ConfigVersion, i)
		entityKey, err := mapping.EntityKeyValue(mapped, draft.Mapping.EntityKey)
		if err != nil {
			p.Log.Warn("entity key", "err", err, "child", childID)
			continue
		}
		child := NormalizedChild{
			SchemaVersion: 1, ChildID: childID, ParentEventID: env.EventID,
			ProjectID: env.ProjectID, SourceID: env.SourceID, ConfigVersion: env.ConfigVersion,
			CorrelationID: env.CorrelationID, EntityKey: entityKey, Mapped: mapped, ReceivedAt: env.ReceivedAt,
		}
		// The evaluator may finish before Produce returns. Record pending
		// work first so it cannot overwrite an already evaluated child.
		ek := entityKey
		mappedJSON, _ := json.Marshal(mapped)
		if err := p.DB.InsertChild(ctx, nil, &storage.ChildRow{
			ChildID: childID, ParentEventID: env.EventID, ProjectID: env.ProjectID, SourceID: env.SourceID,
			EntityKey: &ek, Mapped: mappedJSON, Status: "mapped",
		}); err != nil {
			return err
		}
		val, _ := json.Marshal(child)
		if _, _, err := p.Kafka.Produce(ctx, TopicNormalized, []byte(env.ProjectID+"/"+env.SourceID+"/"+entityKey), val, map[string]string{
			"child_id": childID, "correlation_id": env.CorrelationID,
		}); err != nil {
			return err
		}
	}
	for _, e := range result.Errors {
		p.Log.Warn("mapping record error", "event", env.EventID, "index", e.Index, "field", e.Field, "msg", e.Message)
	}
	_, err = p.DB.Pool.Exec(ctx, `UPDATE event_index SET status='mapped' WHERE event_id=$1 AND project_id=$2`, env.EventID, env.ProjectID)
	return err
}

func (p *Processor) toDLQ(ctx context.Context, rec *kgo.Record, category, msg string) error {
	payload, _ := json.Marshal(map[string]any{
		"category": category, "message": msg, "topic": rec.Topic, "partition": rec.Partition, "offset": rec.Offset,
	})
	_, _, err := p.Kafka.Produce(ctx, TopicDLQ, rec.Key, payload, nil)
	return err
}

type Evaluator struct {
	Kafka *kafkaclient.Client
	DB    *storage.DB
	Log   *slog.Logger
}

func (e *Evaluator) Run(ctx context.Context, consumer *kafkaclient.Client) {
	if consumer.ProjectID != e.Kafka.ProjectID {
		e.Log.Error("mismatched evaluator Kafka projects")
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.publishActions(ctx)
	}()
	consumer.Consume(ctx, e.Log, func(ctx context.Context, rec *kgo.Record) error {
		return e.handleNormalized(ctx, consumer, rec)
	})
	cancel()
	<-done
}

// Drain independently of normalized traffic so a restart after the evaluation
// commit, or an unavailable broker, cannot lose a matched action.
func (e *Evaluator) publishActions(ctx context.Context) {
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	for ctx.Err() == nil {
		refs, err := e.DB.ReserveActions(ctx, e.Kafka.ProjectID)
		if err != nil {
			e.Log.Error("reserve actions", "err", err)
			refs = nil
		}
		for _, ref := range refs {
			if ctx.Err() != nil {
				return
			}
			cmd := ActionCommand{SchemaVersion: 1, ProjectID: ref.ProjectID, JobID: ref.JobID}
			value, _ := json.Marshal(cmd)
			if _, _, err := e.Kafka.Produce(ctx, TopicActions, []byte(ref.JobID), value, nil); err != nil {
				e.Log.Error("publish action", "job", ref.JobID, "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (e *Evaluator) handleNormalized(ctx context.Context, consumer *kafkaclient.Client, rec *kgo.Record) error {
	var child NormalizedChild
	if err := json.Unmarshal(rec.Value, &child); err != nil || !consumer.Accepts(child.ProjectID) {
		return nil
	}
	draft, err := e.DB.EventSourceVersion(ctx, child.ProjectID, child.SourceID, child.ConfigVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	processingID := ids.ProcessingID(child.ChildID, child.ConfigVersion)

	err = e.DB.WithProjectTx(ctx, child.ProjectID, func(tx pgx.Tx) error {
		inserted, err := e.DB.TryMarkProcessed(ctx, tx, processingID, child.ProjectID, child.SourceID, child.ChildID, child.ConfigVersion)
		if err != nil {
			return err
		}
		if !inserted {
			return nil // duplicate
		}
		state, err := e.DB.LockEntityState(ctx, tx, child.ProjectID, child.SourceID, 1, child.EntityKey)
		if err != nil {
			return err
		}
		firstSeen := !state.Exists
		old := state.Fields
		if old == nil {
			old = map[string]any{}
		}
		matches := rules.EvaluateTriggers(draft.Triggers, rules.EvalInput{
			Mapped: child.Mapped, OldFields: old, FirstSeen: firstSeen,
		})
		actionByID := map[string]sources.ActionConfig{}
		for _, a := range draft.Actions {
			actionByID[a.ID] = a
		}
		for i, m := range matches {
			if !m.Matched {
				continue
			}
			t := draft.Triggers[i]
			suppressed, err := e.DB.CheckCooldown(ctx, tx, child.ProjectID, child.SourceID, t.ID, child.EntityKey, t.CooldownSeconds)
			if err != nil {
				return err
			}
			if suppressed {
				continue
			}
			for _, aid := range t.ActionIDs {
				action, ok := actionByID[aid]
				if !ok {
					continue
				}
				maxAttempts := action.MaxAttempts
				if maxAttempts <= 0 {
					maxAttempts = 3
				}
				input, _ := json.Marshal(map[string]any{
					"action":  action,
					"event":   child.Mapped,
					"trigger": t.ID,
				})
				job := &storage.DeliveryJob{
					ProjectID: child.ProjectID, SourceID: child.SourceID, ProcessingID: processingID,
					BindingOrActionID: aid, Kind: "http_action", MaxAttempts: maxAttempts,
					ConfigVersion: child.ConfigVersion, Input: input, CorrelationID: child.CorrelationID,
					EventID: &child.ParentEventID, ChildID: &child.ChildID,
				}
				if err := e.DB.EnqueueJob(ctx, tx, job); err != nil {
					return err
				}
			}
			if err := e.DB.MarkTriggerFired(ctx, tx, child.ProjectID, child.SourceID, t.ID, child.EntityKey, t.CooldownSeconds); err != nil {
				return err
			}
		}
		if err := e.DB.UpsertEntityState(ctx, tx, child.ProjectID, child.SourceID, 1, child.EntityKey, child.Mapped); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE event_children SET status='evaluated' WHERE child_id=$1 AND project_id=$2`, child.ChildID, child.ProjectID)
		return err
	})
	// A stale platform record must not stall unrelated projects on the
	// shared consumer. Transient database failures still retry in order.
	if errors.Is(err, storage.ErrInactivePlatform) || errors.Is(err, storage.ErrMissingReference) {
		category := "inactive_platform"
		if errors.Is(err, storage.ErrMissingReference) {
			category = "missing_reference"
		}
		payload, _ := json.Marshal(map[string]any{
			"category": category, "project_id": child.ProjectID, "child_id": child.ChildID,
			"topic": rec.Topic, "partition": rec.Partition, "offset": rec.Offset,
		})
		_, _, err = e.Kafka.Produce(ctx, TopicDLQ, rec.Key, payload, nil)
	}
	return err
}
