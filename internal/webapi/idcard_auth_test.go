package webapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/clerkinc/clerk-sdk-go/clerk"
)

func TestPageQueryTreatsZeroAndGarbageAsFirstPage(t *testing.T) {
	s := &Server{}
	cases := []struct {
		raw  string
		want uint
	}{
		{"", 1},
		{"0", 1},
		{"nope", 1},
		{"3", 3},
	}
	for _, tc := range cases {
		target := "/admin/reports/student-qr-bulk"
		if tc.raw != "" {
			target += "?page=" + tc.raw
		}
		req := httptest.NewRequest(http.MethodGet, target, nil)
		if got := s.pageQuery(req); got != tc.want {
			t.Errorf("page %q = %d, want %d", tc.raw, got, tc.want)
		}
	}
}

// The card and QR sheet routes sit behind requireAuth and requireAdmin.
// These cases check the status codes that stack returns before any student
// query runs.
func TestIDCardRouteGate(t *testing.T) {
	server := &Server{}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("cards"))
	})
	handler := server.requireAuth(server.requireAdmin(next))

	signedOut := httptest.NewRequest(http.MethodGet, "/admin/reports/student-qr-bulk?format=cards", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, signedOut)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("signed-out status = %d, want %d", rec.Code, http.StatusSeeOther)
	}
	if loc := rec.Header().Get("Location"); loc != "/sign-in" {
		t.Fatalf("signed-out redirect = %q", loc)
	}

	signedIn := httptest.NewRequest(http.MethodGet, "/admin/reports/student-qr-bulk?format=cards", nil)
	signedIn = signedIn.WithContext(context.WithValue(signedIn.Context(), clerk.ActiveSessionClaims, &clerk.SessionClaims{}))
	signedIn = signedIn.WithContext(context.WithValue(signedIn.Context(), "roles", Roles{IsSignedIn: true}))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, signedIn)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin status = %d, want %d", rec.Code, http.StatusForbidden)
	}

	admin := httptest.NewRequest(http.MethodGet, "/admin/reports/student-qr-bulk?format=cards&paper=a4&school_id=3&q=cruz", nil)
	admin = admin.WithContext(context.WithValue(admin.Context(), clerk.ActiveSessionClaims, &clerk.SessionClaims{}))
	admin = admin.WithContext(context.WithValue(admin.Context(), "roles", Roles{Admin: true, IsSignedIn: true}))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, admin)
	if rec.Code != http.StatusOK || rec.Body.String() != "cards" {
		t.Fatalf("admin response = %d %q", rec.Code, rec.Body.String())
	}
}
