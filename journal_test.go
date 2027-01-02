package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

// journalSince returns the events recorded after seq from, oldest first.
func journalSince(t *testing.T, st *store, from int64) []event {
	t.Helper()
	p, err := st.eventsAfter(from, 10000, eventFilter{})
	if err != nil {
		t.Fatal(err)
	}
	return p.Events
}

// journalNames is "name/source" for each event.
func journalNames(evs []event) string {
	var out []string
	for _, e := range evs {
		out = append(out, e.Event+"/"+e.Source)
	}
	return strings.Join(out, " ")
}

func TestEventCatalogue(t *testing.T) {
	if len(eventNames) != 57 || len(eventKinds) != 57 {
		t.Fatalf("%d noms, %d entrées", len(eventNames), len(eventKinds))
	}
	for _, name := range eventNames {
		k, ok := eventKinds[name]
		if !ok || k.Label == "" || k.Symbol == "" || utf8.RuneCountInString(k.Label) > 20 {
			t.Errorf("%s : %+v", name, k)
		}
		if _, ok := levelRanks[k.Level]; !ok {
			t.Errorf("%s : niveau %q", name, k.Level)
		}
		if r, _ := utf8.DecodeRuneInString(eventTitle(name)); unicode.IsLower(r) {
			t.Errorf("%s : titre sans majuscule %q", name, eventTitle(name))
		}
		for _, r := range k.Symbol {
			for _, e := range emojiRanges {
				if r >= e[0] && r <= e[1] {
					t.Errorf("%s : symbole %q affichable en emoji (2 colonnes, mange l'espace)", name, k.Symbol)
				}
			}
		}
	}
}

// emojiRanges are the Emoji=Yes code points of U+2000–U+2BFF (Unicode 16
// emoji-data.txt): a terminal may draw them as 2-column color emoji.
var emojiRanges = [][2]rune{
	{0x203C, 0x203C}, {0x2049, 0x2049}, {0x2122, 0x2122}, {0x2139, 0x2139},
	{0x2194, 0x2199}, {0x21A9, 0x21AA}, {0x231A, 0x231B}, {0x2328, 0x2328},
	{0x23CF, 0x23CF}, {0x23E9, 0x23F3}, {0x23F8, 0x23FA}, {0x24C2, 0x24C2},
	{0x25AA, 0x25AB}, {0x25B6, 0x25B6}, {0x25C0, 0x25C0}, {0x25FB, 0x25FE},
	{0x2600, 0x2604}, {0x260E, 0x260E}, {0x2611, 0x2611}, {0x2614, 0x2615},
	{0x2618, 0x2618}, {0x261D, 0x261D}, {0x2620, 0x2620}, {0x2622, 0x2623},
	{0x2626, 0x2626}, {0x262A, 0x262A}, {0x262E, 0x262F}, {0x2638, 0x263A},
	{0x2640, 0x2640}, {0x2642, 0x2642}, {0x2648, 0x2653}, {0x265F, 0x2660},
	{0x2663, 0x2663}, {0x2665, 0x2666}, {0x2668, 0x2668}, {0x267B, 0x267B},
	{0x267E, 0x267F}, {0x2692, 0x2697}, {0x2699, 0x2699}, {0x269B, 0x269C},
	{0x26A0, 0x26A1}, {0x26A7, 0x26A7}, {0x26AA, 0x26AB}, {0x26B0, 0x26B1},
	{0x26BD, 0x26BE}, {0x26C4, 0x26C5}, {0x26C8, 0x26C8}, {0x26CE, 0x26CF},
	{0x26D1, 0x26D1}, {0x26D3, 0x26D4}, {0x26E9, 0x26EA}, {0x26F0, 0x26F5},
	{0x26F7, 0x26FA}, {0x26FD, 0x26FD}, {0x2702, 0x2702}, {0x2705, 0x2705},
	{0x2708, 0x270D}, {0x270F, 0x270F}, {0x2712, 0x2712}, {0x2714, 0x2714},
	{0x2716, 0x2716}, {0x271D, 0x271D}, {0x2721, 0x2721}, {0x2728, 0x2728},
	{0x2733, 0x2734}, {0x2744, 0x2744}, {0x2747, 0x2747}, {0x274C, 0x274C},
	{0x274E, 0x274E}, {0x2753, 0x2755}, {0x2757, 0x2757}, {0x2763, 0x2764},
	{0x2795, 0x2797}, {0x27A1, 0x27A1}, {0x27B0, 0x27B0}, {0x27BF, 0x27BF},
	{0x2934, 0x2935}, {0x2B05, 0x2B07}, {0x2B1B, 0x2B1C}, {0x2B50, 0x2B50},
	{0x2B55, 0x2B55},
}

