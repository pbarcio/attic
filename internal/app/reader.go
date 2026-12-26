package app

import (
	"bytes"
	"cmp"
	"compress/flate"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/pbarcio/attic/internal/text"
)

// The reader goes through the files, one after the other and when nothing else is to do, and writes down what is in them: so
// that a bill is found by what is on it. Text and office files it reads itself. PDFs are opened by a program of their own
// (pdftotext), and pages that are only pictures are read by another one (tesseract), each locked in like the one for the small
// pictures. What it finds is in text.db.
type reader struct {
	db   *sql.DB
	dir  string        // for what comes and goes while a page is read
	wake chan struct{} // there may be something new
	one  sync.Mutex    // one file at a time

	mu   sync.Mutex
	pass map[string]time.Time // files that couldn't be opened just now, and when
	rest time.Time            // too little memory for pictures: not before then
	now  string               // the kind of what is being read
}

// How far it is with a file.
const (
	readAll   = 0
	readPart  = 1 // there are pages in it that are only pictures
	readNever = 2 // it is damaged, or locked with a password
)

const (
	scansNone     = "none"
	scansPDF      = "pdf"
	scansPictures = "all"
	scanPages     = 300  // of one file
	scanSide      = 2600 // the longer side of a page in points: enough for small print
	atOnce        = 1000 // files in one list
	scanLetters   = 30   // a page with fewer isn't written, but a picture
)

// readingSet is what the owner has set.
type readingSet struct {
	Scans string   `json:"scans"`
	Langs []string `json:"langs"`
}

func (a *App) reading() readingSet {
	r := readingSet{Scans: scansPictures, Langs: []string{"eng"}}
	if s, _ := a.setting("reading"); s != "" {
		json.Unmarshal([]byte(s), &r)
	}
	if a.cfg.Demo {
		r.Scans = scansNone // it would take one stranger to keep the whole machine busy
	}
	return r
}

// tessdata is where the languages are.
var tessdata = env("TESSDATA_DIR", "/usr/share/tessdata")

func languages() (out []string) {
	all, _ := filepath.Glob(filepath.Join(tessdata, "*.traineddata"))
	for _, f := range all {
		if n := strings.TrimSuffix(filepath.Base(f), ".traineddata"); n != "osd" && n != "equ" {
			out = append(out, n)
		}
	}
	return out
}

func has(programs ...string) bool {
	for _, p := range programs {
		if _, err := exec.LookPath(p); err != nil {
			return false
		}
	}
	return true
}

func canScan() bool {
	return has("tesseract", "pdftoppm", "vipsthumbnail") && len(languages()) > 0
}

// quiet tells the cage that nobody is waiting for the answer.
const quiet = "ATTIC_QUIET"

func (r *reader) poke() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// ReadFiles reads what is new, until stop is closed.
func (a *App) ReadFiles(stop <-chan struct{}) {
	ctx, end := context.WithCancel(context.Background())
	defer end()
	go func() { <-stop; end() }()
	r := &a.reader
	r.poke()
	late := time.NewTicker(10 * time.Minute)
	defer late.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.wake:
		case <-late.C:
		}
		select { // more may be on the way
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
		if err := a.readFiles(ctx); err != nil && ctx.Err() == nil {
			a.log.Printf("reading the files: %v", err)
		}
	}
}

// readFiles is one round: first what is quickly read, and then page by page what takes long. That it leaves when something new has come.
func (a *App) readFiles(ctx context.Context) error {
	r := &a.reader
	r.one.Lock()
	defer r.one.Unlock()
	defer r.set("")
	set, tried := a.reading(), map[string]bool{}
	for _, deep := range []bool{false, true} {
		if deep && (set.Scans == scansNone || !canScan()) {
			return nil
		}
		for {
			list, err := a.unreadFiles(set, deep, atOnce, tried)
			if err != nil {
				return err
			}
			for _, f := range list {
				if !deep {
					tried[f.id()] = true
				}
				if err := ctx.Err(); err != nil {
					return err
				}
				if deep {
					if len(r.wake) > 0 {
						return nil
					}
					if !r.roomy(set) {
						return nil
					}
				}
				began := time.Now()
				if err := a.readFile(ctx, set, f, deep); err != nil {
					return err
				}
				if !deep { // the other programs step back by themselves; here half of the time is for whoever is using Attic
					time.Sleep(min(time.Since(began), 200*time.Millisecond))
				}
			}
			if len(list) < atOnce {
				break
			}
		}
		if !deep {
			// whatever isn't there any more; after the new ones, because something that was moved is new in one place and gone in the other
			if _, err := r.db.Exec("DELETE FROM texts WHERE id IN (SELECT t.id FROM texts t LEFT JOIN attic.files f ON f.space = t.space AND f.path = t.path WHERE f.path IS NULL)"); err != nil {
				return err
			}
		}
	}
	return nil
}

