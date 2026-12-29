package claudehook

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// object is a JSON object that keeps its key order, so editing somebody's
// settings.json changes only the hooks.
type object []member

type member struct {
	key   string
	value json.RawMessage
}

func (o *object) UnmarshalJSON(b []byte) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return fmt.Errorf("expected a JSON object")
	}
	*o = nil
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return err
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return err
		}
		*o = append(*o, member{k.(string), v})
	}
	return nil
}

func (o object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := json.Marshal(m.key)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(m.value)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func (o object) index(key string) int {
	return slices.IndexFunc(o, func(m member) bool { return m.key == key })
}

func (o *object) set(key string, v any) error {
	raw, err := encode(v)
	if err != nil {
		return err
	}
	if i := o.index(key); i >= 0 {
		(*o)[i].value = raw
	} else {
		*o = append(*o, member{key, raw})
	}
	return nil
}

func (o *object) remove(key string) {
	*o = slices.DeleteFunc(*o, func(m member) bool { return m.key == key })
}

// encode is json.Marshal without turning <, > and & into escapes.
func encode(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	err := enc.Encode(v)
	return bytes.TrimSpace(b.Bytes()), err
}

type handler struct {
	Type    string   `json:"type"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Timeout int      `json:"timeout"`
}

// Connect returns settings with Joseph's hooks added, replacing any it added
// before. Every other setting and hook stays as it was.
func Connect(settings []byte, command string) ([]byte, error) {
	return edit(settings, func(hooks *object) error {
		group, err := encode(map[string]any{"hooks": []handler{{Type: "command", Command: command, Args: []string{"hook"}, Timeout: 5}}})
		if err != nil {
			return err
		}
		for _, name := range Events {
			var groups []json.RawMessage
			if i := hooks.index(name); i >= 0 {
				if err := json.Unmarshal((*hooks)[i].value, &groups); err != nil {
					return fmt.Errorf("hooks.%s: %w", name, err)
				}
			}
			if err := hooks.set(name, append(groups, group)); err != nil {
				return err
			}
		}
		return nil
	})
}

// Disconnect returns settings without Joseph's hooks.
func Disconnect(settings []byte) ([]byte, error) {
	return edit(settings, func(*object) error { return nil })
}

func edit(settings []byte, change func(hooks *object) error) ([]byte, error) {
	root, hooks := object{}, object{}
	if len(bytes.TrimSpace(settings)) > 0 {
		if err := json.Unmarshal(settings, &root); err != nil {
			return nil, err
		}
	}
	if i := root.index("hooks"); i >= 0 {
		if err := json.Unmarshal(root[i].value, &hooks); err != nil {
			return nil, fmt.Errorf("hooks: %w", err)
		}
	}
	if err := removeOurs(&hooks); err != nil {
		return nil, err
	}
	if err := change(&hooks); err != nil {
		return nil, err
	}
	if len(hooks) == 0 {
		root.remove("hooks")
	} else if err := root.set("hooks", hooks); err != nil {
		return nil, err
	}
	raw, err := encode(root)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, raw, "", "  "); err != nil {
		return nil, err
	}
	out.WriteByte('\n')
	return out.Bytes(), nil
}

// removeOurs drops the matcher groups Connect added. Each holds one handler.
func removeOurs(hooks *object) error {
	var empty []string
	for i, m := range *hooks {
		var groups []json.RawMessage
		if err := json.Unmarshal(m.value, &groups); err != nil {
			return fmt.Errorf("hooks.%s: %w", m.key, err)
		}
		kept := slices.DeleteFunc(slices.Clone(groups), func(g json.RawMessage) bool {
			var v struct{ Hooks []handler }
			return json.Unmarshal(g, &v) == nil && len(v.Hooks) == 1 && ours(v.Hooks[0])
		})
		if len(kept) == len(groups) {
			continue
		}
		if len(kept) == 0 {
			empty = append(empty, m.key)
			continue
		}
		raw, err := encode(kept)
		if err != nil {
			return err
		}
		(*hooks)[i].value = raw
	}
	for _, key := range empty {
		hooks.remove(key)
	}
	return nil
}

func ours(h handler) bool {
	name := h.Command[strings.LastIndexAny(h.Command, "/\\")+1:]
	return strings.TrimSuffix(name, ".exe") == "josephctl" && slices.Equal(h.Args, []string{"hook"})
}
