package claudehook

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"strings"

	"github.com/Missions21-Ecosystems/joseph/internal/domain"
)

// tailSize is how much of the end of a session file is read. Files grow to
// hundreds of megabytes, mostly tool output that isn't shown.
const (
	tailSize   = 12 << 20
	maxEntries = 400
)

// Conversation reads the last part of a session file as timeline entries,
// oldest first. earlier says there was more before them; folder is where the
// session last worked.
func Conversation(path string) (entries []domain.Entry, earlier bool, folder string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, "", err
	}
	defer f.Close()
	in := bufio.NewReaderSize(f, 1<<20)
	if info, err := f.Stat(); err == nil && info.Size() > tailSize {
		if _, err := f.Seek(-tailSize, io.SeekEnd); err != nil {
			return nil, false, "", err
		}
		earlier = true
		_, _ = in.ReadBytes('\n') // the line cut in two
	}
	for {
		raw, readErr := in.ReadBytes('\n')
		var l struct {
			line
			UUID    string `json:"uuid"`
			Compact bool   `json:"isCompactSummary"`
		}
		if json.Unmarshal(raw, &l) == nil && !l.Sidechain {
			if l.CWD != "" {
				folder = l.CWD
			}
			entries = append(entries, l.entries(l.UUID, l.Compact)...)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, false, "", readErr
		}
	}
	if len(entries) > maxEntries {
		entries, earlier = entries[len(entries)-maxEntries:], true
	}
	return entries, earlier, folder, nil
}

func (l line) entries(id string, compact bool) []domain.Entry {
	entry := func(k domain.EntryKind, text string, n int) domain.Entry {
		return domain.Entry{ID: id, At: l.Timestamp, Kind: k, Text: domain.ClipText(domain.Mask(text), n)}
	}
	switch l.Type {
	case "user":
		if compact {
			return []domain.Entry{entry(domain.EntryNote, "Conversation compacted", 100)}
		}
		if l.Meta || (l.Origin.Kind != "" && l.Origin.Kind != "human") {
			return nil
		}
		said := strings.TrimSpace(text(l.Message.Content))
		if strings.HasPrefix(said, "[Request interrupted by user") {
			return []domain.Entry{entry(domain.EntryNote, "Interrupted", 100)}
		}
		if said = domain.CleanPrompt(said); said != "" {
			return []domain.Entry{entry(domain.EntryPrompt, said, 20000)}
		}
	case "assistant":
		var parts []struct {
			Type  string                     `json:"type"`
			ID    string                     `json:"id"`
			Text  string                     `json:"text"`
			Name  string                     `json:"name"`
			Input map[string]json.RawMessage `json:"input"`
		}
		_ = json.Unmarshal(l.Message.Content, &parts)
		var out []domain.Entry
		for _, p := range parts {
			switch {
			case p.Type == "text" && strings.TrimSpace(p.Text) == "No response requested.":
				// Claude Code's own filler after an interruption
			case p.Type == "text" && strings.TrimSpace(p.Text) != "":
				out = append(out, entry(domain.EntrySaid, p.Text, 20000))
			case p.Type == "tool_use":
				what := toolName(p.Name)
				if d := toolDetail(p.Input, l.CWD); d != "" {
					what += ": " + d
				}
				out = append(out, entry(domain.EntryTool, domain.Clip(what, 300), 400))
			}
		}
		return out
	}
	return nil
}