type unreadFile struct {
	space, path, name string
	size, time, added int64
	kind              string
	twin              bool // there is another one of the same size from the same second
}

func (f unreadFile) id() string { return fmt.Sprint(f.space, "\n", f.path, "\n", f.size, "\n", f.time) }

// unreadFiles are the ones nobody has read yet, the newest first. deep: only the ones with pictures in them, otherwise only the
// others, and pictures that may just have been moved.
func (a *App) unreadFiles(set readingSet, deep bool, most int, tried map[string]bool) (out []unreadFile, err error) {
	langs := strings.Join(set.Langs, "+")
	rows, err := a.reader.db.Query(`SELECT f.space, f.path, f.name, f.size, f.mtime, f.added, coalesce(t.size = f.size AND t.mtime = f.mtime, 0), coalesce(t.state, 0), t.id IS NULL AND EXISTS (SELECT 1 FROM texts x WHERE x.size = f.size AND x.mtime = f.mtime)
		FROM attic.files f LEFT JOIN texts t ON t.space = f.space AND t.path = f.path
		WHERE f.folder = 0 AND f.size > 0 AND (t.id IS NULL OR t.size <> f.size OR t.mtime <> f.mtime OR t.state = ? OR (t.langs <> '' AND t.langs <> ?))`, readPart, langs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cut := func() {
		slices.SortFunc(out, func(a, b unreadFile) int { return cmp.Compare(b.added, a.added) })
		out = out[:min(len(out), most)]
	}
	pdf := has("pdftotext")
	for rows.Next() {
		var f unreadFile
		var known bool
		var state int
		if err := rows.Scan(&f.space, &f.path, &f.name, &f.size, &f.time, &f.added, &known, &state, &f.twin); err != nil {
			return nil, err
		}
		if f.kind = text.Kind(f.name); f.kind == text.None || f.kind == text.PDF && !pdf || strings.HasSuffix(strings.ToLower(f.name), ".md") && f.size <= pageMax { // pages have a search of their own
			continue
		}
		slow := f.kind == text.Picture && (deep || !f.twin) || known
		if slow != deep || deep && f.kind == text.Picture && set.Scans != scansPictures || tried[f.id()] || a.reader.passed(f) {
			continue
		}
		if out = append(out, f); len(out) >= 4*most {
			cut()
		}
	}
	cut()
	return out, rows.Err()
}

// passed says that it couldn't be opened a moment ago.
func (r *reader) passed(f unreadFile) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	at, ok := r.pass[f.id()]
	return ok && time.Since(at) < time.Hour
}

func (r *reader) set(kind string) {
	r.mu.Lock()
	r.now = kind
	r.mu.Unlock()
}

