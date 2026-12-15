package mapping

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/ingestra/ingestra/internal/sources"
)

type Result struct {
	Records []map[string]any
	Errors  []RecordError
}

type RecordError struct {
	Index   int    `json:"index"`
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

// Apply maps payload using the same logic for preview and production.
func Apply(payload json.RawMessage, cfg *sources.MappingConfig) (*Result, error) {
	if cfg == nil {
		return nil, fmt.Errorf("mapping config required")
	}
	if err := validateConfig(cfg); err != nil {
		return nil, err
	}
	var root any
	if err := json.Unmarshal(payload, &root); err != nil {
		return nil, fmt.Errorf("invalid json payload: %w", err)
	}
	records, err := selectRecords(root, cfg.RecordSelector)
	if err != nil {
		return nil, err
	}
	out := &Result{Records: make([]map[string]any, 0, len(records))}
	for i, rec := range records {
		mapped, rerr := mapRecord(rec, cfg, i)
		if rerr != nil {
			out.Errors = append(out.Errors, *rerr)
			continue
		}
		out.Records = append(out.Records, mapped)
	}
	return out, nil
}

func validateConfig(cfg *sources.MappingConfig) error {
	names := map[string]struct{}{}
	for _, f := range cfg.Fields {
		if f.Name == "" || f.Path == "" {
			return fmt.Errorf("field name and path required")
		}
		if _, ok := names[f.Name]; ok {
			return fmt.Errorf("duplicate output name %q", f.Name)
		}
		names[f.Name] = struct{}{}
	}
	for _, k := range cfg.EntityKey {
		if _, ok := names[k]; !ok {
			return fmt.Errorf("entity key %q not in mapped fields", k)
		}
	}
	return nil
}

func selectRecords(root any, selector string) ([]any, error) {
	selector = strings.TrimSpace(selector)
	if selector == "" || selector == "$" || selector == "$." {
		return []any{root}, nil
	}
	if strings.HasSuffix(selector, "[*]") {
		path := strings.TrimSuffix(selector, "[*]")
		path = strings.TrimPrefix(path, "$.")
		path = strings.TrimPrefix(path, "$")
		path = strings.TrimPrefix(path, ".")
		v, err := getPath(root, path)
		if err != nil {
			return nil, err
		}
		arr, ok := v.([]any)
		if !ok {
			return nil, fmt.Errorf("record selector %q did not resolve to array", selector)
		}
		return arr, nil
	}
	path := strings.TrimPrefix(selector, "$.")
	path = strings.TrimPrefix(path, "$")
	path = strings.TrimPrefix(path, ".")
	v, err := getPath(root, path)
	if err != nil {
		return nil, err
	}
	return []any{v}, nil
}

func mapRecord(rec any, cfg *sources.MappingConfig, index int) (map[string]any, *RecordError) {
	out := make(map[string]any, len(cfg.Fields))
	for _, f := range cfg.Fields {
		path := strings.TrimPrefix(f.Path, "$.")
		path = strings.TrimPrefix(path, "$")
		path = strings.TrimPrefix(path, ".")
		raw, err := getPath(rec, path)
		missing := err != nil
		if missing {
			if f.Default != nil {
				raw = f.Default
				missing = false
			} else if f.Required {
				return nil, &RecordError{Index: index, Field: f.Name, Message: "required field missing"}
			} else {
				continue
			}
		}
		val, cerr := convert(raw, f.Type)
		if cerr != nil {
			return nil, &RecordError{Index: index, Field: f.Name, Message: cerr.Error()}
		}
		out[f.Name] = val
	}
	return out, nil
}

func EntityKeyValue(mapped map[string]any, keys []string) (string, error) {
	if len(keys) == 0 {
		return "", fmt.Errorf("entity key required")
	}
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		v, ok := mapped[k]
		if !ok || v == nil {
			return "", fmt.Errorf("entity key field %q missing", k)
		}
		parts = append(parts, fmt.Sprintf("%s=%v", k, v))
	}
	// length-prefixed style to avoid collisions
	return strings.Join(parts, "\x1f"), nil
}

func getPath(root any, path string) (any, error) {
	if path == "" {
		return root, nil
	}
	cur := root
	for _, part := range strings.Split(path, ".") {
		if part == "" {
			continue
		}
		// array index support: alerts[0]
		name := part
		idx := -1
		if i := strings.Index(part, "["); i >= 0 && strings.HasSuffix(part, "]") {
			name = part[:i]
			n, err := strconv.Atoi(part[i+1 : len(part)-1])
			if err != nil {
				return nil, fmt.Errorf("invalid index in %q", part)
			}
			idx = n
		}
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("cannot traverse %q", part)
		}
		next, ok := m[name]
		if !ok {
			return nil, fmt.Errorf("path not found: %s", path)
		}
		if idx >= 0 {
			arr, ok := next.([]any)
			if !ok || idx >= len(arr) {
				return nil, fmt.Errorf("index out of range: %s", part)
			}
			cur = arr[idx]
		} else {
			cur = next
		}
	}
	return cur, nil
}

func convert(v any, typ string) (any, error) {
	if v == nil {
		return nil, nil
	}
	switch typ {
	case "", "string":
		switch t := v.(type) {
		case string:
			return t, nil
		case json.Number:
			return t.String(), nil
		case float64:
			if t == math.Trunc(t) && t >= math.MinInt64 && t <= math.MaxInt64 {
				return strconv.FormatInt(int64(t), 10), nil
			}
			return strconv.FormatFloat(t, 'f', -1, 64), nil
		default:
			b, _ := json.Marshal(v)
			return string(b), nil
		}
	case "integer":
		switch t := v.(type) {
		case float64:
			if t != math.Trunc(t) {
				return nil, fmt.Errorf("not an integer")
			}
			return int64(t), nil
		case json.Number:
			return t.Int64()
		case string:
			return strconv.ParseInt(t, 10, 64)
		case int64:
			return t, nil
		case int:
			return int64(t), nil
		default:
			return nil, fmt.Errorf("cannot convert to integer")
		}
	case "number":
		switch t := v.(type) {
		case float64:
			return t, nil
		case json.Number:
			return t.Float64()
		case string:
			return strconv.ParseFloat(t, 64)
		case int64:
			return float64(t), nil
		case int:
			return float64(t), nil
		default:
			return nil, fmt.Errorf("cannot convert to number")
		}
	case "boolean":
		switch t := v.(type) {
		case bool:
			return t, nil
		case string:
			return strconv.ParseBool(t)
		default:
			return nil, fmt.Errorf("cannot convert to boolean")
		}
	case "timestamp":
		switch t := v.(type) {
		case string:
			if ts, err := time.Parse(time.RFC3339Nano, t); err == nil {
				return ts.UTC().Format(time.RFC3339Nano), nil
			}
			if ts, err := time.Parse(time.RFC3339, t); err == nil {
				return ts.UTC().Format(time.RFC3339Nano), nil
			}
			return nil, fmt.Errorf("invalid timestamp")
		default:
			return nil, fmt.Errorf("timestamp must be string")
		}
	case "json":
		return v, nil
	default:
		return nil, fmt.Errorf("unsupported type %q", typ)
	}
}
