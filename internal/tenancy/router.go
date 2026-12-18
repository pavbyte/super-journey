// Package tenancy resolves a control-plane project to its data-plane resources.
package tenancy

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/ingestra/ingestra/internal/crypto"
	"github.com/ingestra/ingestra/internal/kafka"
	"github.com/ingestra/ingestra/internal/storage"
	"github.com/jackc/pgx/v5"
)

type Status struct {
	Mode          string     `json:"mode"`
	Status        string     `json:"status"`
	LastCheckedAt *time.Time `json:"last_checked_at"`
	TopicPrefix   string     `json:"topic_prefix"`
}

type Binding struct {
	DB        *storage.DB
	Kafka     *kafka.Client
	ProjectID string
	Version   int64
	release   func()
}

// Close releases this lease, never the shared platform resources.
func (b *Binding) Close() {
	if b != nil && b.release != nil {
		b.release()
	}
}

type Router struct {
	db       *storage.DB
	pipeline *storage.DB
	box      *crypto.Box
	producer *kafka.Client
	dev      bool
	mu       sync.Mutex
	cache    map[key]*entry
}

func New(db *storage.DB, box *crypto.Box, producer *kafka.Client, dev bool, pipeline *storage.DB) *Router {
	return &Router{db: db, pipeline: pipeline, box: box, producer: producer, dev: dev, cache: make(map[key]*entry)}
}

type key struct {
	Project string
	Version int64
}

type resources struct {
	db    *storage.DB
	kafka *kafka.Client
}

func (res *resources) close() {
	res.kafka.Close()
	res.db.Close()
}

type entry struct {
	res     *resources
	opening chan struct{}
	refs    int
	idle    *time.Timer
}

type record struct {
	key
	Status
	bindingVersion    int64
	keyID             string
	ciphertext, nonce []byte
}

type querier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func load(ctx context.Context, q querier, project string) (record, error) {
	var rec record
	err := q.QueryRow(ctx, `SELECT p.id, COALESCE(i.version,0), COALESCE(i.mode,'platform'),
		COALESCE(i.status,'ready'), i.last_checked_at, COALESCE(b.version,0), COALESCE(b.key_id,''), b.ciphertext, b.nonce
		FROM projects p LEFT JOIN tenant_infra i ON i.project_id=p.id
		LEFT JOIN tenant_byo_bindings b ON b.project_id=p.id WHERE p.id=$1`, project).
		Scan(&rec.Project, &rec.Version, &rec.Mode, &rec.Status.Status, &rec.LastCheckedAt, &rec.bindingVersion, &rec.keyID, &rec.ciphertext, &rec.nonce)
	return rec, err
}

// Authenticate the project and generation inside the encrypted envelope.
type envelope struct {
	Key   key
	Input Input
}

var errBinding = errors.New("tenant binding unavailable")

func (r *Router) decode(rec record) (Input, error) {
	if r.box == nil || rec.keyID != r.box.KeyID() || len(rec.nonce) != 12 {
		return Input{}, errBinding
	}
	raw, err := r.box.Decrypt(rec.ciphertext, rec.nonce)
	var env envelope
	if err != nil || json.Unmarshal(raw, &env) != nil || env.Key != rec.key || env.Input.Mode != "byo" {
		return Input{}, errBinding
	}
	return env.Input, nil
}

func (r *Router) Status(ctx context.Context, project string) (Status, error) {
	rec, err := load(ctx, r.db.Pool, project)
	if err != nil {
		return Status{}, err
	}
	if rec.Mode == "platform" {
		rec.TopicPrefix = "ingestra."
	} else if rec.Status.Status == "ready" {
		in, err := r.decode(rec)
		if err != nil {
			return Status{}, err
		}
		rec.TopicPrefix = in.prefix(project)
	}
	return rec.Status, nil
}

// Resolve consults the control plane even on a cache hit. Non-ready BYO
// bindings must never fall back to platform storage.
func (r *Router) Resolve(ctx context.Context, project string) (*Binding, error) {
	rec, err := load(ctx, r.db.Pool, project)
	if err != nil {
		return nil, err
	}
	if rec.Status.Status != "ready" {
		return nil, errBinding
	}
	if rec.Mode == "platform" {
		return &Binding{DB: r.pipeline, Kafka: r.producer, ProjectID: project, Version: rec.Version}, nil
	}
	if rec.Mode != "byo" {
		return nil, errBinding
	}
	return r.acquire(ctx, rec)
}

func (r *Router) acquire(ctx context.Context, rec record) (*Binding, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	k := rec.key
	for {
		r.mu.Lock()
		e := r.cache[k]
		if e == nil {
			e = &entry{opening: make(chan struct{})}
			r.cache[k] = e
			r.mu.Unlock()
			in, err := r.decode(rec)
			var res *resources
			if err == nil {
				res, err = r.connect(ctx, k.Project, in, false)
			}
			// A cold connection may take several seconds. Recheck the
			// generation before handing it to a worker or a request.
			if err == nil {
				var current bool
				err = r.db.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tenant_infra
					WHERE project_id=$1 AND version=$2 AND mode='byo' AND status='ready')`,
					k.Project, k.Version).Scan(&current)
				if err != nil || !current {
					res.close()
					err = errBinding
				}
			}
			r.mu.Lock()
			close(e.opening)
			if err != nil {
				delete(r.cache, k)
				r.mu.Unlock()
				return nil, err
			}
			e.res, e.opening = res, nil
		} else if wait := e.opening; wait != nil {
			r.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-wait:
				continue
			}
		}
		if e.idle != nil {
			e.idle.Stop()
			e.idle = nil
		}
		e.refs++
		r.mu.Unlock()
		return &Binding{DB: e.res.db, Kafka: e.res.kafka, ProjectID: k.Project, Version: k.Version,
			release: sync.OnceFunc(func() { r.release(k, e) })}, nil
	}
}

func (r *Router) release(k key, e *entry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e.refs--
	if e.refs == 0 {
		var timer *time.Timer
		timer = time.AfterFunc(time.Minute, func() {
			r.mu.Lock()
			if e.idle != timer || r.cache[k] != e {
				r.mu.Unlock()
				return
			}
			delete(r.cache, k)
			r.mu.Unlock()
			e.res.close()
		})
		e.idle = timer
	}
}
