package main

import (
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed index.html
var indexHTML []byte

const idleLimit = 60 * time.Minute

func main() {
	in := flag.String("in", "", "file or folder to work on; runs without opening a window")
	recursive := flag.Bool("recursive", true, "include subfolders")
	exts := flag.String("ext", "", "only these extensions, comma separated (empty means every file)")
	mode := flag.String("mode", "set", "set, shift or now")
	setTo := flag.String("set", "", "the date and time to stamp, for example \"2026-01-01 10:00:00\"")
	shiftBy := flag.String("shift", "", "move the dates by this much, for example -48h or 90m or 720h")
	fieldsFlag := flag.String("fields", "modified", "which dates to change: modified, accessed, created")
	attrsFlag := flag.String("attrs", "", "attributes to set, for example read-only,hidden (empty keeps them)")
	undoFile := flag.String("undo", "", "put back the dates saved in an undo file, or \"last\"")
	dry := flag.Bool("dry-run", false, "show what would change without touching anything")
	jsonOut := flag.String("json", "", "write the result to this file and exit")
	port := flag.Int("port", 0, "port for the window (0 picks a free one)")
	noBrowser := flag.Bool("no-browser", false, "do not open the browser on start")
	flag.Parse()

	if *undoFile != "" {
		res := Undo(*undoFile)
		if res.Error != "" {
			fmt.Fprintln(os.Stderr, "StampIt:", res.Error)
			os.Exit(1)
		}
		fmt.Printf("put back %d files from %s\n", res.Restored, res.Journal)
		for _, f := range res.Failed {
			fmt.Println("  could not restore:", f)
		}
		return
	}

	if *in != "" {
		fields, err := parseFields(*fieldsFlag)
		if err != nil {
			fail(err)
		}
		attrs, attrMode, err := parseAttrs(*attrsFlag)
		if err != nil {
			fail(err)
		}
		rule := Rule{Mode: *mode, Target: *setTo, Fields: fields, AttrMode: attrMode, Attrs: attrs}
		if *shiftBy != "" {
			d, err := time.ParseDuration(*shiftBy)
			if err != nil {
				fail(fmt.Errorf("the shift has to look like 90m, 48h or -720h"))
			}
			rule.ShiftMS = d.Milliseconds()
			if rule.Mode == "set" && *setTo == "" {
				rule.Mode = "shift"
			}
		}
		if *attrsFlag != "" && attrMode == "" {
			rule.AttrMode = "set"
		}
		entries, err := Scan(*in, *recursive, splitList(*exts))
		if err != nil {
			fail(err)
		}
		if len(entries) == 0 {
			fmt.Println("no files matched")
			return
		}
		var res Result
		if *dry {
			res = Preview(entries, rule)
		} else {
			res = Apply(entries, rule)
		}
		if *jsonOut != "" {
			data, _ := json.MarshalIndent(res, "", "  ")
			if err := os.WriteFile(*jsonOut, data, 0o644); err != nil {
				fail(err)
			}
			fmt.Printf("%d files read, %d changed, report written to %s\n", res.Files, res.Done, *jsonOut)
			return
		}
		printResult(res, *dry)
		if res.Error != "" {
			os.Exit(1)
		}
		return
	}

	start := ""
	if args := flag.Args(); len(args) > 0 {
		start = args[0]
	}
	if err := serve(*port, *noBrowser, start); err != nil {
		fmt.Fprintln(os.Stderr, "StampIt could not start:", err)
		os.Exit(1)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "StampIt:", err)
	os.Exit(1)
}

func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func parseFields(s string) (Fields, error) {
	var f Fields
	for _, part := range splitList(s) {
		switch strings.ToLower(part) {
		case "modified", "mod", "m":
			f.Mod = true
		case "accessed", "access", "acc", "a":
			f.Acc = true
		case "created", "creation", "cre", "c":
			f.Cre = true
		case "all":
			f.Mod, f.Acc, f.Cre = true, true, true
		default:
			return f, fmt.Errorf("%q is not one of modified, accessed or created", part)
		}
	}
	return f, nil
}

func parseAttrs(s string) (Attrs, string, error) {
	var a Attrs
	list := splitList(s)
	if len(list) == 0 {
		return a, "keep", nil
	}
	for _, part := range list {
		switch strings.ToLower(part) {
		case "read-only", "readonly", "read only", "ro":
			a.ReadOnly = true
		case "hidden":
			a.Hidden = true
		case "system":
			a.System = true
		case "archive":
			a.Archive = true
		case "normal", "none":
			return Attrs{}, "set", nil
		default:
			return a, "", fmt.Errorf("%q is not one of read-only, hidden, system or archive", part)
		}
	}
	return a, "set", nil
}

func printResult(res Result, dry bool) {
	if res.Error != "" {
		fmt.Println("StampIt:", res.Error)
		return
	}
	shown := 0
	for _, row := range res.Rows {
		if !row.Change && row.Error == "" {
			continue
		}
		if shown >= 40 {
			fmt.Printf("  ... and %d more\n", res.WillChange-shown)
			break
		}
		shown++
		if row.Error != "" {
			fmt.Printf("  %-40s %s\n", row.Name, row.Error)
			continue
		}
		parts := []string{}
		if !sameTime(row.Before.Mod, row.After.Mod) {
			parts = append(parts, row.Before.Mod.Format(layout)+" -> "+row.After.Mod.Format(layout))
		}
		if row.Before.HasCre && row.After.HasCre && !sameTime(row.Before.Cre, row.After.Cre) {
			parts = append(parts, "created "+row.After.Cre.Format(layout))
		}
		if !sameTime(row.Before.Acc, row.After.Acc) {
			parts = append(parts, "accessed "+row.After.Acc.Format(layout))
		}
		if row.AttrBefore != row.AttrAfter {
			parts = append(parts, "attributes "+row.AttrAfter.Text())
		}
		fmt.Printf("  %-40s %s\n", row.Name, strings.Join(parts, ", "))
	}
	if dry {
		fmt.Printf("%d files read, %d would change.\n", res.Files, res.WillChange)
		return
	}
	fmt.Printf("%d files read, %d changed.\n", res.Files, res.Done)
	if res.Journal != "" {
		fmt.Println("undo file:", res.Journal)
	}
}

type server struct {
	mu   sync.Mutex
	last time.Time
}

func (s *server) touch() {
	s.mu.Lock()
	s.last = time.Now()
	s.mu.Unlock()
}

func (s *server) idleFor() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Since(s.last)
}

