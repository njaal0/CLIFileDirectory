package fs

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/njaal0/CLIFileDirectory/internal/paths"
)

const (
	maxListed       = 200_000          // files and folders below the search root
	maxSearchBytes  = 10 * 1024 * 1024 // larger files are skipped
	maxReaders      = 8                // files read at the same time
	maxPerFile      = 20               // matches, so one file can't fill the list
	maxMatchText    = 200              // characters shown of a long line
	listPollDelay   = 2 * time.Millisecond
	searchReadAhead = 64 // files that can be ahead of the next one to deliver
)

// slowFile is how long results are held back to keep them in order.
var slowFile = time.Second // shorter in tests

// isOnline is replaced in tests, as only the system can make such files.
var isOnline = onlineOnly

// Match is a line with the text that was searched for.
type Match struct {
	Rel  string // path relative to the search root
	Line int    // from 1, as in ReadPreview
	// Text is the line without surrounding space and safe to show. A long one
	// is shortened around the match, with "…" where something was left out.
	Text string
	// Positions are the runes in Text that belong to the first match in the
	// line. Space that was trimmed away isn't included, so it can be empty.
	Positions []int
}

// SearchStatus describes how far a search has come.
type SearchStatus struct {
	Done       bool
	Truncated  bool // stopped at the limit, or there were too many files to list
	Unreadable int  // files and folders that couldn't be read
	Ignored    bool // something was left out because it's ignored
	Files      int  // text files searched
	Large      int  // files skipped because of their size
	Online     int  // files skipped because they would have to be downloaded
	Capped     int  // files with more matching lines than were returned
}

// Searcher looks for text in the files below a folder in the background.
// Results are collected with Drain, which never waits for the disk.
type Searcher struct {
	ctx  context.Context
	stop context.CancelFunc

	root   string
	needle []byte    // composed, and in lower case if case is ignored
	fold   [256]byte // how each ASCII character is compared
	lower  bool      // ignore case
	long   chan struct{}
	online func(os.FileInfo) bool // see onlineOnly

	mu      sync.Mutex
	pending []Match
	status  SearchStatus
}

// searchJob is one file. Its result is sent once and never blocks the reader.
type searchJob struct {
	rel    string
	result chan searchResult
}

type searchResult struct {
	matches    []Match
	searched   bool
	capped     bool
	large      bool
	online     bool
	unreadable bool
}

// StartSearch starts looking for query in the files below root, and stops after
// limit matching lines. The files are those StartFind lists, except symlinks.
//
// The query is plain text. Case is ignored unless it has an upper-case letter.
//
// Matches come in the order of StartFind, closest folders first, and then by
// line. Files that take more than a second to read are moved to the end, so
// that one on a dead network drive doesn't hold back the rest.
func StartSearch(root, query string, showHidden bool, limit int, ignored IgnoredFunc) *Searcher {
	s := &Searcher{root: root, long: make(chan struct{}, 1), online: isOnline}
	s.ctx, s.stop = context.WithCancel(context.Background())
	if query == "" || strings.Contains(query, "\n") { // no line has a line break
		s.stop()
		s.status.Done = true
		return s
	}
	query = paths.Compose(query)
	s.lower = strings.IndexFunc(query, unicode.IsUpper) < 0
	if s.lower {
		query = strings.ToLower(query)
	}
	s.needle = []byte(query)
	for i := range s.fold {
		s.fold[i] = byte(i)
		if s.lower && 'A' <= i && i <= 'Z' {
			s.fold[i] += 'a' - 'A'
		}
	}
	go s.run(showHidden, limit, ignored)
	return s
}

// Stop ends the search early.
func (s *Searcher) Stop() { s.stop() }

// Drain returns the matches since the last call. Once the status says Done,
// there is nothing more to come.
func (s *Searcher) Drain() ([]Match, SearchStatus) {
	s.mu.Lock()
	defer s.mu.Unlock()
	matches := s.pending
	s.pending = nil
	return matches, s.status
}

