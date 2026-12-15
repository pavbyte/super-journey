package actions

import (
	"testing"

	"github.com/ingestra/ingestra/internal/kafka"
	"github.com/twmb/franz-go/pkg/kgo"
)

func TestIgnoreInvalidCommandsBeforeLedgerAccess(t *testing.T) {
	w := &Worker{}
	c := &kafka.Client{ProjectID: "tenant"}
	for _, raw := range []string{
		`{`,
		`{"schema_version":1,"project_id":"other","job_id":"j"}`,
		`{"schema_version":2,"project_id":"tenant","job_id":"j"}`,
		`{"schema_version":1,"project_id":"tenant"}`,
	} {
		if err := w.receive(t.Context(), c, &kgo.Record{Value: []byte(raw)}); err != nil {
			t.Fatal(err)
		}
	}
}