// readFile reads one and writes down what is in it. The error is one of the database: whatever is wrong with the file isn't one.
func (a *App) readFile(ctx context.Context, set readingSet, f unreadFile, deep bool) error {
	r := &a.reader
	r.set(f.kind)
	pass := func(err error) error {
		if !errors.Is(err, fs.ErrNotExist) {
			a.log.Printf("reading a %s file: %v", path.Ext(f.name), err)
		}
		r.mu.Lock()
		if len(r.pass) > 10000 {
			clear(r.pass)
		}
		r.pass[f.id()] = time.Now()
		r.mu.Unlock()
		return nil
	}
	s, err := a.disk.Space(f.space)
	if err != nil {
		return pass(err)
	}
	in, _, err := s.Read(f.path)
	if err != nil {
		return pass(err)
	}
	defer in.Close()
	print, err := printOf(in, f.size)
	if err != nil {
		return pass(err)
	}
	// it may only have been moved, and a hundred pages needn't be read again
	if done, err := r.same(f, print, set); done || err != nil {
		return err
	}
	t := found{state: readAll}
	switch {
	case f.kind == text.PDF:
		t, err = a.readPDF(ctx, in, set, deep)
	case f.kind == text.Picture && !deep:
		return nil // it wasn't the same one after all
	case f.kind == text.Picture:
		t, err = a.readPicture(ctx, in, set)
	default:
		t.body, err = readHere(f, in)
	}
	if ctx.Err() != nil { // Attic is ending: next time
		return ctx.Err()
	}
	if errors.Is(err, text.ErrDamaged) {
		t, err = found{state: readNever, langs: t.langs}, nil
	}
	if err != nil {
		return pass(err)
	}
	return r.keep(f, print, t)
}

type found struct {
	body, langs  string // langs: with which languages pictures were read; "" if none were
	state, pages int
}

// readHere is for what needs no other program. A mistake in it isn't the end of Attic.
func readHere(f unreadFile, in io.ReaderAt) (s string, err error) {
	defer func() {
		if x := recover(); x != nil {
			s, err = "", text.ErrDamaged
		}
	}()
	return text.Read(f.kind, f.name, in, f.size)
}

// printOf tells files apart without reading all of them.
func printOf(f io.ReaderAt, size int64) (string, error) {
	const bit = 64 << 10
	h := sha256.New()
	fmt.Fprintln(h, size)
	for _, at := range []int64{0, max(0, size-bit)} {
		if _, err := io.Copy(h, io.NewSectionReader(f, at, bit)); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:16]), nil
}

