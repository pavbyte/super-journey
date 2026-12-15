package integration_test

import (
	"net/http"
	"testing"
)

func TestProjectIsolationRejectsGuessedIDs(t *testing.T) {
	base, client := liveAdmin(t)

	resp, err := client.Get(base + "/api/v1/projects/prj_does_not_exist/sources")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unexpected status %d", resp.StatusCode)
	}
}
