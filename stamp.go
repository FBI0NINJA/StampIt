package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	layout     = "2006-01-02 15:04:05"
	maxFiles   = 20000
	winEpochYr = 1601
)

// Attrs are the file attributes the program shows and can change.
type Attrs struct {
	ReadOnly bool `json:"readOnly"`
	Hidden   bool `json:"hidden"`
	System   bool `json:"system"`
	Archive  bool `json:"archive"`
}

func (a Attrs) Text() string {
	var out []string
	if a.ReadOnly {
		out = append(out, "read-only")
	}
	if a.Hidden {
		out = append(out, "hidden")
	}
	if a.System {
		out = append(out, "system")
	}
	if a.Archive {
		out = append(out, "archive")
	}
	if len(out) == 0 {
		return "normal"
	}
	return strings.Join(out, ", ")
}

// Times holds the three dates a file carries.
type Times struct {
	Mod    time.Time `json:"mod"`
	Acc    time.Time `json:"acc"`
	Cre    time.Time `json:"cre"`
	HasCre bool      `json:"hasCre"`
}

// Entry is one file as it stands right now.
type Entry struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Dir   string `json:"dir"`
	Size  int64  `json:"size"`
	Times Times  `json:"times"`
	Attrs Attrs  `json:"attrs"`
	Error string `json:"error,omitempty"`
}

// Fields says which of the three dates a rule touches.
type Fields struct {
	Mod bool `json:"mod"`
	Acc bool `json:"acc"`
	Cre bool `json:"cre"`
}

func (f Fields) any() bool { return f.Mod || f.Acc || f.Cre }

// Rule is one edit: what the dates should become and what to do with attributes.
type Rule struct {
	Mode     string `json:"mode"`     // set, shift, copy, now
	Target   string `json:"target"`   // local date and time for set
	ShiftMS  int64  `json:"shiftMs"`  // for shift
	Ref      string `json:"ref"`      // reference file for copy
	Fields   Fields `json:"fields"`   //
	AttrMode string `json:"attrMode"` // keep or set
	Attrs    Attrs  `json:"attrs"`    //

	refEntry *Entry
}

// Row is one line of the preview or of the report.
type Row struct {
	Path       string   `json:"path"`
	Name       string   `json:"name"`
	Dir        string   `json:"dir"`
	Size       int64    `json:"size"`
	Before     Times    `json:"before"`
	After      Times    `json:"after"`
	AttrBefore Attrs    `json:"attrBefore"`
	AttrAfter  Attrs    `json:"attrAfter"`
	Change     bool     `json:"change"`
	Skipped    []string `json:"skipped,omitempty"`
	Error      string   `json:"error,omitempty"`
}

// Result is what the window shows after a preview or an apply.
type Result struct {
	Rows       []Row  `json:"rows"`
	Files      int    `json:"files"`
	WillChange int    `json:"willChange"`
	Done       int    `json:"done"`
	Journal    string `json:"journal"`
	Error      string `json:"error,omitempty"`
	Note       string `json:"note,omitempty"`
}

// ParseTarget reads the date and time the user typed.
func ParseTarget(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, errors.New("choose a date and time first")
	}
	for _, l := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(l, s, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, errors.New("that date and time could not be read, use 2026-01-31 14:30:00")
}

func checkRange(t time.Time) error {
	if t.Year() < winEpochYr {
		return errors.New("Windows cannot store a date before 1601")
	}
	return nil
}

