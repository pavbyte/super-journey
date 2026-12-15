package kafka

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
)

type Client struct {
	Client    *kgo.Client
	Brokers   []string
	Prefix    string
	ProjectID string
	Opts      []kgo.Opt
}

func New(brokers []string, opts ...kgo.Opt) (*Client, error) {
	base := []kgo.Opt{
		kgo.SeedBrokers(brokers...),
		kgo.RequiredAcks(kgo.AllISRAcks()),
		kgo.ProducerBatchCompression(kgo.SnappyCompression()),
		kgo.RecordPartitioner(kgo.StickyKeyPartitioner(nil)),
	}
	base = append(base, opts...)
	cl, err := kgo.NewClient(base...)
	if err != nil {
		return nil, err
	}
	return &Client{Client: cl, Brokers: brokers, Opts: append([]kgo.Opt(nil), opts...)}, nil
}

func (c *Client) Topic(logical string) string {
	if suffix, ok := strings.CutPrefix(logical, "ingestra."); ok && c.Prefix != "" {
		return c.Prefix + suffix
	}
	return logical
}

func (c *Client) Accepts(projectID string) bool {
	return projectID != "" && (c.ProjectID == "" || c.ProjectID == projectID)
}

func (c *Client) Close() { c.Client.Close() }

func (c *Client) Ping(ctx context.Context) error {
	return c.Client.Ping(ctx)
}

func (c *Client) EnsureTopics(ctx context.Context) error {
	admin := kadm.NewClient(c.Client)
	names := []string{
		"ingestra.raw.1d",
		"ingestra.raw.3d",
		"ingestra.raw.7d",
		"ingestra.raw.30d",
		"ingestra.events.normalized",
		"ingestra.events.dlq",
		"ingestra.actions.outbound",
	}
	existing, err := admin.ListTopics(ctx)
	if err != nil {
		return err
	}
	var toCreate []string
	for _, name := range names {
		name = c.Topic(name)
		if !existing.Has(name) {
			toCreate = append(toCreate, name)
		}
	}
	if len(toCreate) == 0 {
		return nil
	}
	resp, err := admin.CreateTopics(ctx, 1, 1, nil, toCreate...)
	if err != nil {
		return err
	}
	for _, r := range resp.Sorted() {
		if r.Err != nil && !errors.Is(r.Err, kerr.TopicAlreadyExists) {
			return fmt.Errorf("create topic %s: %w", r.Topic, r.Err)
		}
	}
	return nil
}

func (c *Client) Produce(ctx context.Context, topic string, key, value []byte, headers map[string]string) (partition int32, offset int64, err error) {
	rec := &kgo.Record{Topic: c.Topic(topic), Key: key, Value: value}
	for k, v := range headers {
		rec.Headers = append(rec.Headers, kgo.RecordHeader{Key: k, Value: []byte(v)})
	}
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	results := c.Client.ProduceSync(pctx, rec)
	r := results[0]
	if r.Err != nil {
		return 0, 0, fmt.Errorf("kafka produce: %w", r.Err)
	}
	return r.Record.Partition, r.Record.Offset, nil
}

func NewConsumer(brokers []string, group string, topics []string) (*Client, error) {
	return (&Client{Brokers: brokers}).Consumer(group, topics)
}

func (c *Client) Consumer(group string, topics []string) (*Client, error) {
	names := make([]string, len(topics))
	for i, topic := range topics {
		names[i] = c.Topic(topic)
	}
	if c.ProjectID != "" || (c.Prefix != "" && c.Prefix != "ingestra.") {
		group += "." + c.Topic("ingestra.") + c.ProjectID
	}
	opts := append([]kgo.Opt(nil), c.Opts...)
	consumer, err := New(c.Brokers, append(opts,
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(names...),
		kgo.DisableAutoCommit(),
		kgo.FetchMaxWait(500*time.Millisecond),
	)...)
	if err != nil {
		return nil, err
	}
	consumer.Prefix, consumer.ProjectID, consumer.Opts = c.Prefix, c.ProjectID, c.Opts
	return consumer, nil
}

// Consume retries in order: committing a later offset would skip a failed record.
// Handlers must tolerate replay, including after a failed commit.
func (c *Client) Consume(ctx context.Context, log *slog.Logger, handle func(context.Context, *kgo.Record) error) {
	for ctx.Err() == nil {
		fetches := c.Client.PollFetches(ctx)
		if fetches.IsClientClosed() {
			return
		}
		for _, e := range fetches.Errors() {
			if ctx.Err() == nil {
				log.Error("kafka fetch", "err", e.Err, "topic", e.Topic)
			}
		}
		iter := fetches.RecordIter()
		for !iter.Done() && ctx.Err() == nil {
			rec := iter.Next()
			for ctx.Err() == nil {
				err := handle(ctx, rec)
				if err == nil {
					err = c.Client.CommitRecords(ctx, rec)
				}
				if err == nil {
					break
				}
				log.Error("kafka record retry", "topic", rec.Topic, "offset", rec.Offset, "err", err)
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Second):
				}
			}
		}
	}
}
