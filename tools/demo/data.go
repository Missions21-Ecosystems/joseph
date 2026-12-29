package main

import (
	"context"
	"strings"
	"time"

	"github.com/Missions21-Ecosystems/joseph/internal/app"
	"github.com/Missions21-Ecosystems/joseph/internal/domain"
)

// Everything here is made up.

const (
	waiting = "demo-bakery"
	opus    = "claude-opus-5-6"
	sonnet  = "claude-sonnet-5-6"
)

var machine = domain.Runner{
	Folders: []string{root + "bakery-shop", root + "garden-planner", root + "trail-maps", root + "weather-station"},
	Sessions: []domain.RunnerSession{{ID: waiting, Busy: true, Requests: []domain.Request{{
		ID: "r1", Tool: "Bash", Summary: "Run the checkout tests", Body: "go test ./internal/checkout -run TestPickup -count=1",
	}}}},
}

func fill(s *app.SessionService, ago func(time.Duration)) error {
	ctx, now := context.Background(), time.Now()
	for _, p := range []struct {
		project, title, last string
		days                 int
	}{
		{"garden-planner", "Frost dates by postcode", "Frost dates now come from the nearest station.", 1},
		{"trail-maps", "Offline map tiles", "Tiles are kept for 30 days and the oldest go first.", 2},
		{"bakery-shop", "Order confirmation email", "The email now lists each item and the pickup time.", 3},
		{"weather-station", "Smooth the wind readings", "Gusts are kept; the average uses ten minutes.", 5},
		{"garden-planner", "Print the planting calendar", "It prints on one page, landscape.", 8},
	} {
		at := now.Add(-time.Duration(p.days) * 24 * time.Hour)
		if err := s.Import(ctx, domain.Past{SessionID: "demo-past-" + p.title, Host: host, Project: p.project, CurrentDir: p.project,
			Branch: "main", Title: p.title, Prompt: p.title, Model: sonnet, LastMessage: p.last, StartedAt: at.Add(-time.Hour), SeenAt: at}); err != nil {
			return err
		}
	}
	for _, e := range []struct {
		ago time.Duration
		ev  domain.Event
	}{
		{26 * time.Minute, domain.Event{SessionID: "demo-trail", Name: "UserPromptSubmit", Project: "trail-maps", Branch: "elevation", Title: "Elevation profile under the map", Prompt: "Draw the elevation profile under the map"}},
		{9 * time.Minute, domain.Event{SessionID: "demo-trail", Name: "Stop", Project: "trail-maps", Branch: "elevation", Message: "The profile is drawn under the map and follows the pointer. All tests pass."}},
		{14 * time.Minute, domain.Event{SessionID: "demo-garden", Name: "UserPromptSubmit", Project: "garden-planner", Branch: "companions", Title: "Warn about plants that don't mix", Prompt: "Warn when two plants in one bed don't grow well together"}},
		{5 * time.Minute, domain.Event{SessionID: "demo-garden", Name: "SubagentStart", Project: "garden-planner", AgentID: "1", AgentType: "Explore"}},
		{4 * time.Minute, domain.Event{SessionID: "demo-garden", Name: "PreToolUse", Project: "garden-planner", AgentID: "1", AgentType: "Explore", Tool: "Read", Detail: "internal/beds/layout.go"}},
		{2 * time.Minute, domain.Event{SessionID: "demo-garden", Name: "PreToolUse", Project: "garden-planner", Branch: "companions", Tool: "Edit", Detail: "internal/beds/companions.go"}},
		{6 * time.Minute, domain.Event{SessionID: waiting, Name: "UserPromptSubmit", Project: "bakery-shop", Branch: "pickup-times", Title: "Let customers choose a pickup time", Prompt: prompt}},
		{3 * time.Minute, domain.Event{SessionID: waiting, Name: "PreToolUse", Project: "bakery-shop", Branch: "pickup-times", Tool: "Edit", Detail: "internal/checkout/pickup.go"}},
		{time.Minute, domain.Event{SessionID: waiting, Name: "PreToolUse", Project: "bakery-shop", Branch: "pickup-times", Tool: "Bash", Detail: "Run the checkout tests"}},
		{40 * time.Second, domain.Event{SessionID: waiting, Name: "PermissionRequest", Project: "bakery-shop", Branch: "pickup-times", Tool: "Bash", Detail: "Run the checkout tests"}},
	} {
		ago(e.ago)
		e.ev.Host, e.ev.Model = host, opus
		if err := s.Record(ctx, e.ev); err != nil {
			return err
		}
	}
	return nil
}

const prompt = "Let customers choose a pickup time at checkout. We're closed on Sundays, and orders need two hours' notice."