// CheckRule makes sure the rule is complete before anything is touched.
func CheckRule(r Rule) error {
	if !r.Fields.any() && r.AttrMode != "set" {
		return errors.New("tick at least one date or switch the attributes on")
	}
	switch r.Mode {
	case "set":
		if r.Fields.any() {
			t, err := ParseTarget(r.Target)
			if err != nil {
				return err
			}
			if err := checkRange(t); err != nil {
				return err
			}
		}
	case "shift":
		if r.ShiftMS == 0 {
			return errors.New("enter how far to move the dates")
		}
	case "copy":
		if r.Fields.any() {
			if strings.TrimSpace(r.Ref) == "" {
				return errors.New("choose the file whose dates should be copied")
			}
			if _, err := StatFile(r.Ref); err != nil {
				return err
			}
		}
	case "now":
	case "":
		return errors.New("choose what to do with the dates")
	default:
		return errors.New("unknown mode")
	}
	if r.AttrMode != "" && r.AttrMode != "keep" && r.AttrMode != "set" {
		return errors.New("attributes can only be kept or set")
	}
	return nil
}

func prepareRule(r Rule) (Rule, error) {
	if err := CheckRule(r); err != nil {
		return r, err
	}
	if r.Mode == "copy" && r.Fields.any() {
		e, err := StatFile(r.Ref)
		if err != nil {
			return r, err
		}
		r.refEntry = &e
	}
	return r, nil
}

// NextTimes works out the new dates for one file.
func NextTimes(e Entry, r Rule) (Times, []string, error) {
	out := e.Times
	var skipped []string
	if !r.Fields.any() {
		return out, skipped, nil
	}
	switch r.Mode {
	case "set":
		t, err := ParseTarget(r.Target)
		if err != nil {
			return out, skipped, err
		}
		if err := checkRange(t); err != nil {
			return out, skipped, err
		}
		if r.Fields.Mod {
			out.Mod = t
		}
		if r.Fields.Acc {
			out.Acc = t
		}
		if r.Fields.Cre {
			if out.HasCre {
				out.Cre = t
			} else {
				skipped = append(skipped, "created")
			}
		}
	case "now":
		t := time.Now().Truncate(time.Second)
		if r.Fields.Mod {
			out.Mod = t
		}
		if r.Fields.Acc {
			out.Acc = t
		}
		if r.Fields.Cre {
			if out.HasCre {
				out.Cre = t
			} else {
				skipped = append(skipped, "created")
			}
		}
	case "shift":
		d := time.Duration(r.ShiftMS) * time.Millisecond
		if r.Fields.Mod {
			out.Mod = out.Mod.Add(d)
			if err := checkRange(out.Mod); err != nil {
				return out, skipped, err
			}
		}
		if r.Fields.Acc {
			out.Acc = out.Acc.Add(d)
			if err := checkRange(out.Acc); err != nil {
				return out, skipped, err
			}
		}
		if r.Fields.Cre {
			if out.HasCre {
				out.Cre = out.Cre.Add(d)
				if err := checkRange(out.Cre); err != nil {
					return out, skipped, err
				}
			} else {
				skipped = append(skipped, "created")
			}
		}
	case "copy":
		ref := r.refEntry
		if ref == nil {
			e2, err := StatFile(r.Ref)
			if err != nil {
				return out, skipped, err
			}
			ref = &e2
		}
		if r.Fields.Mod {
			out.Mod = ref.Times.Mod
		}
		if r.Fields.Acc {
			out.Acc = ref.Times.Acc
		}
		if r.Fields.Cre {
			if out.HasCre && ref.Times.HasCre {
				out.Cre = ref.Times.Cre
			} else {
				skipped = append(skipped, "created")
			}
		}
	}
	return out, skipped, nil
}

func sameTime(a, b time.Time) bool {
	return a.Unix() == b.Unix()
}

func rowDiffers(r Row) bool {
	if !sameTime(r.Before.Mod, r.After.Mod) || !sameTime(r.Before.Acc, r.After.Acc) {
		return true
	}
	if r.Before.HasCre && r.After.HasCre && !sameTime(r.Before.Cre, r.After.Cre) {
		return true
	}
	return r.AttrBefore != r.AttrAfter
}

