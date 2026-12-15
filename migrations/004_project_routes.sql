-- +goose Up
ALTER TABLE webhook_routes DROP CONSTRAINT webhook_routes_method_path_suffix_key,
    ADD CONSTRAINT webhook_project_route UNIQUE (project_id, method, path_suffix);

-- +goose Down
ALTER TABLE webhook_routes DROP CONSTRAINT webhook_project_route,
    ADD CONSTRAINT webhook_routes_method_path_suffix_key UNIQUE (method, path_suffix);