func TestJournalAtomic(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	count := func(table string) (n int) {
		st.db.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n)
		return n
	}
	// The event fails: the SMS is not queued either (FR-002).
	if _, err := st.db.Exec(`CREATE TRIGGER no_event BEFORE INSERT ON event BEGIN SELECT RAISE(ABORT, 'refus'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.enqueue("+687000001", "texte", "gsm7", 1, low, st.now().Add(time.Hour)); err == nil {
		t.Fatal("mise en file acceptée sans événement")
	}
	if count("sms") != 0 || count("event") != 0 {
		t.Fatalf("%d SMS, %d événements", count("sms"), count("event"))
	}
	st.db.Exec(`DROP TRIGGER no_event`)
	// And the other way round: the change fails, no event.
	m := enqueue(t, st, "+687000001", low)
	st.db.Exec(`CREATE TRIGGER no_update BEFORE UPDATE ON sms BEGIN SELECT RAISE(ABORT, 'refus'); END`)
	if _, err := st.cancel(m.ID); err == nil {
		t.Fatal("annulation acceptée")
	}
	if evs := journalSince(t, st, 0); journalNames(evs) != "enqueued/cli" {
		t.Errorf("journal : %s", journalNames(evs))
	}
}

func TestJournalSeq(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	var last int64
	for range 3 {
		ev, err := st.record(event{Event: "started"})
		if err != nil || ev.Seq <= last || ev.Level != "info" || ev.Source != sourceCLI || ev.Queue != "default" {
			t.Fatalf("%+v %v", ev, err)
		}
		last = ev.Seq
	}
	// Emptied, the table never gives a seq again (AUTOINCREMENT).
	st.db.Exec(`DELETE FROM event`)
	if ev, _ := st.record(event{Event: "stopped"}); ev.Seq != last+1 {
		t.Errorf("seq %d après %d", ev.Seq, last)
	}
	if _, err := st.record(event{Event: "inconnu"}); err == nil {
		t.Error("nom hors catalogue accepté")
	}
}

func TestJournalCause(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	ev, err := st.record(event{Event: "inbox_failed", Cause: "numéro +687000002 refusé par AA:BB:CC:DD:EE:FF " +
		strings.Repeat("x", 300)})
	if err != nil {
		t.Fatal(err)
	}
	evs := journalSince(t, st, 0)
	got := evs[0].Cause
	if got != ev.Cause || strings.Contains(got, "687000002") || strings.Contains(got, "DD:EE:FF") ||
		utf8.RuneCountInString(got) != maxCause || !strings.HasSuffix(got, "…") || evs[0].Level != "warn" {
		t.Errorf("cause %q", got)
	}
}

func TestJournalRead(t *testing.T) {
	e := newTestEnv(t)
	st := e.open()
	a := enqueue(t, st, "+687000001", low)
	e.clock.add(time.Minute)
	b := enqueue(t, st, "+687000002", high)
	st.db.Exec(`UPDATE sms SET state = 'sending' WHERE id = ?`, a.ID)
	st.with(sourceConsole).finish(a.ID, stateRejected, "refusé")
	e.clock.add(time.Minute)
	st.with(sourceAPI).replay(a.ID, nil, st.now().Add(time.Hour))
	st.recordConnectFailure(b.ID, "hors de portée", "2s")
	// enqueued a, enqueued b, rejected a, replayed a→c, enqueued c, connect_failed b

	all, _ := st.events(eventFilter{})
	if len(all) != 6 || all[0].Event != "connect_failed" || all[5].ID != a.ID {
		t.Fatalf("plus récents d'abord : %s", journalNames(all))
	}
	check := func(f eventFilter, want string) {
		t.Helper()
		got, err := st.events(f)
		slices.Reverse(got)
		if err != nil || journalNames(got) != want {
			t.Errorf("%+v : %s %v", f, journalNames(got), err)
		}
	}
	check(eventFilter{SMS: a.ID}, "enqueued/cli rejected/console replayed/api")
	check(eventFilter{Level: "warn"}, "rejected/console connect_failed/cli")
	check(eventFilter{Names: []string{"enqueued"}, Limit: 2}, "enqueued/cli enqueued/api")
	check(eventFilter{Sources: []string{sourceAPI, sourceConsole}}, "rejected/console replayed/api enqueued/api")
	check(eventFilter{Since: st.now()}, "replayed/api enqueued/api connect_failed/cli")
	check(eventFilter{Until: st.now().Add(-time.Second)}, "enqueued/cli enqueued/cli rejected/console")
	check(eventFilter{Received: 1}, "")

	// Pages without gap nor duplicate; the cursor passes filtered events.
	var seen []int64
	cursor := int64(0)
	for range 10 {
		p, err := st.eventsAfter(cursor, 2, eventFilter{Names: []string{"enqueued"}})
		if err != nil || p.Missed {
			t.Fatal(p, err)
		}
		for _, ev := range p.Events {
			seen = append(seen, ev.Seq)
		}
		cursor = p.LastSeq
		if !p.More {
			break
		}
	}
	if fmt.Sprint(seen) != "[1 2 5]" || cursor != 6 {
		t.Errorf("pages %v, curseur %d", seen, cursor)
	}
	if p, _ := st.eventsAfter(-1, 2, eventFilter{}); len(p.Events) != 2 || p.Events[0].Seq != 5 || p.LastSeq != 6 || p.More {
		t.Errorf("derniers : %+v", p)
	}
	st.db.Exec(`DELETE FROM event WHERE seq <= 3`)
	if p, _ := st.eventsAfter(1, 10, eventFilter{}); !p.Missed || len(p.Events) != 3 {
		t.Errorf("trou non signalé : %+v", p)
	}
	if p, _ := st.eventsAfter(3, 10, eventFilter{}); p.Missed {
		t.Error("trou signalé à tort")
	}
}

// TestJournalActions checks SC-001 (each action, each origin, exactly the
// expected events) and SC-004 (no personal data in the journal).
func TestJournalActions(t *testing.T) {
	e := newTestEnv(t)
	addressBook(e)
	st := e.open()
	last := func() int64 {
		seq, err := st.lastSeq()
		if err != nil {
			t.Fatal(err)
		}
		return seq
	}
	step := func(name, want string, fn func()) {
		t.Helper()
		from := last()
		fn()
		if got := journalNames(journalSince(t, st, from)); got != want {
			t.Errorf("%s : %q, attendu %q", name, got, want)
		}
	}
	deadline := st.now().Add(time.Hour)
	secret := "texte-secret-journal"
	var one, two queuedSMS
	step("envoi", "enqueued/api", func() {
		one, _ = st.with(sourceAPI).enqueue("+687000005", secret, "gsm7", 1, low, deadline)
	})
	step("groupe", "enqueued/cli enqueued/cli enqueued/cli", func() {
		list, err := st.enqueueAll([]recipient{{Alias: "michele", Number: "+687000001"}, {Alias: "zoe", Number: "+687000003"},
			{Alias: "lea", Number: "+687000004"}}, "famille", secret, "gsm7", 1, high, deadline)
		if err != nil {
			t.Fatal(err)
		}
		two = list[0]
	})
	step("annulation", "cancelled/console", func() { st.with(sourceConsole).cancel(two.ID) })
	step("priorité", "priority_changed/console", func() { st.with(sourceConsole).setPriority(one.ID, urgent) })
	step("connexion", "connect_failed/serve", func() {
		st.with(sourceServe).recordConnectFailure(one.ID, "appareil AA:BB:CC:DD:EE:FF absent", "1s")
	})
	step("envoi refusé", "rejected/serve", func() {
		srv := st.with(sourceServe)
		m, ok, err := srv.claimNext("AA:BB:CC:DD:EE:FF")
		if err != nil || !ok || m.ID != one.ID {
			t.Fatal(m, ok, err)
		}
		srv.finish(m.ID, stateRejected, "refusé pour +687000005")
	})
	step("rejeu", "replayed/console enqueued/console", func() { st.with(sourceConsole).replay(one.ID, nil, deadline) })
	step("effacement", "deleted/cli", func() { st.deleteSMS([]int64{one.ID}) })
	step("démo", "enqueued/demo", func() { st.with(sourceDemo).enqueue("+687000002", secret, "gsm7", 1, low, deadline) })
	step("purge", "queue_purged/cli", func() {
		target, _ := st.purgeTargets(false)
		st.purgeQueue(target, false)
	})
	var stop int64
	step("relève", "sms_received/serve sms_received/serve", func() {
		srv := st.with(sourceServe)
		srv.insertReceived("AA:BB:CC:DD:EE:FF", "h1", "+687000001", st.now(), secret)
		stop, _, _ = srv.insertReceived("AA:BB:CC:DD:EE:FF", "h2", "+687000001", st.now(), "STOP")
		srv.insertReceived("AA:BB:CC:DD:EE:FF", "h2", "+687000001", st.now(), "STOP") // already fetched
	})
	step("désinscription", "opt_out_applied/console", func() {
		st.with(sourceConsole).applyStop(stop)
		st.with(sourceConsole).applyStop(stop) // already applied
	})
	step("purge des reçus", "inbox_purged/cli", func() { st.purgeReceived(time.Time{}) })

	rows, err := st.db.Query(`SELECT * FROM event`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		rows.Scan(ptrs...)
		line := fmt.Sprint(vals...)
		for _, bad := range []string{"687000", secret, "STOP", "michele", "Michèle", "zoe", "famille", "DD:EE:FF"} {
			if strings.Contains(line, bad) {
				t.Errorf("%q dans le journal : %s", bad, line)
			}
		}
	}
}

// TestMigrationEventBackfill checks that the finished SMS of a version 5
// database get their outcome in the journal, once.
func TestMigrationEventBackfill(t *testing.T) {
	e := newTestEnv(t)
	all := migrations
	migrations = all[:5]
	st := e.open()
	now := e.clock.now()
	sent := finishedAt(t, st, stateSent, urgent, now.Add(-2*time.Hour))
	st.db.Exec(`UPDATE sms SET last_error = 'ancienne erreur' WHERE id = ?`, sent)
	rej := finishedAt(t, st, stateRejected, high, now.Add(-time.Hour))
	st.db.Exec(`UPDATE sms SET last_error = 'refusé par +687000009' WHERE id = ?`, rej)
	enqueue(t, st, "+687000001", low)
	st.Close()
	migrations = all
	st = e.open()
	st = e.open() // no duplicate
	evs := journalSince(t, st, 0)
	if journalNames(evs) != "sent/backfill rejected/backfill" {
		t.Fatalf("reprise : %s", journalNames(evs))
	}
	if evs[0].ID != sent || evs[0].Cause != "" || evs[0].Priority != "urgent" || !evs[0].Time.Equal(now.Add(-2*time.Hour)) {
		t.Errorf("envoyé : %+v", evs[0])
	}
	if evs[1].ID != rej || evs[1].Level != "warn" || evs[1].Priority != "high" || strings.Contains(evs[1].Cause, "687000009") {
		t.Errorf("rejeté : %+v", evs[1])
	}
}

// journalBounds returns the count, the smallest and the largest seq.
func journalBounds(t *testing.T, st *store) (n, lo, hi int64) {
	t.Helper()
	if err := st.db.QueryRow(`SELECT count(*), coalesce(min(seq), 0), coalesce(max(seq), 0) FROM event`).
		Scan(&n, &lo, &hi); err != nil {
		t.Fatal(err)
	}
	return n, lo, hi
}

func TestJournalCleanup(t *testing.T) {
	e := newTestEnv(t)
	st, err := openStore(e.db, e.clock.now, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	start := e.clock.now()
	old := enqueue(t, st, "+687000001", low)
	if _, err := st.cancel(old.ID); err != nil {
		t.Fatal(err)
	}
	e.clock.add(time.Hour)
	rec := func() event {
		t.Helper()
		ev, err := st.record(event{Event: "phone_back"})
		if err != nil {
			t.Fatal(err)
		}
		return ev
	}
	ahead := rec()
	e.clock.add(-time.Hour) // the clock went back: an older event after a newer one
	behind := rec()
	e.clock.add(24*time.Hour + 30*time.Minute)
	recent := rec()

	// Cutoff between behind and ahead: the prefix goes up to behind, ahead included.
	if err := st.cleanup(); err != nil {
		t.Fatal(err)
	}
	if _, err := st.get(old.ID); err == nil {
		t.Error("SMS terminé gardé au-delà de la conservation")
	}
	got := journalSince(t, st, 0)
	if len(got) != 2 || got[0].Seq != recent.Seq || got[1].Event != "history_pruned" ||
		got[1].Count != 1 || got[1].Events != int(behind.Seq) || ahead.Seq > behind.Seq {
		t.Fatalf("après nettoyage : %+v", got)
	}
	if got[1].Source != sourceCLI || !got[1].Time.After(start) {
		t.Errorf("history_pruned : %+v", got[1])
	}

	// Nothing to erase: no event.
	last, _ := st.lastSeq()
	if err := st.cleanup(); err != nil {
		t.Fatal(err)
	}
	if n, _ := st.lastSeq(); n != last {
		t.Errorf("nettoyage sans effacement consigné : %d → %d", last, n)
	}
}

// SC-007: hourly cleanups over three days with a one-day retention keep no
// event older than a day plus a cycle, and no gap.
func TestJournalRetentionSC007(t *testing.T) {
	e := newTestEnv(t)
	st, err := openStore(e.db, e.clock.now, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for range 72 {
		for range 5 {
			e.clock.add(12 * time.Minute)
			if _, err := st.record(event{Event: "phone_back"}); err != nil {
				t.Fatal(err)
			}
		}
		if err := st.cleanup(); err != nil {
			t.Fatal(err)
		}
	}
	var oldest string
	if err := st.db.QueryRow(`SELECT min(at) FROM event`).Scan(&oldest); err != nil {
		t.Fatal(err)
	}
	limit := ts(e.clock.now().Add(-25 * time.Hour))
	if oldest < limit {
		t.Errorf("événement du %s gardé (limite %s)", oldest, limit)
	}
	if n, lo, hi := journalBounds(t, st); n != hi-lo+1 {
		t.Errorf("trou dans le journal : %d événements de %d à %d", n, lo, hi)
	}
}