func entryFor(p string, info os.FileInfo) Entry {
	acc, cre, hasCre := readExtra(p, info)
	return Entry{
		Path:  p,
		Name:  info.Name(),
		Dir:   filepath.Dir(p),
		Size:  info.Size(),
		Times: Times{Mod: info.ModTime(), Acc: acc, Cre: cre, HasCre: hasCre},
		Attrs: readAttrs(p, info),
	}
}

// StatFile reads one file.
func StatFile(p string) (Entry, error) {
	info, err := os.Stat(p)
	if err != nil {
		return Entry{}, errors.New("that reference file could not be opened")
	}
	if info.IsDir() {
		return Entry{}, errors.New("the reference has to be a file, not a folder")
	}
	return entryFor(p, info), nil
}

// Scan lists the files under root that match the extension filter.
func Scan(root string, recursive bool, exts []string) ([]Entry, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil, errors.New("no folder or file chosen yet")
	}
	root = filepath.Clean(root)
	info, err := os.Stat(root)
	if err != nil {
		return nil, errors.New("that path could not be opened")
	}
	want := map[string]bool{}
	for _, e := range exts {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" {
			continue
		}
		if !strings.HasPrefix(e, ".") {
			e = "." + e
		}
		want[e] = true
	}
	keep := func(name string) bool {
		if len(want) == 0 {
			return true
		}
		return want[strings.ToLower(filepath.Ext(name))]
	}
	var out []Entry
	if !info.IsDir() {
		out = append(out, entryFor(root, info))
		return out, nil
	}
	if recursive {
		_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				switch d.Name() {
				case "$RECYCLE.BIN", "System Volume Information":
					return filepath.SkipDir
				}
				return nil
			}
			if !keep(d.Name()) {
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				return nil
			}
			out = append(out, entryFor(p, fi))
			return nil
		})
	} else {
		des, err := os.ReadDir(root)
		if err != nil {
			return nil, errors.New("that folder could not be read")
		}
		for _, d := range des {
			if d.IsDir() || !keep(d.Name()) {
				continue
			}
			fi, err := d.Info()
			if err != nil {
				continue
			}
			out = append(out, entryFor(filepath.Join(root, d.Name()), fi))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if a == b {
			return out[i].Path < out[j].Path
		}
		return a < b
	})
	if len(out) > maxFiles {
		out = out[:maxFiles]
	}
	return out, nil
}

// Preview works out every change without touching a single file.
func Preview(entries []Entry, r Rule) Result {
	res := Result{Files: len(entries), Rows: make([]Row, 0, len(entries))}
	prep, err := prepareRule(r)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	for _, e := range entries {
		row := Row{Path: e.Path, Name: e.Name, Dir: e.Dir, Size: e.Size,
			Before: e.Times, After: e.Times, AttrBefore: e.Attrs, AttrAfter: e.Attrs}
		if e.Error != "" {
			row.Error = e.Error
			res.Rows = append(res.Rows, row)
			continue
		}
		next, skipped, err := NextTimes(e, prep)
		if err != nil {
			row.Error = err.Error()
			res.Rows = append(res.Rows, row)
			continue
		}
		row.After = next
		row.Skipped = skipped
		if prep.AttrMode == "set" {
			row.AttrAfter = prep.Attrs
		}
		row.Change = rowDiffers(row)
		if row.Change {
			res.WillChange++
		}
		res.Rows = append(res.Rows, row)
	}
	return res
}

// JournalItem is what one file looked like before it was changed.
type JournalItem struct {
	Path  string `json:"path"`
	Times Times  `json:"times"`
	Attrs Attrs  `json:"attrs"`
}

// Journal is the undo file.
type Journal struct {
	When  time.Time     `json:"when"`
	Rule  Rule          `json:"rule"`
	Items []JournalItem `json:"items"`
}

func journalDir() string {
	d, err := os.UserConfigDir()
	if err != nil || d == "" {
		d = os.TempDir()
	}
	return filepath.Join(d, "StampIt", "undo")
}

