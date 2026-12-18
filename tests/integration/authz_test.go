package integration_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"testing"
	"time"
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

func iamClient(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar, Timeout: 15 * time.Second}
}

func iamCall(t *testing.T, c *http.Client, method, url string, body any, want ...int) map[string]any {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(method, url, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatalf("%s %s HTTP %d: %v", method, url, res.StatusCode, err)
	}
	for _, code := range want {
		if res.StatusCode == code {
			return out
		}
	}
	t.Fatalf("%s %s: got %d (%v), want %v", method, url, res.StatusCode, out["code"], want)
	return nil
}

func TestProjectRolesAndInvitations(t *testing.T) {
	base, admin, project := liveProject(t)
	api := base + "/api/v1"
	root := api + "/projects/" + project
	accept := api + "/invitations/accept"
	email := fmt.Sprintf("member-%d@example.test", time.Now().UnixNano())
	invite := map[string]string{"email": email, "role": "viewer"}
	issue := func() string {
		token, _ := mustPost(t, admin, root+"/invitations", invite)["token"].(string)
		if token == "" {
			t.Fatal("missing invite token")
		}
		return token
	}
	first := issue()
	pending := asSlice(mustGet(t, admin, root+"/members")["invitations"])
	if len(pending) != 1 || pending[0].(map[string]any)["token"] != nil {
		t.Fatal("expected one pending invite with no token")
	}
	iamCall(t, admin, "DELETE", root+"/invitations/"+pending[0].(map[string]any)["id"].(string), nil, 200)
	replaced := issue()
	token := issue()
	for _, invalid := range []string{first, replaced} {
		iamCall(t, iamClient(t), "POST", accept, map[string]string{"token": invalid, "email": email, "password": "Example-Password-123"}, 400, 404, 409, 410)
	}
	iamCall(t, admin, "POST", accept, map[string]string{"token": token}, 400, 403, 409)
	member := iamClient(t)
	joined := mustPost(t, member, accept, map[string]string{"token": token, "email": email, "password": "Example-Password-123"})
	if joined["project_id"] != project {
		t.Fatal("unexpected project")
	}
	iamCall(t, member, "POST", accept, map[string]string{"token": token}, 400, 404, 409, 410)
	projects := asSlice(mustGet(t, member, api+"/projects")["projects"])
	if len(projects) != 1 || projects[0].(map[string]any)["role"] != "viewer" {
		t.Fatal("invited signup must join only the requested project as viewer")
	}
	id := mustGet(t, member, api+"/auth/me")["id"].(string)
	adminID := mustGet(t, admin, api+"/auth/me")["id"].(string)
	memberURL := root + "/members/" + id
	mustGet(t, member, root+"/sources")
	for _, path := range []string{"/sources", "/credentials", "/proxies", "/sources/any/test", "/sources/any/publish", "/sources/any/pause", "/sources/any/resume", "/sources/any/capture", "/events/any/replay", "/delivery-jobs/any/retry", "/connections", "/destinations", "/infra/apply", "/invitations"} {
		iamCall(t, member, "POST", root+path, map[string]string{}, 403)
	}
	iamCall(t, member, "PATCH", root+"/sources/any", nil, 403)
	iamCall(t, admin, "DELETE", root+"/members/"+adminID, nil, 409)
	iamCall(t, admin, "PATCH", memberURL, map[string]string{"role": "operator"}, 200)
	source := mustPost(t, member, root+"/sources", map[string]string{"name": "Operator draft"})
	for _, path := range []string{"/sources/" + source["id"].(string), "/proxies/any", "/credentials/any"} {
		iamCall(t, member, "DELETE", root+path, nil, 403)
	}
	iamCall(t, member, "GET", root+"/members", nil, 403)
	iamCall(t, member, "POST", root+"/infra/test", nil, 403)
	iamCall(t, member, "PATCH", memberURL, map[string]string{"role": "admin"}, 403)
	iamCall(t, admin, "PATCH", memberURL, map[string]string{"role": "admin"}, 200)
	if len(asSlice(mustGet(t, member, root+"/members")["members"])) != 2 {
		t.Fatal("promotion must preserve the original admin")
	}
	iamCall(t, member, "PATCH", memberURL, map[string]string{"role": "viewer"}, 200)
	iamCall(t, member, "POST", root+"/sources", nil, 403)
	iamCall(t, admin, "DELETE", memberURL, nil, 200)
	iamCall(t, member, "GET", root+"/sources", nil, 403)
	token = issue()
	mustPost(t, member, accept, map[string]string{"token": token})
	mustGet(t, member, root+"/sources")
}

func TestArchiveAndReferencedResources(t *testing.T) {
	base, admin, project := liveProject(t)
	root := base + "/api/v1/projects/" + project
	cred := mustPost(t, admin, root+"/credentials", map[string]string{"name": "Shared key", "secret": "example-only", "kind": "api_key"})
	cid := cred["id"].(string)
	proxy := mustPost(t, admin, root+"/proxies", map[string]any{"name": "Test proxy", "host": "127.0.0.1", "port": 18888, "credential_id": cid})
	pid := proxy["id"].(string)
	source := mustPost(t, admin, root+"/sources", map[string]any{"name": "Archive me", "draft": map[string]any{"proxy_ref": pid, "headers": []map[string]string{{"key": "X-Test", "credential_ref": cid}}}})
	sid := source["id"].(string)
	for _, path := range []string{"/credentials/" + cid, "/proxies/" + pid} {
		iamCall(t, admin, "DELETE", root+path, nil, 409)
	}
	iamCall(t, admin, "DELETE", root+"/sources/"+sid, nil, 200)
	if len(asSlice(mustGet(t, admin, root+"/sources")["sources"])) != 0 || len(asSlice(mustGet(t, admin, root+"/sources?archived=true")["sources"])) != 1 {
		t.Fatal("wrong source archive visibility")
	}
	for _, path := range []string{"test", "publish", "resume", "capture"} {
		iamCall(t, admin, "POST", root+"/sources/"+sid+"/"+path, nil, 409)
	}
	iamCall(t, admin, "PATCH", root+"/sources/"+sid, nil, 409)
	iamCall(t, admin, "DELETE", root+"/credentials/"+cid, nil, 409)
	iamCall(t, admin, "DELETE", root+"/proxies/"+pid, nil, 200)
	iamCall(t, admin, "DELETE", root+"/credentials/"+cid, nil, 200)
}
