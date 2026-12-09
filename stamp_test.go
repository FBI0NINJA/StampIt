package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func mkFile(t *testing.T, dir, name string, mod time.Time) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, mod, mod); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestParseTarget(t *testing.T) {
	good := map[string]string{
		"2026-01-31T14:30":    "2026-01-31 14:30:00",
		"2026-01-31T14:30:05": "2026-01-31 14:30:05",
		"2026-01-31 14:30":    "2026-01-31 14:30:00",
		"2026-01-31":          "2026-01-31 00:00:00",
	}
	for in, want := range good {
		got, err := ParseTarget(in)
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if got.Format(layout) != want {
			t.Fatalf("%s gave %s, wanted %s", in, got.Format(layout), want)
		}
	}
	for _, bad := range []string{"", "tomorrow", "2026-13-01", "31/01/2026"} {
		if _, err := ParseTarget(bad); err == nil {
			t.Fatalf("%q should not have been accepted", bad)
		}
	}
}

func TestCheckRule(t *testing.T) {
	if err := CheckRule(Rule{Mode: "set", Target: "2026-01-01 10:00", Fields: Fields{Mod: true}}); err != nil {
		t.Fatal(err)
	}
	if err := CheckRule(Rule{Mode: "set", Target: "", Fields: Fields{Mod: true}}); err == nil {
		t.Fatal("empty date should fail")
	}
	if err := CheckRule(Rule{Mode: "shift", ShiftMS: 0, Fields: Fields{Mod: true}}); err == nil {
		t.Fatal("zero shift should fail")
	}
	if err := CheckRule(Rule{Mode: "set", Target: "1500-01-01 00:00", Fields: Fields{Mod: true}}); err == nil {
		t.Fatal("1500 should be out of range")
	}
	if err := CheckRule(Rule{Mode: "copy", Fields: Fields{Mod: true}}); err == nil {
		t.Fatal("copy without a reference should fail")
	}
	if err := CheckRule(Rule{Mode: "set", Target: "2026-01-01 10:00"}); err == nil {
		t.Fatal("no fields and no attributes should fail")
	}
	if err := CheckRule(Rule{Mode: "set", Target: "2026-01-01 10:00", AttrMode: "set", Attrs: Attrs{Hidden: true}}); err != nil {
		t.Fatal(err)
	}
}

