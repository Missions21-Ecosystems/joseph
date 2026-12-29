package runner

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Missions21-Ecosystems/joseph/internal/domain"
	"github.com/Missions21-Ecosystems/joseph/internal/infra/claudehook"
)

// look reads what the Agents view shows. It only ever reads, and what it reads
// is shown and forgotten.
func (r *Runner) look(ctx context.Context, m domain.Command) domain.View {
	v, err := r.read(ctx, m)
	if err != nil {
		v.Problem = err.Error()
	}
	return v
}

func (r *Runner) read(ctx context.Context, m domain.Command) (v domain.View, err error) {
	if m.Look == domain.LookConversation {
		file, err := r.transcript(m.SessionID)
		if err != nil {
			return v, err
		}
		v.Entries, v.Earlier, _, err = claudehook.Conversation(file)
		return v, err
	}
	if m.Look == domain.LookUsage {
		return r.usage(ctx, m.SessionID), nil
	}
	// started is the session's folder; now is where it works at the moment.
	started, now, err := r.foldersOf(m)
	if err != nil {
		return v, err
	}
	switch m.Look {
	case domain.LookChanges:
		return changes(ctx, now)
	case domain.LookFiles:
		return listFiles(started, m.Path)
	case domain.LookFile:
		return readFile([]string{started, now, topOf(ctx, now)}, m.Path)
	}
	return v, errors.New("this josephctl can't show that; install the current one")
}

func (r *Runner) foldersOf(m domain.Command) (started, now string, err error) {
	if m.SessionID == "" {
		r.mu.Lock()
		defer r.mu.Unlock()
		if !slices.Contains(r.folders, m.Folder) {
			return "", "", errors.New("that folder isn't on the list")
		}
		return m.Folder, m.Folder, nil
	}
	file, err := r.transcript(m.SessionID)
	if err != nil {
		// Claude Code writes the file only once the conversation is under way.
		if s := r.get(m.SessionID); s != nil {
			return s.cmd.Dir, s.cmd.Dir, nil
		}
		return "", "", err
	}
	started = sessionFolder(file)
	if _, _, now, err = claudehook.Conversation(file); now == "" {
		now = started
	}
	return started, now, err
}

func (r *Runner) transcript(id string) (string, error) {
	if strings.ContainsAny(id, "/\\*?[") {
		return "", errors.New("that isn't a session ID")
	}
	files, _ := filepath.Glob(filepath.Join(r.ClaudeDir, "projects", "*", id+".jsonl"))
	if len(files) == 0 {
		return "", errNoTranscript
	}
	return files[0], nil
}

var errNoTranscript = errors.New("Claude Code no longer has this conversation")

// listFiles names what is in root/path, folders first.
func listFiles(root, path string) (v domain.View, err error) {
	v.Folder = root
	// os.Root refuses anything that leads outside, links included.
	inside, err := os.OpenRoot(root)
	if err != nil {
		return v, errors.New("that folder is gone")
	}
	defer inside.Close()
	d, err := inside.Open(filepath.Clean("./" + path))
	if err != nil {
		return v, errors.New("that folder can't be opened")
	}
	defer d.Close()
	list, err := d.ReadDir(2000)
	if err != nil && len(list) == 0 {
		return v, nil // empty
	}
	for _, e := range list {
		if e.Name() != ".git" {
			v.Files = append(v.Files, domain.File{Name: e.Name(), Dir: e.IsDir()})
		}
	}
	slices.SortFunc(v.Files, func(a, b domain.File) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return v, nil
}

const (
	maxText  = 1 << 20
	maxImage = 8 << 20
)

// readFile opens a file for reading, inside one of the roots only.
func readFile(roots []string, path string) (v domain.View, err error) {
	path = filepath.Clean(path)
	for _, root := range roots {
		name, err := filepath.Rel(root, path)
		if root == "" || err != nil || !filepath.IsLocal(name) {
			continue
		}
		if holdsSecrets(name) || holdsSecrets(target(root, name)) {
			return v, errors.New("Not shown: this kind of file usually holds passwords or keys.")
		}
		return readInside(root, name)
	}
	return v, errors.New("That file is outside this session's folder.")
}

// target is where a link inside root leads, or the name itself.
func target(root, name string) string {
	real, err := filepath.EvalSymlinks(filepath.Join(root, name))
	top, err2 := filepath.EvalSymlinks(root)
	if err != nil || err2 != nil {
		return name
	}
	if rel, err := filepath.Rel(top, real); err == nil {
		return rel
	}
	return name
}

func readInside(root, name string) (v domain.View, err error) {
	inside, err := os.OpenRoot(root)
	if err != nil {
		return v, errors.New("That folder is gone.")
	}
	defer inside.Close()
	info, err := inside.Stat(name)
	if err != nil {
		return v, errors.New("That file is gone, or leads outside this folder.")
	}
	if !info.Mode().IsRegular() { // opening a pipe would wait forever
		return v, errors.New("That isn't a file.")
	}
	f, err := inside.Open(name)
	if err != nil {
		return v, errors.New("That file can't be opened.")
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxImage))
	if err != nil {
		return v, errors.New("That file can't be read.")
	}
	switch kind := http.DetectContentType(b); kind {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		if info.Size() > maxImage {
			return v, errors.New("That picture is over 8 MB.")
		}
		v.Image = &domain.Image{Type: kind, Data: b}
		return v, nil
	}
	if bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0 {
		return v, errors.New("That isn't a text file or a picture.")
	}
	v.Clipped = info.Size() > maxText
	v.Text = strings.ToValidUTF8(string(b[:min(len(b), maxText)]), string(utf8.RuneError))
	return v, nil
}

