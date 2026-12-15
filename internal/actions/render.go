package actions

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/ingestra/ingestra/internal/httpclient"
	"github.com/ingestra/ingestra/internal/sources"
)

var fieldRef = regexp.MustCompile(`\{\{event\.([a-zA-Z0-9_]+)\}\}`)

func RenderAction(action sources.ActionConfig, event map[string]any, idempotencyKey string) (method, rawURL string, headers map[string]string, body []byte, err error) {
	u, err := httpclient.ValidateURLOrigin(action.URL)
	if err != nil {
		return "", "", nil, nil, err
	}
	// Only allow path/query placeholders via substitution of known field refs in path/query, not host.
	path := substituteString(u.EscapedPath(), event, true)
	q := u.Query()
	for k, vals := range q {
		for i, v := range vals {
			vals[i] = substituteString(v, event, true)
		}
		q[k] = vals
	}
	u.Path = path
	u.RawQuery = q.Encode()
	// Rebuild with fixed origin
	fixed := &url.URL{Scheme: u.Scheme, Host: u.Host, Path: path, RawQuery: u.RawQuery}

	headers = map[string]string{"Content-Type": "application/json"}
	for _, h := range action.Headers {
		headers[h.Key] = substituteString(h.Value, event, false)
	}
	if action.IdempotencyHeader != "" && idempotencyKey != "" {
		headers[action.IdempotencyHeader] = idempotencyKey
	}

	if action.Body != nil {
		rendered := renderJSON(action.Body, event)
		body, err = json.Marshal(rendered)
		if err != nil {
			return "", "", nil, nil, err
		}
	}
	method = strings.ToUpper(action.Method)
	if method == "" {
		method = "POST"
	}
	return method, fixed.String(), headers, body, nil
}

func substituteString(s string, event map[string]any, escapeURL bool) string {
	return fieldRef.ReplaceAllStringFunc(s, func(m string) string {
		sub := fieldRef.FindStringSubmatch(m)
		if len(sub) < 2 {
			return m
		}
		v, ok := event[sub[1]]
		if !ok || v == nil {
			return ""
		}
		str := fmt.Sprint(v)
		if escapeURL {
			return url.QueryEscape(str)
		}
		return str
	})
}

func renderJSON(node any, event map[string]any) any {
	switch t := node.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, v := range t {
			out[k] = renderJSON(v, event)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, v := range t {
			out[i] = renderJSON(v, event)
		}
		return out
	case string:
		if fieldRef.MatchString(t) && fieldRef.FindString(t) == t {
			// whole-string field ref: preserve type
			sub := fieldRef.FindStringSubmatch(t)
			if len(sub) == 2 {
				if v, ok := event[sub[1]]; ok {
					return v
				}
			}
		}
		return substituteString(t, event, false)
	default:
		return t
	}
}
