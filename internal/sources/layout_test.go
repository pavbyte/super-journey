package sources

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

func TestDraftLayoutRoundTrip(t *testing.T) {
	draft := DefaultPollDraft()
	for _, layout := range []map[string]any{nil, {
		"nodes": map[string]any{
			"source": map[string]any{"x": -12.5, "y": 360.0, "collapsed": true},
		},
	}} {
		draft.Layout = layout
		raw, err := json.Marshal(draft)
		if err != nil {
			t.Fatal(err)
		}
		if layout == nil && bytes.Contains(raw, []byte(`"layout"`)) {
			t.Fatal("expected form-only drafts to omit layout")
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		var saved Draft
		if err := decoder.Decode(&saved); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(saved, draft) {
			t.Fatal("draft changed during JSON round trip")
		}
	}
}