// holdsSecrets goes by the name, like most tools do.
func holdsSecrets(name string) bool {
	parts := strings.Split(strings.ToLower(filepath.ToSlash(name)), "/")
	base := parts[len(parts)-1]
	for _, dir := range parts {
		if slices.Contains([]string{".git", ".ssh", ".gnupg", ".aws", ".kube", ".docker", ".azure", "gcloud"}, dir) {
			return true
		}
	}
	if strings.HasSuffix(base, ".example") || strings.HasSuffix(base, ".sample") {
		return false
	}
	if strings.HasPrefix(base, ".env") {
		return true
	}
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	switch filepath.Ext(base) {
	case ".env", ".pem", ".key", ".p8", ".p12", ".pfx", ".jks", ".keystore", ".kdbx", ".ppk":
		return true
	case "", ".json", ".yaml", ".yml", ".toml", ".ini", ".txt", ".xml", ".conf":
		if slices.Contains([]string{"secret", "secrets", "credential", "credentials", "password", "passwords"}, strings.TrimPrefix(stem, ".")) {
			return true
		}
	}
	return slices.Contains([]string{".netrc", ".npmrc", ".pypirc", ".pgpass", ".my.cnf", ".htpasswd", ".git-credentials", "id_rsa", "id_dsa", "id_ed25519", "id_ecdsa"}, base) ||
		strings.HasSuffix(filepath.ToSlash(name), "joseph/hook.json")
}

func topOf(ctx context.Context, folder string) string {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, _ := runGit(ctx, folder, plainGit, "rev-parse", "--show-toplevel")
	return strings.TrimSpace(out)
}

type setting struct{ key, value string }

// plainGit turns off what lets a repository's own configuration run commands.
var plainGit = []setting{
	{"core.fsmonitor", "false"},
	{"core.hooksPath", os.DevNull},
	{"safe.bareRepository", "explicit"},
	{"core.quotePath", "false"},
}

// filtersOff blanks the filters a repository configures, which git would run
// on changed files.
func filtersOff(ctx context.Context, folder string) (list []setting) {
	out, _ := runGit(ctx, folder, plainGit, "config", "-z", "--name-only", "--get-regexp", `^filter\.`)
	for _, key := range strings.Split(out, "\x00") {
		if i := strings.LastIndexByte(key, '.'); i > len("filter") {
			name := key[:i]
			list = append(list, setting{name + ".clean", ""}, setting{name + ".smudge", ""}, setting{name + ".process", ""}, setting{name + ".required", "false"})
		}
	}
	return list
}

// runGit passes the settings through the environment, where a name can hold
// any character, and they win over every configuration file.
func runGit(ctx context.Context, folder string, with []setting, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", folder, "--no-optional-locks"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_COUNT="+strconv.Itoa(len(with)), "GIT_TERMINAL_PROMPT=0")
	for i, s := range with {
		n := strconv.Itoa(i)
		cmd.Env = append(cmd.Env, "GIT_CONFIG_KEY_"+n+"="+s.key, "GIT_CONFIG_VALUE_"+n+"="+s.value)
	}
	out, err := cmd.Output()
	return string(out), err
}

// withoutSecrets leaves out what changed in files that hold passwords or keys.
func withoutSecrets(diff string) string {
	var b strings.Builder
	hide := false
	for _, l := range strings.SplitAfter(diff, "\n") {
		if strings.HasPrefix(l, "diff --git ") {
			_, name, _ := strings.Cut(strings.TrimSpace(l), " b/")
			hide = holdsSecrets(strings.TrimSuffix(name, `"`))
			b.WriteString(l)
			if hide {
				b.WriteString("Not shown: this kind of file usually holds passwords or keys.\n")
			}
			continue
		}
		if !hide {
			b.WriteString(l)
		}
	}
	return b.String()
}

const maxDiff = 300_000

// changes is what git sees as different from the last commit.
func changes(ctx context.Context, folder string) (v domain.View, err error) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	v.Folder = folder
	top := topOf(ctx, folder)
	if top == "" {
		return v, errors.New("This folder isn't a git repository, so there are no changes to show.")
	}
	folder = top
	v.Folder = folder
	safe := append(slices.Clone(plainGit), filtersOff(ctx, folder)...)
	git := func(args ...string) (string, error) { return runGit(ctx, folder, safe, args...) }
	options := []string{"--no-color", "--no-ext-diff", "--no-textconv", "--ignore-submodules=all", "--src-prefix=a/", "--dst-prefix=b/"}
	diff, err := git(append([]string{"diff", "HEAD"}, options...)...)
	if err != nil { // no commit yet
		diff, _ = git(append([]string{"diff", "--cached"}, options...)...)
	}
	v.Diff = domain.Mask(domain.ClipText(withoutSecrets(diff), maxDiff))
	untracked, _ := git("ls-files", "--others", "--exclude-standard", "-z")
	for _, name := range strings.Split(untracked, "\x00") {
		if name != "" && len(v.Files) < 500 {
			v.Files = append(v.Files, domain.File{Name: name, New: true})
		}
	}
	return v, nil
}
