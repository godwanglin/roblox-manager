package api

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRoleWritesRequireConfirmation(t *testing.T) {
	s := &Server{}
	for _, method := range []string{"PUT", "POST"} {
		for _, confirmed := range []bool{false, true} {
			r := httptest.NewRequest(method, "/", strings.NewReader(`{"messages":["forged"],"permissions":"8"}`))
			if confirmed {
				r.Header.Set("X-Confirm", "yes")
			}
			w := httptest.NewRecorder()
			if method == "PUT" {
				s.roleCards(w, r)
			} else {
				s.createMemberRole(w, r)
			}
			want := 428
			if confirmed {
				want = 400
			}
			if w.Code != want {
				t.Fatalf("%s: got %d, expected %d", method, w.Code, want)
			}
		}
	}
}