// same finds what is already known about the same file in another place.
func (r *reader) same(f unreadFile, print string, set readingSet) (bool, error) {
	var t found
	var body []byte
	err := r.db.QueryRow("SELECT t.state, t.langs, t.pages, b.body FROM texts t JOIN bodies b ON b.id = t.id WHERE size = ? AND mtime = ? AND print = ? AND NOT (space = ? AND path = ?) AND state = ? AND (langs = '' OR langs = ?) LIMIT 1",
		f.size, f.time, print, f.space, f.path, readAll, strings.Join(set.Langs, "+")).Scan(&t.state, &t.langs, &t.pages, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if t.body, err = unpress(body); err != nil {
		return false, nil
	}
	return true, r.keep(f, print, t)
}

func press(s string) []byte {
	var b bytes.Buffer
	z, _ := flate.NewWriter(&b, flate.BestSpeed)
	io.WriteString(z, s)
	z.Close()
	return b.Bytes()
}

func unpress(b []byte) (string, error) {
	s, err := io.ReadAll(io.LimitReader(flate.NewReader(bytes.NewReader(b)), 2*text.Max))
	return string(s), err
}

func (r *reader) keep(f unreadFile, print string, t found) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("DELETE FROM texts WHERE space = ? AND path = ?", f.space, f.path); err != nil {
		return err
	}
	var id int64
	if err := tx.QueryRow("INSERT INTO texts (space, path, size, mtime, print, state, langs, pages) VALUES (?, ?, ?, ?, ?, ?, ?, ?) RETURNING id", f.space, f.path, f.size, f.time, print, t.state, t.langs, t.pages).Scan(&id); err != nil {
		return err
	}
	if _, err := tx.Exec("INSERT INTO bodies (id, body) VALUES (?, ?)", id, press(t.body)); err != nil {
		return err
	}
	if t.body != "" {
		if _, err := tx.Exec("INSERT INTO words (rowid, name, body) VALUES (?, ?, ?)", id, f.name, t.body); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ---- the programs

// some is a place for what a program says, but not for all of it.
type some struct {
	bytes.Buffer
	most int
}

var errMuch = errors.New("that is enough")

func (s *some) Write(b []byte) (int, error) {
	if s.Len()+len(b) > s.most {
		n, _ := s.Buffer.Write(b[:max(0, s.most-s.Len())])
		return n, errMuch
	}
	return s.Buffer.Write(b)
}

// run lets another program read a file, locked in and behind everything else that wants to work.
func (r *reader) run(ctx context.Context, in *os.File, out io.Writer, program string, args ...string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if program, err = exec.LookPath(program); err != nil {
		return err
	}
	if _, err := in.Seek(0, io.SeekStart); err != nil {
		return err
	}
	end, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(end, self, append([]string{"cage", r.dir, program}, args...)...)
	said := &some{most: 1 << 10}
	cmd.Stdin, cmd.Stdout, cmd.Stderr, cmd.Dir = in, out, said, r.dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + r.dir, "TMPDIR=" + r.dir, "TESSDATA_PREFIX=" + tessdata, "OMP_THREAD_LIMIT=1", "VIPS_CONCURRENCY=1", "VIPS_DISC_THRESHOLD=48m", "VIPS_BLOCK_UNTRUSTED=1", quiet + "=1"}
	err = cmd.Run()
	var failed *exec.ExitError
	if errors.As(err, &failed) { // it has started, and didn't like the file
		return fmt.Errorf("%w: %v %.200s", text.ErrDamaged, err, bytes.TrimSpace(said.Bytes()))
	}
	return err
}

func (a *App) readPDF(ctx context.Context, in *os.File, set readingSet, deep bool) (t found, err error) {
	r := &a.reader
	out := &some{most: 2 * text.Max}
	err = r.run(ctx, in, out, "pdftotext", "-enc", "UTF-8", "-", "-")
	if out.Len() >= out.most {
		err = nil // a very long one: this much of it is read
	}
	if err != nil {
		return t, err
	}
	pages := strings.Split(out.String(), "\f")
	if len(pages) > 1 {
		pages = pages[:len(pages)-1] // there is one after the last, too
	}
	t.pages = len(pages)
	for i, p := range pages {
		if pages[i] = text.Clean(p); written(pages[i]) >= scanLetters || i >= scanPages {
			continue
		}
		if !deep {
			t.state = readPart
			continue
		}
		n := strconv.Itoa(i + 1)
		seen, err := r.scan(ctx, set, 60, func(pic *os.File) error {
			return r.run(ctx, in, pic, "pdftoppm", "-gray", "-scale-to", strconv.Itoa(scanSide), "-f", n, "-l", n, "-singlefile", "-")
		})
		if err != nil && (ctx.Err() != nil || !errors.Is(err, text.ErrDamaged)) {
			return t, err
		}
		if written(seen) > written(pages[i]) {
			pages[i] = seen
		}
		t.langs = strings.Join(set.Langs, "+")
	}
	t.body = strings.Join(pages, "\f")
	if len(t.body) > text.Max {
		t.body = strings.ToValidUTF8(t.body[:text.Max], "")
	}
	return t, nil
}

func (a *App) readPicture(ctx context.Context, in *os.File, set readingSet) (t found, err error) {
	t.langs = strings.Join(set.Langs, "+")
	t.body, err = a.reader.scan(ctx, set, 75, func(pic *os.File) error {
		a.thumbs.one.Lock() // two large photos at once would be too much
		defer a.thumbs.one.Unlock()
		return a.reader.run(ctx, in, pic, "vipsthumbnail", "stdin", "--size", fmt.Sprintf("%dx%d>", scanSide, scanSide), "--rotate", "-o", ".png[compression=1,strip]")
	})
	if written(t.body) < 6 { // branches, bricks and hair look like a letter now and then
		t.body = ""
	}
	return t, err
}

func written(s string) (n int) {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			n++
		}
	}
	return n
}

// scan reads the words in a picture that show makes. sure: how sure it has to be of a word, of 100.
func (r *reader) scan(ctx context.Context, set readingSet, sure float64, show func(*os.File) error) (string, error) {
	pic, err := os.CreateTemp(r.dir, "page-*") // open already: the programs themselves can't open any file for writing
	if err != nil {
		return "", err
	}
	os.Remove(pic.Name())
	defer pic.Close()
	if err := show(pic); err != nil {
		return "", err
	}
	out := &some{most: 4 << 20}
	if err := r.run(ctx, pic, out, "tesseract", "stdin", "stdout", "-l", strings.Join(set.Langs, "+"), "--psm", "3", "tsv"); err != nil {
		return "", err
	}
	return seenWords(out.String(), sure), nil
}

