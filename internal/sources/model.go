package sources

import "encoding/json"

type Draft struct {
	Layout        map[string]any  `json:"layout,omitempty"`
	SourceType    string          `json:"source_type"`
	Method        string          `json:"method"`
	URL           string          `json:"url"`
	Headers       []KV            `json:"headers,omitempty"`
	Query         []KV            `json:"query,omitempty"`
	Body          json.RawMessage `json:"body,omitempty"`
	Auth          *AuthRef        `json:"auth,omitempty"`
	ProxyRef      string          `json:"proxy_ref"` // "direct" or proxy id
	IntervalSec   int             `json:"interval_sec"`
	TimeoutSec    int             `json:"timeout_sec"`
	AcceptedStatus []int          `json:"accepted_statuses,omitempty"`
	RawRetention  string          `json:"raw_retention"`
	Mapping       *MappingConfig  `json:"mapping,omitempty"`
	Triggers      []TriggerConfig `json:"triggers,omitempty"`
	Actions       []ActionConfig  `json:"actions,omitempty"`
	Webhook       *WebhookConfig  `json:"webhook,omitempty"`
}

type KV struct {
	Key            string `json:"key"`
	Value          string `json:"value"`
	CredentialRef  string `json:"credential_ref,omitempty"`
}

type AuthRef struct {
	Kind          string `json:"kind"` // none, api_key, bearer, basic
	CredentialRef string `json:"credential_ref,omitempty"`
	HeaderName    string `json:"header_name,omitempty"`
}

type MappingConfig struct {
	RecordSelector string        `json:"record_selector"`
	EntityKey      []string      `json:"entity_key"`
	Fields         []FieldMapping `json:"fields"`
}

type FieldMapping struct {
	Path     string `json:"path"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
	Persist  bool   `json:"persist"`
	Default  any    `json:"default,omitempty"`
	Mask     bool   `json:"mask,omitempty"`
}

type TriggerConfig struct {
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	Match            string            `json:"match"` // all | any
	Conditions       []Condition       `json:"conditions"`
	CooldownSeconds  int               `json:"cooldown_seconds"`
	FireOnFirstSeen  bool              `json:"fire_on_first_seen"`
	ExecutionMode    string            `json:"execution_mode"`
	ActionIDs        []string          `json:"actions"`
}

type Condition struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value any    `json:"value,omitempty"`
	From  any    `json:"from,omitempty"`
	To    any    `json:"to,omitempty"`
}

type ActionConfig struct {
	ID                string         `json:"id"`
	Name              string         `json:"name"`
	Method            string         `json:"method"`
	URL               string         `json:"url"`
	ProxyRef          string         `json:"proxy_ref"`
	CredentialRef     string         `json:"credential_ref,omitempty"`
	Headers           []KV           `json:"headers,omitempty"`
	Body              map[string]any `json:"body,omitempty"`
	TimeoutSeconds    int            `json:"timeout_seconds"`
	MaxAttempts       int            `json:"max_attempts"`
	IdempotencyHeader string         `json:"idempotency_header,omitempty"`
	SuccessStatuses   []int          `json:"success_statuses,omitempty"`
}

type WebhookConfig struct {
	PathSuffix     string `json:"path_suffix"`
	Method         string `json:"method"`
	AuthKind       string `json:"auth_kind"`
	CredentialRef  string `json:"credential_ref,omitempty"`
	ResponseStatus int    `json:"response_status"`
	MaxBodyBytes   int64  `json:"max_body_bytes"`
}

type Source struct {
	ID            string          `json:"id"`
	ProjectID     string          `json:"project_id"`
	Name          string          `json:"name"`
	SourceType    string          `json:"source_type"`
	Status        string          `json:"status"`
	Draft         Draft           `json:"draft"`
	ActiveVersion *int            `json:"active_version,omitempty"`
	CreatedAt     string          `json:"created_at"`
	UpdatedAt     string          `json:"updated_at"`
}

func DefaultPollDraft() Draft {
	return Draft{
		SourceType:   "api_poll",
		Method:       "GET",
		ProxyRef:     "direct",
		IntervalSec:  30,
		TimeoutSec:   10,
		RawRetention: "7d",
		AcceptedStatus: []int{200, 201, 202, 204},
	}
}
