package api

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ingestra/ingestra/internal/auth"
)

func TestMemberInput(t *testing.T) {
	for _, tc := range []struct {
		body string
		role string
		err  error
	}{
		{`{"email":"  Test@Example.org "}`, "viewer", nil},
		{`{"email":"test@example.org","role":"admin"}`, "admin", nil},
		{`{"email":"test@example.org","role":"operator"}`, "operator", nil},
		{`{"email":"test@example.org","role":"owner"}`, "", invalidRole},
		{`{"email":"Test <test@example.org>"}`, "", auth.ErrInvalidEmail},
		{`{"email":"test@example.org","project_id":"other"}`, "", invalidBody},
	} {
		req := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
		got, err := memberInput(req)
		if !errors.Is(err, tc.err) || err == nil && (got.Email != "test@example.org" || got.Role != tc.role) {
			t.Errorf("%s: got %+v, %v", tc.body, got, err)
		}
	}
}