type jobRequest struct {
	Path      string   `json:"path"`
	Recursive bool     `json:"recursive"`
	Exts      []string `json:"exts"`
	Rule      Rule     `json:"rule"`
}

func serve(port int, noBrowser bool, startPath string) error {
	hideConsole()

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil && port != 0 {
		return err
	}
	if err != nil {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return err
		}
	}
	url := "http://" + ln.Addr().String() + "/"

	srv := &server{last: time.Now()}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		srv.touch()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(indexHTML)
	})

	mux.HandleFunc("/api/startup", func(w http.ResponseWriter, r *http.Request) {
		srv.touch()
		writeJSON(w, map[string]any{
			"root":      startPath,
			"platform":  runtime.GOOS,
			"journal":   LatestJournal(),
			"hasCreate": runtime.GOOS == "windows",
		})
	})

	mux.HandleFunc("/api/scan", func(w http.ResponseWriter, r *http.Request) {
		srv.touch()
		var req jobRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		entries, err := Scan(req.Path, req.Recursive, req.Exts)
		if err != nil {
			writeJSON(w, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, map[string]any{"files": len(entries), "entries": entries})
	})

	mux.HandleFunc("/api/preview", func(w http.ResponseWriter, r *http.Request) {
		srv.touch()
		var req jobRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		entries, err := Scan(req.Path, req.Recursive, req.Exts)
		if err != nil {
			writeJSON(w, Result{Error: err.Error()})
			return
		}
		writeJSON(w, Preview(entries, req.Rule))
	})

	mux.HandleFunc("/api/apply", func(w http.ResponseWriter, r *http.Request) {
		srv.touch()
		var req jobRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		entries, err := Scan(req.Path, req.Recursive, req.Exts)
		if err != nil {
			writeJSON(w, Result{Error: err.Error()})
			return
		}
		writeJSON(w, Apply(entries, req.Rule))
	})

	mux.HandleFunc("/api/undo", func(w http.ResponseWriter, r *http.Request) {
		srv.touch()
		var req struct {
			Journal string `json:"journal"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		writeJSON(w, Undo(req.Journal))
	})

	mux.HandleFunc("/api/browse", func(w http.ResponseWriter, r *http.Request) {
		srv.touch()
		var req struct {
			Kind string `json:"kind"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		if req.Kind == "file" {
			p, err := pickFile()
			if err != nil {
				writeJSON(w, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, map[string]any{"path": p})
			return
		}
		p, err := pickFolder()
		if err != nil {
			writeJSON(w, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, map[string]any{"path": p})
	})

	mux.HandleFunc("/api/quit", func(w http.ResponseWriter, r *http.Request) {
		srv.touch()
		w.Write([]byte(`{"ok":true}`))
		go func() {
			time.Sleep(300 * time.Millisecond)
			os.Exit(0)
		}()
	})

	httpSrv := &http.Server{Handler: mux}
	go func() {
		for range time.Tick(time.Minute) {
			if srv.idleFor() > idleLimit {
				os.Exit(0)
			}
		}
	}()

	fmt.Println("StampIt is running at", url)
	fmt.Println("Close the tab when you are done; the app stops on its own after a while.")
	if !noBrowser {
		openBrowser(url)
	}
	return httpSrv.Serve(ln)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(v)
}

func openBrowser(url string) {
	if runtime.GOOS == "windows" {
		openURLWindows(url)
		return
	}
	for _, name := range []string{"xdg-open", "open"} {
		if _, err := exec.LookPath(name); err == nil {
			exec.Command(name, url).Start()
			return
		}
	}
	fmt.Println("open this address in your browser:", url)
}