// seenWords puts the words together that it was sure of. The table has one in each row: where it is (page, block, paragraph, line, word), how sure, and the word.
func seenWords(table string, sure float64) string {
	var b strings.Builder
	last := ""
	for l := range strings.Lines(table) {
		c := strings.Split(strings.TrimRight(l, "\r\n"), "\t")
		if len(c) != 12 || c[0] != "5" {
			continue
		}
		if n, err := strconv.ParseFloat(c[10], 64); err != nil || n < sure || written(c[11]) == 0 {
			continue
		}
		if at := strings.Join(c[1:5], " "); at != last {
			b.WriteByte('\n')
			last = at
		} else {
			b.WriteByte(' ')
		}
		b.WriteString(c[11])
	}
	return text.Clean(b.String())
}

// roomy says whether there is memory for reading pictures. If not, it is tried again later: nothing else shall suffer.
func (r *reader) roomy(set readingSet) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if time.Now().Before(r.rest) {
		return false
	}
	if spareMemory() < int64(80+25*len(set.Langs))<<20 {
		r.rest = time.Now().Add(10 * time.Minute)
		return false
	}
	return true
}

// spareMemory is what the machine has left, or what this container may still take, whichever is less.
func spareMemory() int64 {
	spare := int64(1) << 50
	number := func(file, key string) (int64, bool) {
		b, err := os.ReadFile(file)
		if err != nil {
			return 0, false
		}
		for l := range strings.Lines(string(b)) {
			f := strings.Fields(l)
			if key == "" && len(f) == 1 {
				n, err := strconv.ParseInt(f[0], 10, 64)
				return n, err == nil
			} else if len(f) >= 2 && f[0] == key {
				n, err := strconv.ParseInt(f[1], 10, 64)
				return n, err == nil
			}
		}
		return 0, false
	}
	if n, ok := number("/proc/meminfo", "MemAvailable:"); ok {
		spare = n << 10
	}
	for _, g := range [][4]string{{"/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory.current", "/sys/fs/cgroup/memory.stat", "inactive_file"},
		{"/sys/fs/cgroup/memory/memory.limit_in_bytes", "/sys/fs/cgroup/memory/memory.usage_in_bytes", "/sys/fs/cgroup/memory/memory.stat", "total_inactive_file"}} {
		most, ok1 := number(g[0], "")
		used, ok2 := number(g[1], "")
		if !ok1 || !ok2 {
			continue
		}
		files, _ := number(g[2], g[3]) // read from the disk before, and given back at once
		spare = min(spare, most-used+files)
	}
	return spare
}

// ---- asking