func look(m domain.Command) domain.View {
	folder := m.Folder
	if folder == "" {
		folder = root + "bakery-shop"
	}
	switch m.Look {
	case domain.LookConversation:
		if m.SessionID == waiting {
			return domain.View{Entries: conversation()}
		}
		return domain.View{Problem: "not in the demo"}
	case domain.LookChanges:
		return domain.View{Folder: folder, Diff: diff, Files: []domain.File{{Name: "internal/checkout/pickup_test.go", New: true}}}
	case domain.LookFiles:
		return domain.View{Folder: folder, Files: files(m.Path)}
	case domain.LookFile:
		if strings.HasSuffix(m.Path, "/pickup.go") {
			return domain.View{Text: pickup}
		}
		return domain.View{Text: "The demo has text only for internal/checkout/pickup.go.\n"}
	case domain.LookUsage:
		return domain.View{Usage: usage(m.SessionID != "")}
	}
	return domain.View{Problem: "not in the demo"}
}

func conversation() []domain.Entry {
	list := []domain.Entry{
		{Kind: domain.EntryPrompt, Text: prompt},
		{Kind: domain.EntrySaid, Text: "I'll look at how checkout works now, then add the pickup times."},
		{Kind: domain.EntryTool, Text: "Read: internal/checkout/order.go"},
		{Kind: domain.EntryTool, Text: "Grep: OpeningHours"},
		{Kind: domain.EntryTool, Text: "Edit: internal/checkout/pickup.go"},
		{Kind: domain.EntrySaid, Text: "`PickupTimes` now offers a time every 30 minutes:\n\n- none on **Sundays**\n- the first one at least **two hours** from now\n- none after closing time\n\nI've added tests for a Saturday evening and a Sunday. I'd like to run them."},
	}
	for i := range list {
		list[i].ID, list[i].At = string(rune('a'+i)), time.Now().Add(-6*time.Minute+time.Duration(i)*50*time.Second).Truncate(time.Hour)
	}
	return list
}

func files(path string) []domain.File {
	switch path {
	case "":
		return []domain.File{{Name: "cmd", Dir: true}, {Name: "docs", Dir: true}, {Name: "internal", Dir: true}, {Name: "web", Dir: true},
			{Name: ".gitignore"}, {Name: "Dockerfile"}, {Name: "go.mod"}, {Name: "logo.png"}, {Name: "README.md"}}
	case "internal":
		return []domain.File{{Name: "catalog", Dir: true}, {Name: "checkout", Dir: true}, {Name: "email", Dir: true}}
	case "internal/checkout":
		return []domain.File{{Name: "order.go"}, {Name: "order_test.go"}, {Name: "pickup.go"}, {Name: "pickup_test.go"}}
	}
	return nil
}

func usage(session bool) *domain.Usage {
	u := &domain.Usage{
		Limits: []domain.Limit{
			{Name: "Current session", Percent: 34, Note: "1h 40m of 5h"},
			{Name: "Current week (all models)", Percent: 52, Note: "day 4 of 7"},
		},
		Models: []domain.Tokens{
			{Name: opus, Requests: 812, Output: 640_000, Input: 2_900_000, Cached: 88_000_000},
			{Name: sonnet, Requests: 455, Output: 298_000, Input: 1_200_000, Cached: 31_000_000},
			{Name: "claude-haiku-5-5", Requests: 61, Output: 21_000, Input: 140_000, Cached: 900_000},
		},
	}
	for i, n := range []int64{142_000, 188_000, 96_000, 210_000, 57_000, 0, 266_000} {
		u.Days = append(u.Days, domain.Tokens{Name: time.Now().AddDate(0, 0, -i).Format(time.DateOnly), Requests: int(n / 700), Output: n, Input: n * 4, Cached: n * 120})
	}
	if session {
		u.Session = &domain.Tokens{Requests: 23, Output: 18_400, Input: 96_000, Cached: 1_900_000}
	}
	return u
}

const pickup = `package checkout

import "time"

const (
	notice = 2 * time.Hour
	every  = 30 * time.Minute
)

// PickupTimes lists when an order placed now can be collected on the given day.
func PickupTimes(now, day time.Time, hours OpeningHours) []time.Time {
	if day.Weekday() == time.Sunday {
		return nil
	}
	opens, closes := hours.On(day)
	var times []time.Time
	for t := opens; !t.After(closes); t = t.Add(every) {
		if t.Before(now.Add(notice)) {
			continue
		}
		times = append(times, t)
	}
	return times
}
`

const diff = `diff --git a/internal/checkout/order.go b/internal/checkout/order.go
index 1111111..2222222 100644
--- a/internal/checkout/order.go
+++ b/internal/checkout/order.go
@@ -12,7 +12,8 @@ type Order struct {
 	Customer string
 	Items    []Item
-	Notes    string
+	PickupAt time.Time
+	Notes    string
 }
diff --git a/internal/checkout/pickup.go b/internal/checkout/pickup.go
index 3333333..4444444 100644
--- a/internal/checkout/pickup.go
+++ b/internal/checkout/pickup.go
@@ -8,6 +8,9 @@ func PickupTimes(now, day time.Time, hours OpeningHours) []time.Time {
+	if day.Weekday() == time.Sunday {
+		return nil
+	}
 	opens, closes := hours.On(day)
 	var times []time.Time
`
