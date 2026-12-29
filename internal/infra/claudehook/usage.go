package claudehook

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Missions21-Ecosystems/joseph/internal/domain"
)

// Reply is one answer from the API, as Claude Code's files record it.
type Reply struct {
	SessionID, Model string
	At               time.Time
	domain.Tokens
}

// Replies reads the answers of the last days from every session file, and all
// of one session's. An answer is written once per part of it, and again in a
// copied conversation, so it is counted by its ID.
func Replies(claudeDir string, since time.Time, session string) map[string]Reply {
	found := map[string]Reply{}
	_ = filepath.WalkDir(filepath.Join(claudeDir, "projects"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".jsonl" {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.ModTime().Before(since) && (session == "" || !strings.Contains(p, session)) {
			return nil
		}
		addReplies(p, found)
		return nil
	})
	return found
}

func addReplies(path string, found map[string]Reply) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	in := bufio.NewReaderSize(f, 1<<20)
	for {
		line, err := in.ReadBytes('\n')
		if bytes.Contains(line, []byte(`"usage":{`)) && bytes.Contains(line, []byte(`"type":"assistant"`)) {
			var l struct {
				Type      string    `json:"type"`
				SessionID string    `json:"sessionId"`
				Timestamp time.Time `json:"timestamp"`
				Message   struct {
					ID    string `json:"id"`
					Model string `json:"model"`
					Usage struct {
						Input  int64 `json:"input_tokens"`
						Output int64 `json:"output_tokens"`
						Write  int64 `json:"cache_creation_input_tokens"`
						Read   int64 `json:"cache_read_input_tokens"`
					} `json:"usage"`
				} `json:"message"`
			}
			m := &l.Message
			if json.Unmarshal(line, &l) == nil && l.Type == "assistant" && m.ID != "" && m.Model != "<synthetic>" {
				if old, ok := found[m.ID]; !ok || m.Usage.Output > old.Output {
					found[m.ID] = Reply{l.SessionID, m.Model, l.Timestamp, domain.Tokens{
						Requests: 1, Output: m.Usage.Output, Input: m.Usage.Input + m.Usage.Write, Cached: m.Usage.Read}}
				}
			}
		}
		if err != nil {
			return
		}
	}
}

// Tally adds the replies up: by day for the last seven, by model over the same
// days, and for one session as a whole.
func Tally(replies map[string]Reply, session string, now time.Time) *domain.Usage {
	u := &domain.Usage{}
	days := map[string]int{}
	for i := range 7 {
		name := now.AddDate(0, 0, -i).Format(time.DateOnly)
		days[name] = i
		u.Days = append(u.Days, domain.Tokens{Name: name})
	}
	models := map[string]*domain.Tokens{}
	for _, r := range replies {
		if session != "" && r.SessionID == session {
			if u.Session == nil {
				u.Session = &domain.Tokens{}
			}
			u.Session.Add(r.Tokens)
		}
		i, ok := days[r.At.In(now.Location()).Format(time.DateOnly)]
		if !ok {
			continue
		}
		u.Days[i].Add(r.Tokens)
		if models[r.Model] == nil {
			models[r.Model] = &domain.Tokens{Name: r.Model}
		}
		models[r.Model].Add(r.Tokens)
	}
	for _, m := range models {
		u.Models = append(u.Models, *m)
	}
	slices.SortFunc(u.Models, func(a, b domain.Tokens) int {
		return cmp.Or(cmp.Compare(b.Output, a.Output), cmp.Compare(a.Name, b.Name))
	})
	return u
}

var limitLine = regexp.MustCompile(`^(.{1,60}?): (\d{1,3})% used(?: · (.*))?$`)

// Limits reads the plan's limits from what /usage prints. Lines it doesn't
// know stay in notes, so a change of wording loses nothing.
func Limits(text string) (limits []domain.Limit, notes string) {
	var rest []string
	for _, l := range strings.Split(text, "\n") {
		if m := limitLine.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
			n, _ := strconv.Atoi(m[2])
			limits = append(limits, domain.Limit{Name: m[1], Percent: n, Note: m[3]})
		} else {
			rest = append(rest, l)
		}
	}
	return limits, strings.TrimSpace(domain.ClipText(strings.Join(rest, "\n"), 8000))
}