// run hands out files to readers, and puts what they find back in order.
func (s *Searcher) run(showHidden bool, limit int, ignored IgnoredFunc) {
	defer func() {
		s.stop()
		s.mu.Lock()
		s.status.Done = true
		s.mu.Unlock()
	}()

	jobs := make(chan searchJob)
	ordered := make(chan searchJob, searchReadAhead)
	go s.list(StartFind(s.root, showHidden, maxListed, ignored), jobs, ordered)
	for range min(max(runtime.GOMAXPROCS(0), 2), maxReaders) {
		go s.read(jobs)
	}

	var late []searchJob
	timer := time.NewTimer(slowFile)
	defer timer.Stop()
	for open := true; open; {
		var job searchJob
		select {
		case job, open = <-ordered:
		case <-s.ctx.Done():
			return
		}
		if !open {
			break
		}
		timer.Reset(slowFile)
		select {
		case r := <-job.result:
			if !s.deliver(r, &limit) {
				return
			}
		case <-timer.C:
			late = append(late, job)
		case <-s.ctx.Done():
			return
		}
	}
	for _, job := range late {
		select {
		case r := <-job.result:
			if !s.deliver(r, &limit) {
				return
			}
		case <-s.ctx.Done():
			return
		}
	}
}

// deliver adds a result to what Drain returns, and reports whether to go on.
func (s *Searcher) deliver(r searchResult, room *int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.searched {
		s.status.Files++
	}
	if r.capped {
		s.status.Capped++
	}
	if r.large {
		s.status.Large++
	}
	if r.online {
		s.status.Online++
	}
	if r.unreadable {
		s.status.Unreadable++
	}
	full := len(r.matches) > *room
	if full {
		r.matches = r.matches[:max(*room, 0)]
		s.status.Truncated = true
	}
	*room -= len(r.matches)
	s.pending = append(s.pending, r.matches...)
	return !full
}

// list passes on the files from finder.
func (s *Searcher) list(finder *Finder, jobs, ordered chan<- searchJob) {
	defer finder.Stop()
	defer close(jobs)
	defer close(ordered)
	unreadable := 0
	for {
		found, status := finder.Drain()
		s.mu.Lock()
		s.status.Unreadable += status.Unreadable - unreadable
		s.status.Ignored = status.Ignored
		s.status.Truncated = s.status.Truncated || status.Truncated
		s.mu.Unlock()
		unreadable = status.Unreadable

		for _, f := range found {
			if f.IsDir {
				continue
			}
			job := searchJob{f.Rel, make(chan searchResult, 1)}
			for _, to := range []chan<- searchJob{ordered, jobs} {
				select {
				case to <- job:
				case <-s.ctx.Done():
					return
				}
			}
		}
		if status.Done {
			return
		}
		if len(found) == 0 {
			select {
			case <-time.After(listPollDelay):
			case <-s.ctx.Done():
				return
			}
		}
	}
}

// read searches files until there are no more.
func (s *Searcher) read(jobs <-chan searchJob) {
	// Reused, as most files are much smaller.
	buf, folded := make([]byte, previewBytes), make([]byte, previewBytes)
	for job := range jobs {
		job.result <- s.searchFile(job.rel, buf, folded)
	}
}

// searchFile reads a file in pieces of whole lines.
func (s *Searcher) searchFile(rel string, buf, folded []byte) (r searchResult) {
	path := filepath.Join(s.root, rel)
	// Opening a pipe can block forever, so check what it is first.
	info, err := os.Lstat(path)
	if err == nil && !info.Mode().IsRegular() {
		return r
	}
	if err == nil && s.online(info) {
		r.online = true
		return r
	}
	if err == nil && info.Size() > maxSearchBytes {
		r.large = true
		return r
	}
	if err == nil && info.Size() == 0 {
		// Empty, or something like /proc/kmsg, where reading can block.
		r.searched = true
		return r
	}
	var f *os.File
	if err == nil {
		f, err = os.Open(path)
	}
	if err != nil {
		r.unreadable = !errors.Is(err, os.ErrNotExist) // or it was just deleted
		return r
	}
	defer f.Close()

	content := io.LimitReader(f, maxSearchBytes) // it may be growing
	have, line := 0, 1
	for first := true; s.ctx.Err() == nil; first = false {
		n, err := io.ReadFull(content, buf[have:])
		have += n
		end := err == io.EOF || err == io.ErrUnexpectedEOF
		if err != nil && !end {
			r.unreadable = true
			return r
		}
		if first {
			if isBinary(buf[:have]) {
				return r
			}
			r.searched = true
		}
		whole := have
		if !end {
			whole = bytes.LastIndexByte(buf[:have], '\n') + 1
		}
		if whole == 0 && !end {
			// A very long line. Only one file at a time may use this much memory.
			if len(buf) == previewBytes {
				select {
				case s.long <- struct{}{}:
					defer func() { <-s.long }()
				case <-s.ctx.Done():
					return r
				}
			}
			buf = append(buf, make([]byte, len(buf))...)
			folded = make([]byte, len(buf))
			continue
		}
		if s.searchLines(&r, rel, buf[:whole], folded[:whole], line); r.capped || end {
			return r
		}
		line += bytes.Count(buf[:whole], []byte{'\n'})
		have = copy(buf, buf[whole:have])
	}
	return r
}

