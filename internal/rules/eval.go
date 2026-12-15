package rules

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/ingestra/ingestra/internal/sources"
)

type EvalInput struct {
	Mapped     map[string]any
	OldFields  map[string]any
	FirstSeen  bool
}

type MatchResult struct {
	TriggerID string
	Matched   bool
	Reason    string
}

func EvaluateTriggers(triggers []sources.TriggerConfig, in EvalInput) []MatchResult {
	out := make([]MatchResult, 0, len(triggers))
	for _, t := range triggers {
		ok, reason := evaluateTrigger(t, in)
		out = append(out, MatchResult{TriggerID: t.ID, Matched: ok, Reason: reason})
	}
	return out
}

func evaluateTrigger(t sources.TriggerConfig, in EvalInput) (bool, string) {
	if len(t.Conditions) == 0 {
		return true, "every_event"
	}
	matchAll := t.Match != "any"
	anyTrue := false
	for _, c := range t.Conditions {
		ok, reason := evaluateCondition(c, in, t.FireOnFirstSeen)
		if matchAll && !ok {
			return false, reason
		}
		if !matchAll && ok {
			anyTrue = true
		}
	}
	if matchAll {
		return true, "all_matched"
	}
	if anyTrue {
		return true, "any_matched"
	}
	return false, "no_condition_matched"
}

func evaluateCondition(c sources.Condition, in EvalInput, fireOnFirstSeen bool) (bool, string) {
	newVal, newOK := in.Mapped[c.Field]
	oldVal, oldOK := in.OldFields[c.Field]

	switch c.Op {
	case "every", "always":
		return true, "every"
	case "eq", "equals":
		if !newOK {
			return false, "missing_field"
		}
		return equals(newVal, c.Value), "eq"
	case "neq", "not_equals":
		if !newOK {
			return false, "missing_field"
		}
		return !equals(newVal, c.Value), "neq"
	case "contains":
		if !newOK {
			return false, "missing_field"
		}
		return strings.Contains(fmt.Sprint(newVal), fmt.Sprint(c.Value)), "contains"
	case "gt":
		return compare(newVal, c.Value) > 0, "gt"
	case "gte":
		return compare(newVal, c.Value) >= 0, "gte"
	case "lt":
		return compare(newVal, c.Value) < 0, "lt"
	case "lte":
		return compare(newVal, c.Value) <= 0, "lte"
	case "exists":
		return newOK && newVal != nil, "exists"
	case "changed":
		if in.FirstSeen && !fireOnFirstSeen {
			return false, "first_seen_suppressed"
		}
		if !newOK {
			return false, "missing_field"
		}
		if !oldOK {
			return false, "no_previous"
		}
		return !equals(newVal, oldVal), "changed"
	case "changed_to":
		if in.FirstSeen && !fireOnFirstSeen {
			return false, "first_seen_suppressed"
		}
		if !newOK {
			return false, "missing_field"
		}
		if !oldOK {
			return false, "no_previous"
		}
		return !equals(newVal, oldVal) && equals(newVal, c.Value), "changed_to"
	case "transition":
		if in.FirstSeen && !fireOnFirstSeen {
			return false, "first_seen_suppressed"
		}
		if !newOK || !oldOK {
			return false, "missing_field"
		}
		from := c.From
		if from == nil {
			from = c.Value
		}
		return equals(oldVal, from) && equals(newVal, c.To), "transition"
	case "new_entity":
		return in.FirstSeen, "new_entity"
	default:
		return false, "unknown_op"
	}
}

func equals(a, b any) bool {
	if a == nil && b == nil {
		return true
	}
	return reflect.DeepEqual(normalize(a), normalize(b))
}

func normalize(v any) any {
	switch t := v.(type) {
	case float64:
		if t == float64(int64(t)) {
			return int64(t)
		}
		return t
	case int:
		return int64(t)
	case int32:
		return int64(t)
	case int64:
		return t
	default:
		return v
	}
}

func compare(a, b any) int {
	af, aok := toFloat(a)
	bf, bok := toFloat(b)
	if !aok || !bok {
		as, bs := fmt.Sprint(a), fmt.Sprint(b)
		return strings.Compare(as, bs)
	}
	if af < bf {
		return -1
	}
	if af > bf {
		return 1
	}
	return 0
}

func toFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case jsonNumber:
		f, err := t.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

type jsonNumber interface {
	Float64() (float64, error)
}
