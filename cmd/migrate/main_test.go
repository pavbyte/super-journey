package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestV5CopyCoversBothBaselines(t *testing.T) {
	create := regexp.MustCompile(`CREATE TABLE (\w+) \(`)
	for role, tables := range v5Tables {
		files, err := filepath.Glob("../../migrations/" + role + "/*.sql")
		if err != nil {
			t.Fatal(err)
		}
		var schema []string
		for _, file := range files {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			up, _, _ := strings.Cut(string(data), "-- +goose Down")
			for _, match := range create.FindAllStringSubmatch(up, -1) {
				if role == "control" && match[1] == "project_invites" {
					continue // Introduced after v5; starts empty.
				}
				schema = append(schema, match[1])
			}
			if role == "pipeline" && strings.Contains(up, "REFERENCES projects(") ||
				role == "pipeline" && strings.Contains(up, "REFERENCES users(") ||
				strings.Contains(up, "require_platform_binding") {
				t.Errorf("unexpected control-plane dependency in %s", file)
			}
		}
		want := slices.Clone(tables)
		slices.Sort(want)
		slices.Sort(schema)
		if !slices.Equal(schema, want) {
			t.Errorf("%s schema %v does not match copy list %v", role, schema, want)
		}
	}
}

func TestRejectSharedURLBeforeConnecting(t *testing.T) {
	old := os.Args
	defer func() { os.Args = old }()
	os.Args = []string{"migrate", "up"}
	t.Setenv("DATABASE_URL", "same")
	t.Setenv("PIPELINE_DATABASE_URL", "same")
	if err := run(); err == nil || !strings.Contains(err.Error(), "separate databases") {
		t.Fatalf("expected URL rejection, got %v", err)
	}
}
