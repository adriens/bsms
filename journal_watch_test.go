package main

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"
)

// TestJournalWriterProcess is not a test: relaunched by the others, it writes
// events into BSMS_JOURNAL_DB from another process.
func TestJournalWriterProcess(t *testing.T) {
	path := os.Getenv("BSMS_JOURNAL_DB")
	if path == "" {
		t.Skip("sous-processus seulement")
	}
	n, _ := strconv.Atoi(os.Getenv("BSMS_JOURNAL_N"))
	st, err := openStore(path, time.Now, 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for range n {
		if _, err := st.with(sourceAPI).record(event{Event: "started"}); err != nil {
			t.Fatal(err)
		}
	}
	if os.Getenv("BSMS_JOURNAL_CHECKPOINT") != "" {
		st.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
		st.with(sourceAPI).record(event{Event: "stopped"})
	}
}

// writeFromProcess runs the test binary as a second process writing n events.
func writeFromProcess(t *testing.T, path string, n int, checkpoint bool) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestJournalWriterProcess$")
	cmd.Env = append(os.Environ(), "BSMS_JOURNAL_DB="+path, "BSMS_JOURNAL_N="+strconv.Itoa(n))
	if checkpoint {
		cmd.Env = append(cmd.Env, "BSMS_JOURNAL_CHECKPOINT=1")
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return cmd
}

// nextWithin waits for the next events of fl, at most d.
func nextWithin(t *testing.T, fl *journalFollower, d time.Duration) ([]event, time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	start := time.Now()
	evs, err := fl.next(ctx)
	if err != nil {
		t.Fatalf("après %v : %v", time.Since(start), err)
	}
	return evs, time.Since(start)
}

func TestFollowerBell(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	fl := st.follow(context.Background(), 0, eventFilter{})
	defer fl.Close()
	fl.watch = nil // the bell alone
	fl.every = time.Hour
	go func() {
		time.Sleep(20 * time.Millisecond)
		st.with(sourceConsole).record(event{Event: "started"})
	}()
	evs, took := nextWithin(t, fl, 2*time.Second)
	if len(evs) != 1 || evs[0].Source != sourceConsole || took > 20*time.Millisecond+50*time.Millisecond {
		t.Errorf("%s en %v", journalNames(evs), took)
	}
}

func TestFollowerOtherProcess(t *testing.T) {
	if testing.Short() {
		t.Skip("sous-processus")
	}
	e := newTestEnv(t)
	st := e.open()
	fl := st.follow(context.Background(), 0, eventFilter{})
	defer fl.Close()
	if fl.watch == nil {
		t.Skip("inotify indisponible")
	}
	fl.every = time.Hour // inotify alone
	for _, checkpoint := range []bool{false, true} {
		cmd := writeFromProcess(t, e.db, 1, checkpoint)
		var got []event
		for len(got) < 1+map[bool]int{true: 1}[checkpoint] {
			evs, _ := nextWithin(t, fl, 2*time.Second)
			got = append(got, evs...)
		}
		if err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
		if got[0].Source != sourceAPI {
			t.Errorf("checkpoint %v : %s", checkpoint, journalNames(got))
		}
	}
}

func TestFollowerSafety(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	other := e.open() // another connection: no bell shared
	other.bell = newJournalBell()
	fl := st.follow(context.Background(), 0, eventFilter{})
	defer fl.Close()
	fl.watch = nil
	fl.every = 100 * time.Millisecond
	go func() {
		time.Sleep(20 * time.Millisecond)
		other.record(event{Event: "started"})
	}()
	if evs, took := nextWithin(t, fl, 2*time.Second); len(evs) != 1 || took < 100*time.Millisecond || took > time.Second {
		t.Errorf("%d événements en %v", len(evs), took)
	}
}

// TestFollowerTwoWriters checks SC-002 and SC-003: 1 000 events written by
// two processes, read once each, in order, without gap.
func TestFollowerTwoWriters(t *testing.T) {
	if testing.Short() {
		t.Skip("sous-processus")
	}
	e := newTestEnv(t)
	st := e.open()
	fl := st.follow(context.Background(), 0, eventFilter{})
	defer fl.Close()
	cmd := writeFromProcess(t, e.db, 500, false)
	for range 500 {
		if _, err := st.record(event{Event: "started"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	var seqs []int64
	sources := map[string]int{}
	deadline := time.Now().Add(5 * time.Second)
	for len(seqs) < 1000 && time.Now().Before(deadline) {
		evs, _ := nextWithin(t, fl, 2*time.Second)
		for _, ev := range evs {
			seqs = append(seqs, ev.Seq)
			sources[ev.Source]++
		}
	}
	if len(seqs) != 1000 || sources[sourceAPI] != 500 || sources[sourceCLI] != 500 {
		t.Fatalf("%d événements, %v", len(seqs), sources)
	}
	for i, s := range seqs {
		if s != int64(i+1) {
			t.Fatalf("seq %d en position %d", s, i)
		}
	}
	if evs, _ := fl.drain(); len(evs) != 0 {
		t.Errorf("%d de trop", len(evs))
	}
}
