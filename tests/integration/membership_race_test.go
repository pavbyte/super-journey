package integration_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"
)

func TestMembershipRaces(t *testing.T) {
	base, owner, project := liveProject(t)
	api := base + "/api/v1"
	root := api + "/projects/" + project
	email := fmt.Sprintf("race-%d@example.test", time.Now().UnixNano())
	guest := iamClient(t)
	mustPost(t, guest, api+"/auth/signup", map[string]string{"email": email, "password": "Example-Password-123"})
	invite := mustPost(t, owner, root+"/invitations", map[string]string{"email": email, "role": "admin"})

	type call struct {
		client      *http.Client
		method, url string
		body        map[string]any
	}
	race := func(a, b call, wantFailure int) {
		t.Helper()
		start := make(chan struct{})
		results := make(chan int, 2)
		for _, c := range []call{a, b} {
			raw, err := json.Marshal(c.body)
			if err != nil {
				t.Fatal(err)
			}
			req, err := http.NewRequest(c.method, c.url, bytes.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			go func() {
				<-start
				resp, err := c.client.Do(req)
				if err != nil {
					t.Error(err)
					results <- 0
					return
				}
				resp.Body.Close()
				results <- resp.StatusCode
			}()
		}
		close(start)
		got := []int{<-results, <-results}
		slices.Sort(got)
		if !slices.Equal(got, []int{200, wantFailure}) {
			t.Fatalf("unexpected race results: %v", got)
		}
	}
	accept := call{guest, "POST", api + "/invitations/accept", map[string]any{"token": invite["token"]}}
	race(accept, accept, 400)
	demote := func(c *http.Client) call {
		id := mustGet(t, c, api+"/auth/me")["id"].(string)
		return call{c, "PATCH", root + "/members/" + id, map[string]any{"role": "viewer"}}
	}
	// Each admin issues a link. Only the surviving admin's link should remain.
	for i, c := range []*http.Client{owner, guest} {
		mustPost(t, c, root+"/invitations", map[string]string{"email": fmt.Sprintf("pending-%d@example.test", i)})
	}
	race(demote(owner), demote(guest), 409)
	var surviving *http.Client
	for _, c := range []*http.Client{owner, guest} {
		for _, p := range asSlice(mustGet(t, c, api+"/projects")["projects"]) {
			item := p.(map[string]any)
			if item["id"] == project && item["role"] == "admin" {
				if surviving != nil {
					t.Fatal("both admins remained")
				}
				surviving = c
			}
		}
	}
	if surviving == nil {
		t.Fatal("no admin remained")
	}
	if len(asSlice(mustGet(t, surviving, root+"/members")["invitations"])) != 1 {
		t.Fatal("expected only the surviving admin's invitation")
	}
}