// isBinary uses the same rules as ReadPreview, since a match in a file that
// can't be shown is of little use.
func isBinary(start []byte) bool {
	if bytes.IndexByte(start, 0) >= 0 {
		return true
	}
	// The last character may be cut in half.
	for i := 0; i < utf8.UTFMax-1 && len(start) > 0 && !utf8.Valid(start); i++ {
		start = start[:len(start)-1]
	}
	return !utf8.Valid(start)
}

// searchLines adds the matches in text, which starts at the given line number.
// folded is scratch space of the same size.
func (s *Searcher) searchLines(r *searchResult, rel string, text, folded []byte, line int) {
	var bits byte
	for i, c := range text {
		bits |= c
		folded[i] = s.fold[c]
	}
	if bits >= utf8.RuneSelf {
		// Slower, so only done when needed. It can move bytes around, but text
		// and folded still have the same lines, and the same runes in each.
		text = []byte(paths.Compose(string(text)))
		folded = text
		if s.lower {
			folded = bytes.ToLower(text)
		}
	}
	for {
		at := bytes.Index(folded, s.needle)
		if at < 0 {
			return
		}
		if len(r.matches) == maxPerFile {
			r.capped = true
			return
		}
		start := bytes.LastIndexByte(folded[:at], '\n') + 1
		skipped := bytes.Count(folded[:start], []byte{'\n'})
		line += skipped
		for range skipped { // lower case can take more or fewer bytes
			text = text[bytes.IndexByte(text, '\n')+1:]
		}
		current, rest, _ := bytes.Cut(text, []byte{'\n'})
		m := Match{Rel: rel, Line: line}
		m.Text, m.Positions = excerpt(current, utf8.RuneCount(folded[start:at]), utf8.RuneCount(s.needle))
		r.matches = append(r.matches, m)

		_, folded, _ = bytes.Cut(folded[at:], []byte{'\n'})
		text = rest
		line++
	}
}

// excerpt prepares a line for showing. The match is count runes long and starts
// at rune number at. It also returns where the match is in the result.
func excerpt(line []byte, at, count int) (string, []int) {
	count = min(count, maxMatchText)
	from := runeOffset(line, at)
	to := from + runeOffset(line[from:], count)

	start := len(line) - len(bytes.TrimLeftFunc(line, unicode.IsSpace))
	end := start + len(bytes.TrimSpace(line))
	first, last := start, end
	if utf8.RuneCount(line[start:end]) > maxMatchText {
		// Most of the room goes after the match, so it's visible in a narrow list.
		before := from
		for range (maxMatchText - count) / 4 {
			_, size := utf8.DecodeLastRune(line[:before])
			before -= size
		}
		start = min(max(start, before), end)
		end = min(end, start+runeOffset(line[start:], maxMatchText))
	}

	var out []rune
	var positions []int
	if start > first {
		out = append(out, '…')
	}
	for i, r := range string(line[start:end]) {
		shown := []rune{r}
		if r == '\t' {
			shown = []rune("    ")
		} else if unicode.IsControl(r) {
			shown[0] = '·' // or it could be a command to the terminal
		}
		for _, r := range shown {
			if from <= start+i && start+i < to {
				positions = append(positions, len(out))
			}
			out = append(out, r)
		}
	}
	if end < last {
		out = append(out, '…')
	}
	return string(out), positions
}

// runeOffset returns where rune number n starts, or the length of b.
func runeOffset(b []byte, n int) int {
	offset := 0
	for ; n > 0 && offset < len(b); n-- {
		_, size := utf8.DecodeRune(b[offset:])
		offset += size
	}
	return offset
}
