package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

// agent connects a real MCP client over HTTP.
func (h *harness) agent() *mcp.ClientSession {
	h.t.Helper()
	var token string
	h.tx(func(tx *sql.Tx) (err error) { token, err = newMCPToken(tx); return err })
	srv := httptest.NewServer(h.h)
	h.t.Cleanup(srv.Close)
	c := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil)
	s, err := c.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: srv.URL + "/mcp", HTTPClient: &http.Client{Transport: bearer(token)}}, nil)
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { s.Close() })
	return s
}

// use calls a tool and returns its JSON, or the text of its refusal.
func use(t *testing.T, s *mcp.ClientSession, name string, args map[string]any) (out map[string]any, refusal string) {
	t.Helper()
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return nil, err.Error()
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if res.IsError {
		return nil, text
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%s: %v in %s", name, err, text)
	}
	return out, ""
}

func TestAgentLogsADay(t *testing.T) {
	h := newHarness(t)
	s := h.agent()
	if j, _ := use(t, s, "get_journal", nil); j["today"] != "2026-12-31" || j["weekday"] != "Thursday" || len(j["activities"].([]any)) != 7 {
		t.Fatalf("%v", j)
	}
	r, refusal := use(t, s, "log_session", map[string]any{"activity": "sport", "subject": "Running", "minutes": 40, "day": "2026-12-30"})
	if refusal != "" || r["new_subject"] != true {
		t.Fatalf("%v %s", r, refusal)
	}
	id := r["entry"].(map[string]any)["id"]

	// Told twice: accepted, but the agent sees the first one.
	r, _ = use(t, s, "log_session", map[string]any{"activity": "Sport", "subject": "running", "minutes": 40, "day": "2026-12-30"})
	if others := r["other_entries_that_day"].([]any); len(others) != 1 || r["new_subject"] != nil {
		t.Errorf("%v", r)
	}
	use(t, s, "delete_entry", map[string]any{"id": r["entry"].(map[string]any)["id"]})

	// A near-duplicate subject comes with the ones it could have been.
	r, _ = use(t, s, "log_session", map[string]any{"activity": "Sport", "subject": "Jogging"})
	if r["other_subjects"].([]any)[0] != "Running" {
		t.Errorf("%v", r)
	}

	r, refusal = use(t, s, "update_entry", map[string]any{"id": id, "minutes": 0, "note": "sore legs"})
	if e := r["entry"].(map[string]any); refusal != "" || e["minutes"] != nil || e["note"] != "sore legs" || e["subject"] != "Running" || e["source"] != "agent" {
		t.Errorf("%v %s", r, refusal)
	}
	use(t, s, "log_session", map[string]any{"activity": "Video games", "subject": "Age of Empires II", "minutes": 272})
	if r, refusal = use(t, s, "find_subjects", map[string]any{"search": "age empire"}); refusal != "" || len(r["subjects"].([]any)) != 1 {
		t.Fatalf("%v %s", r, refusal)
	}
	if x := r["subjects"].([]any)[0].(map[string]any); x["name"] != "Age of Empires II" || x["activity"] != "Video games" || x["minutes"] != 272.0 {
		t.Errorf("%v", x)
	}
	if r, _ = use(t, s, "list_entries", map[string]any{"from": "2026-12-01", "activity": "Sport"}); len(r["entries"].([]any)) != 2 {
		t.Errorf("%v", r)
	}
	if r, _ = use(t, s, "get_stats", map[string]any{"period": "month"}); len(r["activities"].([]any)) != 7 {
		t.Errorf("%v", r)
	}
	if r, _ = use(t, s, "get_stats", map[string]any{"activity": "Sport"}); len(r["subjects"].([]any)) != 2 {
		t.Errorf("%v", r)
	}
}