func writeJournal(items []JournalItem, r Rule) (string, error) {
	dir := journalDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", errors.New("the undo file could not be saved, nothing was changed")
	}
	name := "undo-" + time.Now().Format("20060102-150405") + ".json"
	p := filepath.Join(dir, name)
	data, err := json.MarshalIndent(Journal{When: time.Now(), Rule: r, Items: items}, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		return "", errors.New("the undo file could not be saved, nothing was changed")
	}
	return p, nil
}

// Apply changes the files and returns what it did.
func Apply(entries []Entry, r Rule) Result {
	res := Preview(entries, r)
	if res.Error != "" {
		return res
	}
	var items []JournalItem
	for i := range res.Rows {
		if res.Rows[i].Error != "" || !res.Rows[i].Change {
			continue
		}
		items = append(items, JournalItem{Path: res.Rows[i].Path, Times: res.Rows[i].Before, Attrs: res.Rows[i].AttrBefore})
	}
	if len(items) == 0 {
		res.Note = "nothing to change"
		return res
	}
	jp, err := writeJournal(items, r)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	res.Journal = jp
	for i := range res.Rows {
		row := &res.Rows[i]
		if row.Error != "" || !row.Change {
			continue
		}
		if err := applyRow(*row); err != nil {
			row.Error = err.Error()
			continue
		}
		res.Done++
	}
	return res
}

func applyRow(row Row) error {
	f := Fields{
		Mod: !sameTime(row.Before.Mod, row.After.Mod),
		Acc: !sameTime(row.Before.Acc, row.After.Acc),
	}
	if row.Before.HasCre && row.After.HasCre {
		f.Cre = !sameTime(row.Before.Cre, row.After.Cre)
	}
	if f.Mod || f.Acc || f.Cre {
		if err := writeTimes(row.Path, row.After, f); err != nil {
			return err
		}
	}
	if row.AttrBefore != row.AttrAfter {
		if err := writeAttrs(row.Path, row.AttrAfter); err != nil {
			return err
		}
	}
	return nil
}

// UndoResult is what the undo button reports.
type UndoResult struct {
	Restored int      `json:"restored"`
	Failed   []string `json:"failed,omitempty"`
	Journal  string   `json:"journal"`
	When     string   `json:"when"`
	Error    string   `json:"error,omitempty"`
}

// LatestJournal returns the newest undo file, if there is one.
func LatestJournal() string {
	files, err := os.ReadDir(journalDir())
	if err != nil {
		return ""
	}
	best := ""
	for _, f := range files {
		if f.IsDir() || !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		if f.Name() > best {
			best = f.Name()
		}
	}
	if best == "" {
		return ""
	}
	return filepath.Join(journalDir(), best)
}

// Undo puts back the dates and attributes saved in a journal file.
func Undo(path string) UndoResult {
	out := UndoResult{Journal: path}
	if strings.EqualFold(strings.TrimSpace(path), "last") || strings.TrimSpace(path) == "" {
		path = LatestJournal()
		out.Journal = path
	}
	if path == "" {
		out.Error = "there is no earlier change to undo"
		return out
	}
	data, err := os.ReadFile(path)
	if err != nil {
		out.Error = "that undo file could not be opened"
		return out
	}
	var j Journal
	if err := json.Unmarshal(data, &j); err != nil {
		out.Error = "that undo file could not be read"
		return out
	}
	out.When = j.When.Format(layout)
	for _, it := range j.Items {
		f := Fields{Mod: true, Acc: true, Cre: it.Times.HasCre}
		if err := writeTimes(it.Path, it.Times, f); err != nil {
			out.Failed = append(out.Failed, fmt.Sprintf("%s: %v", filepath.Base(it.Path), err))
			continue
		}
		if err := writeAttrs(it.Path, it.Attrs); err != nil {
			out.Failed = append(out.Failed, fmt.Sprintf("%s: %v", filepath.Base(it.Path), err))
			continue
		}
		out.Restored++
	}
	return out
}
