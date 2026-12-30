package main

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// Project is one folder with chats. All its chats share one image and one sound.
type Project struct {
	Dir   string `json:"dir"`
	Name  string `json:"name"`
	About string `json:"about"` // text about the project; it gives the topic of the image
	Image int    `json:"image"` // image variant
	Sound string `json:"sound"`
}

type projectPrefs struct {
	Image int    `json:"image"`
	Sound string `json:"sound"`
}

// Projects keeps the image and the sound of each project in projects.json.
type Projects struct {
	path   string
	sounds []string

	mu    sync.Mutex
	prefs map[string]projectPrefs // by folder
	about map[string]string
}

func loadProjects(path string, sounds []string) *Projects {
	p := &Projects{path: path, sounds: sounds, prefs: map[string]projectPrefs{}, about: map[string]string{}}
	data, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &p.prefs)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Print(err)
	}
	return p
}

// List returns the projects of these chats, by name. A new project gets a
// sound that no other project has. The one with the most chats chooses first.
func (p *Projects) List(sessions []Session) []Project {
	p.mu.Lock()
	defer p.mu.Unlock()
	chats := map[string]int{}
	firsts := []Session{} // one chat of each project
	for _, s := range sessions {
		if chats[s.ProjectDir]++; chats[s.ProjectDir] == 1 {
			firsts = append(firsts, s)
		}
	}
	slices.SortStableFunc(firsts, func(a, b Session) int { return chats[b.ProjectDir] - chats[a.ProjectDir] })

	list, isNew := []Project{}, false
	for _, s := range firsts {
		pref, ok := p.prefs[s.ProjectDir]
		if !ok || !slices.Contains(p.sounds, pref.Sound) {
			pref.Sound = p.freeSound()
			p.prefs[s.ProjectDir] = pref
			isNew = true
		}
		about, ok := p.about[s.ProjectDir]
		if !ok {
			about = aboutProject(s.ProjectDir)
			p.about[s.ProjectDir] = about
		}
		list = append(list, Project{s.ProjectDir, s.Project, about, pref.Image, pref.Sound})
	}
	if isNew {
		if err := p.save(); err != nil {
			log.Print(err)
		}
	}
	slices.SortFunc(list, func(a, b Project) int {
		return strings.Compare(strings.ToLower(a.Name)+a.Dir, strings.ToLower(b.Name)+b.Dir)
	})
	return list
}

func (p *Projects) freeSound() string {
	uses := map[string]int{}
	for _, pref := range p.prefs {
		uses[pref.Sound]++
	}
	// The first sound with the fewest projects.
	return slices.MinFunc(p.sounds, func(a, b string) int { return uses[a] - uses[b] })
}

func (p *Projects) Sound(dir string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.prefs[dir].Sound
}

func (p *Projects) SetSound(dir, sound string) error {
	if !slices.Contains(p.sounds, sound) {
		return errors.New("this sound does not exist")
	}
	return p.change(dir, func(pref *projectPrefs) { pref.Sound = sound })
}

func (p *Projects) NewImage(dir string) error {
	return p.change(dir, func(pref *projectPrefs) { pref.Image++ })
}

func (p *Projects) change(dir string, edit func(*projectPrefs)) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	pref, ok := p.prefs[dir]
	if !ok {
		return errors.New("this project does not exist any more")
	}
	edit(&pref)
	p.prefs[dir] = pref
	return p.save()
}

func (p *Projects) save() error {
	data, err := json.MarshalIndent(p.prefs, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(p.path, data, 0o600)
}

// isProtected reports if macOS asks the user before an app can read this folder.
// We do not read there: the question would stop the app until the user answers.
func isProtected(folder string) bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	for _, name := range []string{"Documents", "Desktop", "Downloads"} {
		if strings.HasPrefix(folder+"/", filepath.Join(home, name)+"/") {
			return true
		}
	}
	return false
}

// projectDir returns the main folder of a git worktree, and other folders as they are.
// So all worktrees of a repository are one project.
func projectDir(folder string) string {
	if isProtected(folder) {
		return folder
	}
	data, err := os.ReadFile(filepath.Join(folder, ".git"))
	if err != nil {
		return folder // no repository, or .git is a folder: the main one
	}
	gitDir, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir: ")
	if main, _, isWorktree := strings.Cut(gitDir, "/.git/worktrees/"); ok && isWorktree {
		return main
	}
	return folder
}

// aboutProject returns the start of the texts that describe a project.
func aboutProject(dir string) string {
	if isProtected(dir) {
		return ""
	}
	var about string
	var pkg struct {
		Description string   `json:"description"`
		Keywords    []string `json:"keywords"`
	}
	if data, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil && json.Unmarshal(data, &pkg) == nil {
		about = pkg.Description + " " + strings.Join(pkg.Keywords, " ")
	}
	for _, name := range []string{"README.md", "CLAUDE.md"} {
		if data, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
			return about + " " + truncate(string(data[:min(len(data), 4000)]), 700)
		}
	}
	return about
}