func TestAgentMustWorkOutCalories(t *testing.T) {
	h := newHarness(t)
	s := h.agent()
	if _, refusal := use(t, s, "log_meal", map[string]any{"slot": "lunch", "menu": "pasta"}); refusal == "" {
		t.Error("a meal without calories was accepted")
	}
	if _, refusal := use(t, s, "log_meal", map[string]any{"slot": "lunch", "menu": "pasta", "estimated_calories": 700, "tags": []string{}, "breakdown": " "}); !strings.Contains(refusal, "Work out") {
		t.Errorf("no working: %q", refusal)
	}
	r, refusal := use(t, s, "log_meal", map[string]any{"slot": "lunch", "menu": "pasta", "estimated_calories": 700, "breakdown": "pasta 200 g: 700", "tags": []string{"vegetarian"}})
	if refusal != "" {
		t.Fatal(refusal)
	}
	if tags := r["entry"].(map[string]any)["tags"].([]any); len(tags) != 1 || tags[0] != "Vegetarian" {
		t.Errorf("tags: %v", tags)
	}
	if _, refusal := use(t, s, "log_meal", map[string]any{"slot": "lunch", "menu": "pasta", "estimated_calories": 700, "breakdown": "x"}); refusal == "" {
		t.Error("the agent did not have to think about tags")
	}
	if j, _ := use(t, s, "get_journal", nil); j["meal_tags"].([]any)[0].(map[string]any)["meaning"] == nil {
		t.Errorf("tags come without their meaning: %v", j["meal_tags"])
	}
	id := r["entry"].(map[string]any)["id"]
	if _, refusal := use(t, s, "update_entry", map[string]any{"id": id, "menu": "pasta and cheese"}); !strings.Contains(refusal, "Work out") {
		t.Errorf("new menu, old calories: %q", refusal)
	}
	r, _ = use(t, s, "update_entry", map[string]any{"id": id, "tags": []string{"Healthy", "Restaurant"}})
	if e := r["entry"].(map[string]any); len(e["tags"].([]any)) != 2 || e["breakdown"] != "pasta 200 g: 700" {
		t.Errorf("%v", e)
	}
	if r, refusal = use(t, s, "get_year_review", map[string]any{"year": 2026}); refusal != "" || r["review"].(map[string]any)["meals"] != 1.0 {
		t.Errorf("review: %v %s", r, refusal)
	}
	if r, _ = use(t, s, "get_stats", nil); r["meals"].(map[string]any)["meals"] != 1.0 || r["meal_tags"].([]any)[0].(map[string]any)["meals"] != 1.0 {
		t.Errorf("%v", r)
	}
	if _, refusal := use(t, s, "update_entry", map[string]any{"id": id, "minutes": 10}); refusal == "" {
		t.Error("a meal got a duration")
	}
}

func TestAgentRefusals(t *testing.T) {
	h := newHarness(t)
	s := h.agent()
	for _, c := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"log_session", map[string]any{"activity": "Drawing"}, "Sport, Music, Reading, Films, Video games, Social life, Sick days"},
		{"log_session", map[string]any{"activity": "Sport", "day": "2027-01-01"}, "today is 2026-12-31"},
		{"log_session", map[string]any{"activity": "Sport", "day": "yesterday"}, "YYYY-MM-DD"},
		{"delete_entry", map[string]any{"id": 99}, "Not found"},
		{"create_activity", map[string]any{"name": "sport"}, "already exists"},
	} {
		if _, refusal := use(t, s, c.tool, c.args); !strings.Contains(refusal, c.want) {
			t.Errorf("%s %v: %q", c.tool, c.args, refusal)
		}
	}
	use(t, s, "create_activity", map[string]any{"name": "Drawing"})
	if _, refusal := use(t, s, "log_session", map[string]any{"activity": "drawing"}); refusal != "" {
		t.Error(refusal)
	}
}

func TestMCPNeedsTheToken(t *testing.T) {
	h := newHarness(t)
	try := func(auth string) int {
		r := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("Authorization", auth)
		return h.do(r).Code
	}
	if c := try("Bearer "); c != http.StatusUnauthorized {
		t.Errorf("no token exists, empty one: %d", c)
	}
	old := call[map[string]string](h, "POST", "/api/token", nil)["token"]
	if c := try("Bearer " + old); c != http.StatusOK {
		t.Errorf("right token: %d", c)
	}
	call[any](h, "POST", "/api/token", nil)
	if c := try("Bearer " + old); c != http.StatusUnauthorized {
		t.Errorf("replaced token: %d", c)
	}
	// The browser's session opens nothing here.
	r := h.request("POST", "/mcp", map[string]any{})
	h.refused(r, http.StatusUnauthorized)
}