// inFiles are the files in which the words are.
func (c *call) inFiles(words []string) ([]map[string]any, error) {
	out := []map[string]any{}
	if len(words) == 0 || len(words) > 10 {
		return out, nil
	}
	mine, args := c.sees("t", false)
	rows, err := c.a.reader.db.Query(`SELECT t.space, t.path, t.size, t.mtime, b.body FROM words JOIN texts t ON t.id = words.rowid JOIN bodies b ON b.id = t.id
		WHERE words MATCH ? AND `+mine+` AND EXISTS (SELECT 1 FROM attic.files f WHERE f.space = t.space AND f.path = t.path) ORDER BY bm25(words, 2.0, 1.0) LIMIT 60`, append([]any{everyWord(words)}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() && len(out) < 30 {
		var key, p string
		var size, at int64
		var body []byte
		if err := rows.Scan(&key, &p, &size, &at, &body); err != nil {
			return nil, err
		}
		s, err := unpress(body)
		if err != nil {
			continue
		}
		bit, pg := text.Find(s, words, fold)
		if bit == "" { // it is only in the name, and by that it is found anyway
			continue
		}
		space, at1 := c.named(key, p)
		one := map[string]any{"space": space, "path": at1, "name": path.Base(p), "size": size, "time": at, "text": bit}
		if pg > 0 {
			one["page"] = pg
		}
		if g := c.through(key, p); g != nil && c.theirs(key) != nil {
			one["by"], one["look"], one["root"] = g.by, !g.change, g.is(p)
		}
		out = append(out, one)
	}
	return out, rows.Err()
}

// asking takes the words out of what somebody has typed, as the index knows them.
func asking(q string) (out []string) {
	for _, w := range strings.FieldsFunc(fold(q), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.Is(unicode.M, r) }) {
		if w != "" {
			out = append(out, w)
		}
	}
	return out
}

// everyWord is a question for the index: every word, or the beginning of one. There are only letters and digits in it, so nothing in it means anything.
func everyWord(words []string) string { return `"` + strings.Join(words, `"* "`) + `"*` }

// text is what is written in one file, as far as the reader has come.
func (c *call) text() error {
	s, p, err := c.where(c.query("space"), c.query("path"))
	if err != nil {
		return err
	}
	e, err := s.Stat(p)
	if err != nil {
		return err
	} else if e.Dir {
		return no(400, "folder")
	}
	out := map[string]any{"text": "", "state": "never"}
	kind := text.Kind(e.Name)
	if kind == text.None {
		return c.json(out)
	}
	var state, pages int
	var langs string
	var body []byte
	err = c.a.reader.db.QueryRow("SELECT t.state, t.langs, t.pages, b.body FROM texts t JOIN bodies b ON b.id = t.id WHERE space = ? AND path = ? AND size = ? AND mtime = ?", s.Key, p, e.Size, e.Time.Unix()).Scan(&state, &langs, &pages, &body)
	set := c.a.reading()
	soon := func() string {
		if (kind == text.Picture && set.Scans != scansPictures || state == readPart && set.Scans == scansNone) || kind == text.PDF && !has("pdftotext") || (kind == text.Picture || state == readPart) && !canScan() {
			return "never"
		}
		return "soon"
	}
	if errors.Is(err, sql.ErrNoRows) {
		out["state"] = soon()
		return c.json(out)
	} else if err != nil {
		return err
	}
	if out["text"], err = unpress(body); err != nil {
		return err
	}
	switch state {
	case readAll:
		out["state"] = "read"
	case readPart:
		out["state"] = soon()
	}
	if pages > 0 {
		out["pages"] = pages
	}
	if langs != "" && state == readAll {
		out["seen"] = true
	}
	return c.json(out)
}

// readingNow is how far the reader is, for the owner.
func (a *App) readingNow() (map[string]any, error) {
	set := a.reading()
	var known, size int64
	if err := a.reader.db.QueryRow("SELECT (SELECT count(*) FROM texts WHERE state <> ?), (SELECT page_count * page_size FROM pragma_page_count, pragma_page_size)", readNever).Scan(&known, &size); err != nil {
		return nil, err
	}
	quick, err := a.unreadFiles(set, false, 1<<30, nil)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"files": known, "bytes": size, "left": len(quick), "scans": set.Scans, "langs": set.Langs, "all": languages(), "can": canScan() && !a.cfg.Demo}
	if set.Scans != scansNone && canScan() {
		slow, err := a.unreadFiles(set, true, 1<<30, nil)
		if err != nil {
			return nil, err
		}
		out["scansLeft"] = len(slow)
	}
	a.reader.mu.Lock()
	out["rests"] = time.Now().Before(a.reader.rest)
	a.reader.mu.Unlock()
	return out, nil
}

func (c *call) readingSet() error {
	var q readingSet
	if err := c.read(&q); err != nil {
		return err
	}
	have := languages()
	if !slices.Contains([]string{scansNone, scansPDF, scansPictures}, q.Scans) || len(q.Langs) == 0 || len(q.Langs) > 4 || slices.ContainsFunc(q.Langs, func(l string) bool { return !slices.Contains(have, l) }) {
		return no(400, "question")
	}
	slices.Sort(q.Langs)
	q.Langs = slices.Compact(q.Langs)
	b, _ := json.Marshal(q)
	if err := c.a.settingSet("reading", string(b)); err != nil {
		return err
	}
	c.a.reader.poke()
	return nil
}
