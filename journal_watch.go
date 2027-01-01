package main

import (
	"context"
	"os"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// journalSafety is the re-read interval of a follower whatever happens,
// and its only wake-up without inotify (research R4).
const journalSafety = time.Second

// journalPage is the number of events read at each wake-up.
const journalPage = 500

// watchJournal signals each write by another process to the database at
// path: inotify on its directory, keeping only the database and its -wal
// file. Bursts are merged by the channel of capacity 1. It stops with ctx.
func watchJournal(ctx context.Context, path string) (<-chan struct{}, error) {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return nil, err
	}
	dir, base := filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	if _, err := unix.InotifyAddWatch(fd, dir,
		unix.IN_MODIFY|unix.IN_CREATE|unix.IN_MOVED_TO|unix.IN_CLOSE_WRITE); err != nil {
		unix.Close(fd)
		return nil, err
	}
	// A non-blocking descriptor goes through the runtime poller: Close
	// interrupts a pending Read.
	f := os.NewFile(uintptr(fd), "inotify")
	out := make(chan struct{}, 1)
	go func() {
		<-ctx.Done()
		f.Close()
	}()
	go func() {
		buf := make([]byte, 64*1024)
		for {
			n, err := f.Read(buf)
			if err != nil {
				return
			}
			if journalTouched(buf[:n], base) {
				select {
				case out <- struct{}{}:
				default:
				}
			}
		}
	}()
	return out, nil
}

// journalTouched tells whether the inotify events in buf name the database
// base or its -wal file.
func journalTouched(buf []byte, base string) bool {
	for off := 0; off+unix.SizeofInotifyEvent <= len(buf); {
		ev := (*unix.InotifyEvent)(unsafe.Pointer(&buf[off]))
		start := off + unix.SizeofInotifyEvent
		end := start + int(ev.Len)
		if end > len(buf) {
			return false
		}
		name := string(buf[start:end])
		for i := 0; i < len(name); i++ {
			if name[i] == 0 {
				name = name[:i]
				break
			}
		}
		if name == base || name == base+"-wal" {
			return true
		}
		off = end
	}
	return false
}

// journalFollower reads the journal after its cursor as events arrive,
// from this process (bell), from the others (inotify) or at least every
// second (data-model.md, Curseur de lecture). It never blocks a writer.
type journalFollower struct {
	st     *store
	cursor int64
	filter eventFilter
	bell   <-chan struct{}
	watch  <-chan struct{} // nil without inotify
	every  time.Duration
	stop   func()
}

// follow starts a follower after the event from (usually st.lastSeq()).
func (st *store) follow(ctx context.Context, from int64, f eventFilter) *journalFollower {
	wctx, cancel := context.WithCancel(ctx)
	bell, unsubscribe := st.bell.subscribe()
	fl := &journalFollower{st: st, cursor: from, filter: f, bell: bell, every: journalSafety}
	fl.stop = func() {
		cancel()
		unsubscribe()
	}
	if watch, err := watchJournal(wctx, st.path); err == nil {
		fl.watch = watch
	}
	return fl
}

// Close stops the follower's wake-ups.
func (fl *journalFollower) Close() { fl.stop() }

// read returns the next events after the cursor, without waiting.
func (fl *journalFollower) read() ([]event, bool, error) {
	p, err := fl.st.eventsAfter(fl.cursor, journalPage, fl.filter)
	if err != nil {
		return nil, false, err
	}
	fl.cursor = p.LastSeq
	return p.Events, p.More, nil
}

// next waits for new events and returns them in seq order; its error is a
// database error or ctx's.
func (fl *journalFollower) next(ctx context.Context) ([]event, error) {
	t := time.NewTimer(fl.every)
	defer t.Stop()
	for {
		evs, more, err := fl.read()
		if err != nil || len(evs) > 0 {
			return evs, err
		}
		if more {
			continue // a whole page filtered out
		}
		if !t.Stop() {
			select {
			case <-t.C:
			default:
			}
		}
		t.Reset(fl.every)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-fl.bell:
		case <-fl.watch:
		case <-t.C:
		}
	}
}

// drain returns all the events left after the cursor, without waiting.
func (fl *journalFollower) drain() ([]event, error) {
	var all []event
	for {
		evs, more, err := fl.read()
		all = append(all, evs...)
		if err != nil || !more {
			return all, err
		}
	}
}