func TestScanFilters(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	mkFile(t, dir, "a.txt", now)
	mkFile(t, dir, "b.JPG", now)
	mkFile(t, dir, "c.log", now)
	os.MkdirAll(filepath.Join(dir, "sub"), 0o755)
	mkFile(t, filepath.Join(dir, "sub"), "d.txt", now)

	all, err := Scan(dir, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 {
		t.Fatalf("wanted 3 files in the folder, got %d", len(all))
	}
	rec, err := Scan(dir, true, []string{"txt"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rec) != 2 {
		t.Fatalf("wanted 2 txt files including the subfolder, got %d", len(rec))
	}
	if _, err := Scan(filepath.Join(dir, "nope"), true, nil); err == nil {
		t.Fatal("a missing folder should fail")
	}
}

func TestNextTimesSetAndShift(t *testing.T) {
	e := Entry{Times: Times{Mod: time.Date(2024, 3, 1, 9, 0, 0, 0, time.Local), Acc: time.Date(2024, 3, 1, 9, 0, 0, 0, time.Local)}}
	r := Rule{Mode: "set", Target: "2026-01-31 14:30:00", Fields: Fields{Mod: true}}
	got, _, err := NextTimes(e, r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Mod.Format(layout) != "2026-01-31 14:30:00" {
		t.Fatalf("modified not set: %s", got.Mod.Format(layout))
	}
	if got.Acc.Format(layout) != "2024-03-01 09:00:00" {
		t.Fatalf("accessed should not have moved: %s", got.Acc.Format(layout))
	}

	r = Rule{Mode: "shift", ShiftMS: -48 * 3600 * 1000, Fields: Fields{Mod: true, Acc: true}}
	got, _, err = NextTimes(e, r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Mod.Format(layout) != "2024-02-28 09:00:00" {
		t.Fatalf("shift back two days gave %s", got.Mod.Format(layout))
	}
	if got.Acc.Format(layout) != "2024-02-28 09:00:00" {
		t.Fatalf("accessed should shift too: %s", got.Acc.Format(layout))
	}
}

func TestNextTimesCopyAndCreated(t *testing.T) {
	dir := t.TempDir()
	ref := mkFile(t, dir, "ref.txt", time.Date(2020, 5, 4, 12, 0, 0, 0, time.Local))
	e := Entry{Path: mkFile(t, dir, "x.txt", time.Now()), Times: Times{Mod: time.Now(), HasCre: false}}
	r := Rule{Mode: "copy", Ref: ref, Fields: Fields{Mod: true, Cre: true}}
	got, skipped, err := NextTimes(e, r)
	if err != nil {
		t.Fatal(err)
	}
	if got.Mod.Format(layout) != "2020-05-04 12:00:00" {
		t.Fatalf("copy gave %s", got.Mod.Format(layout))
	}
	if len(skipped) != 1 || skipped[0] != "created" {
		t.Fatalf("created should be reported as skipped here, got %v", skipped)
	}
}

func TestApplyAndUndo(t *testing.T) {
	dir := t.TempDir()
	before := time.Date(2019, 8, 7, 6, 5, 4, 0, time.Local)
	p := mkFile(t, dir, "photo.jpg", before)
	entries, err := Scan(dir, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := Rule{Mode: "set", Target: "2026-02-02 02:02:02", Fields: Fields{Mod: true, Acc: true}}
	res := Apply(entries, r)
	if res.Error != "" {
		t.Fatal(res.Error)
	}
	if res.Done != 1 {
		t.Fatalf("wanted 1 file changed, got %d", res.Done)
	}
	if res.Journal == "" {
		t.Fatal("no undo file was written")
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if info.ModTime().Format(layout) != "2026-02-02 02:02:02" {
		t.Fatalf("date not changed: %s", info.ModTime().Format(layout))
	}

	undo := Undo(res.Journal)
	if undo.Error != "" {
		t.Fatal(undo.Error)
	}
	if undo.Restored != 1 {
		t.Fatalf("wanted 1 file put back, got %d", undo.Restored)
	}
	info, err = os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if diff := info.ModTime().Sub(before); diff > time.Second || diff < -time.Second {
		t.Fatalf("date not put back: %s", info.ModTime().Format(layout))
	}
}

func TestApplySkipsUnchanged(t *testing.T) {
	dir := t.TempDir()
	p := mkFile(t, dir, "same.txt", time.Date(2025, 1, 1, 1, 1, 1, 0, time.Local))
	info, _ := os.Stat(p)
	entries, _ := Scan(dir, true, nil)
	r := Rule{Mode: "set", Target: "2025-01-01 01:01:01", Fields: Fields{Mod: true}}
	res := Apply(entries, r)
	if res.Error != "" {
		t.Fatal(res.Error)
	}
	if res.Done != 0 || res.Journal != "" {
		t.Fatalf("nothing should have changed, got done=%d journal=%q", res.Done, res.Journal)
	}
	_ = info
}

func TestUndoMissingJournal(t *testing.T) {
	res := Undo(filepath.Join(t.TempDir(), "nothing.json"))
	if res.Error == "" {
		t.Fatal("a missing undo file should report an error")
	}
}

func TestParseFieldsAndAttrs(t *testing.T) {
	f, err := parseFields("modified,created")
	if err != nil || !f.Mod || !f.Cre || f.Acc {
		t.Fatalf("bad field parse: %v %+v", err, f)
	}
	if _, err := parseFields("size"); err == nil {
		t.Fatal("size is not a date field")
	}
	a, mode, err := parseAttrs("read-only,hidden")
	if err != nil || mode != "set" || !a.ReadOnly || !a.Hidden || a.System {
		t.Fatalf("bad attribute parse: %v %s %+v", err, mode, a)
	}
	if _, mode, err := parseAttrs(""); err != nil || mode != "keep" {
		t.Fatalf("empty attributes should keep them: %v %s", err, mode)
	}
}

func TestWriteAttrsReadOnly(t *testing.T) {
	dir := t.TempDir()
	p := mkFile(t, dir, "ro.txt", time.Now())
	if err := writeAttrs(p, Attrs{ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(p)
	if !readAttrs(p, info).ReadOnly {
		t.Fatal("read-only was not set")
	}
	if err := writeAttrs(p, Attrs{}); err != nil {
		t.Fatal(err)
	}
	info, _ = os.Stat(p)
	if readAttrs(p, info).ReadOnly {
		t.Fatal("read-only was not cleared")
	}
}
