package web_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/selvakn/radius-server/internal/db"
)

func getPage(t *testing.T, handler http.Handler, token, path string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", path, nil)
	req.AddCookie(sessionCookie(token))
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: status %d", path, rec.Code)
	}
	return rec.Body.String()
}

func TestSessions_PeriodFilter(t *testing.T) {
	srv, d, sessions := setupServer(t)
	token := sessions.Create("admin")
	for id, daysAgo := range map[string]int{"day00000": 0, "day03000": 3, "day20000": 20, "day45000": 45} {
		at := time.Now().AddDate(0, 0, -daysAgo)
		_ = d.UpsertSessionStart(id, "alice", "10.0.0.1", "", at)
		_ = d.StopSession(id, 0, 0, 0, "User-Request", at)
	}

	cases := map[string][]string{
		"/sessions":                         {"day00000"},
		"/sessions?period=bogus":            {"day00000"},
		"/sessions?period=week":             {"day00000", "day03000"},
		"/sessions?period=month":            {"day00000", "day03000", "day20000"},
		"/sessions?user=alice&period=week":  {"day00000", "day03000"},
		"/sessions?user=alice&period=today": {"day00000"},
	}
	for path, want := range cases {
		body := getPage(t, srv.Router(), token, path)
		for _, id := range []string{"day00000", "day03000", "day20000", "day45000"} {
			expected := strings.Contains(strings.Join(want, " "), id)
			if strings.Contains(body, id) != expected {
				t.Errorf("%s: session %s shown=%v, want %v", path, id, !expected, expected)
			}
		}
	}
}

func TestSessions_EndedColumn(t *testing.T) {
	srv, d, sessions := setupServer(t)
	token := sessions.Create("admin")
	end := time.Now()
	_ = d.UpsertSessionStart("ended000", "alice", "10.0.0.1", "", end.Add(-time.Minute))
	_ = d.StopSession("ended000", 0, 0, 60, "User-Request", end)

	body := getPage(t, srv.Router(), token, "/sessions")
	if !strings.Contains(body, "<th>Ended</th>") {
		t.Error("missing Ended column")
	}
	if !strings.Contains(body, end.Local().Format("01-02 15:04")) {
		t.Error("missing end time")
	}
}

func TestUsers_ConnectionTimes(t *testing.T) {
	srv, d, sessions := setupServer(t)
	token := sessions.Create("admin")
	createUser(t, d, "alice")
	start := time.Date(2026, 3, 1, 10, 0, 0, 0, time.Local)
	_ = d.UpsertSessionStart("u1", "alice", "10.0.0.1", "", start)
	_ = d.StopSession("u1", 0, 0, 0, "User-Request", start.Add(time.Hour))

	body := getPage(t, srv.Router(), token, "/")
	for _, want := range []string{"Last connected", "Last disconnected", "03-01 10:00", "03-01 11:00"} {
		if !strings.Contains(body, want) {
			t.Errorf("users page missing %q", want)
		}
	}
}

func createUser(t *testing.T, d *db.DB, username string) {
	t.Helper()
	if err := d.CreateUser(db.User{Username: username, PasswordHash: "x", Enabled: true}); err != nil {
		t.Fatalf("create user: %v", err)
	}
}
