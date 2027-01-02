package main

import (
	"database/sql"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// demoSetting marks a demo database (research R2). It is not in
// knownSettings: bsms config can neither read nor set it.
const demoSetting = "demo"

const (
	demoUser     = "demo"
	demoPassword = "demo"
	demoPort     = 8090
)

var (
	errNotDemo  = errors.New("ce fichier n'est pas une base de démo : bsms demo ne l'utilise ni ne l'efface")
	errNoDemoDB = errors.New("aucune base de démo : lancez d'abord bsms demo")
)

func (a *app) demoPath() string { return filepath.Join(a.demoDir, "bsms.db") }

// isDemoDB reports whether the database at path is marked as a demo
// database, reading it without migrating nor changing it.
func isDemoDB(path string) bool {
	db, err := openReadOnly(path)
	if err != nil {
		return false
	}
	defer db.Close()
	v, err := getSetting(db, demoSetting)
	return err == nil && v == "1"
}

// openReadOnly opens the database at path for reading only: no creation, no
// migration, no cleanup.
func openReadOnly(path string) (*sql.DB, error) {
	dsn := "file:" + strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23").Replace(path) +
		"?mode=ro&_pragma=busy_timeout(200)"
	if storeMissing(path + "-wal") {
		// Nothing pending in a WAL: read the file alone, without creating
		// -shm nor -wal next to a database that may not be ours.
		dsn += "&immutable=1"
	}
	return sql.Open("sqlite", dsn)
}

// removeDB deletes a database and its side files.
func removeDB(path string) error {
	for _, p := range []string{path, path + "-wal", path + "-shm", path + "-journal"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// openDemoStore opens the demo database. A missing one is created if create
// is set (errNoDemoDB otherwise): prepared under a temporary name with seed,
// then renamed, so that an interruption never leaves an unmarked database
// in its place. fresh reports a database created by this call.
func (a *app) openDemoStore(create bool, now func() time.Time, seed func(*store) error) (st *store, fresh bool, err error) {
	path := a.demoPath()
	if storeMissing(path) {
		if !create {
			return nil, false, errNoDemoDB
		}
		if err := a.prepareDemoStore(path, now, seed); err != nil {
			return nil, false, err
		}
		fresh = true
	} else if !isDemoDB(path) {
		return nil, false, fmt.Errorf("%s : %w", path, errNotDemo)
	}
	if st, err = openStore(path, now, 0); err != nil {
		return nil, false, err
	}
	if !st.demo {
		st.Close()
		return nil, false, fmt.Errorf("%s : %w", path, errNotDemo)
	}
	return st, fresh, nil
}

func (a *app) prepareDemoStore(path string, now func() time.Time, seed func(*store) error) error {
	tmp := path + ".new"
	if err := removeDB(tmp); err != nil {
		return err
	}
	st, err := openStore(tmp, now, 0)
	if err != nil {
		return err
	}
	err = st.inTx(func(tx *sql.Tx) error {
		for name, value := range map[string]string{demoSetting: "1", "api.user": demoUser, "api.password": demoPassword} {
			if _, err := tx.Exec(`INSERT INTO setting (name, value) VALUES (?, ?)
				ON CONFLICT (name) DO UPDATE SET value = excluded.value`, name, value); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil && seed != nil {
		err = seed(st)
	}
	if cerr := st.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		removeDB(tmp)
		return fmt.Errorf("préparation de la base de démo : %w", err)
	}
	return nil
}

// resetDemo deletes the demo database, unless it is not one or a demo runs
// on it.
func (a *app) resetDemo() error {
	path := a.demoPath()
	if storeMissing(path) {
		return nil
	}
	if !isDemoDB(path) {
		return fmt.Errorf("%s : %w", path, errNotDemo)
	}
	lock, held, err := acquireServeLock(path)
	if err != nil {
		return err
	}
	defer lock.Close()
	if held != nil {
		return errors.New("une démo tourne sur cette base : arrêtez-la avant --reset")
	}
	return removeDB(path)
}

// demoContacts are the fictitious contacts of a new demo database
// (data-model.md, Carnet fictif): numbers +687000001 to +687000030.
var demoContacts = []struct{ first, last, org, title string }{
	{"Jeanne", "Martin", "Exemple Transports", "Directrice"},
	{"Paul", "Durand", "Exemple Transports", "Chef d'équipe"},
	{"Léa", "Bernard", "Exemple Transports", "Technicienne"},
	{"Hugo", "Petit", "Exemple Transports", "Technicien"},
	{"Chloé", "Robert", "Exemple Transports", "Technicienne"},
	{"Louis", "Richard", "Exemple Transports", "Chauffeur"},
	{"Emma", "Moreau", "Exemple Transports", "Assistante"},
	{"Noah", "Simon", "Atelier Fictif", "Gérant"},
	{"Alice", "Laurent", "Atelier Fictif", "Comptable"},
	{"Gabriel", "Lefebvre", "Atelier Fictif", "Mécanicien"},
	{"Inès", "Michel", "Atelier Fictif", "Mécanicienne"},
	{"Jules", "Garcia", "Atelier Fictif", "Apprenti"},
	{"Manon", "David", "Boulangerie Exemple", "Gérante"},
	{"Arthur", "Bertrand", "Boulangerie Exemple", "Boulanger"},
	{"Zoé", "Roux", "Pharmacie Fictive", "Pharmacienne"},
	{"Raphaël", "Vincent", "Pharmacie Fictive", "Préparateur"},
	{"Camille", "Fournier", "Cabinet Exemple", "Avocate"},
	{"Adam", "Morel", "Cabinet Exemple", "Clerc"},
	{"Sarah", "Girard", "École Fictive", "Directrice"},
	{"Lucas", "André", "École Fictive", "Enseignant"},
	{"Lina", "Mercier", "École Fictive", "Enseignante"},
	{"Nathan", "Dupont", "Club Exemple", "Président"},
	{"Jade", "Lambert", "Club Exemple", "Trésorière"},
	{"Tom", "Bonnet", "Club Exemple", "Entraîneur"},
	{"Rose", "François", "Mairie Fictive", "Secrétaire"},
	{"Léo", "Martinez", "Mairie Fictive", "Agent technique"},
	{"Anna", "Legrand", "Mairie Fictive", "Élue"},
	{"Ethan", "Garnier", "Hôtel Exemple", "Réceptionniste"},
	{"Mila", "Faure", "Hôtel Exemple", "Gouvernante"},
	{"Sacha", "Rousseau", "Hôtel Exemple", "Directeur"},
}

// demoOptOut lists the contacts (1-based) that refused SMS.
var demoOptOut = map[int]bool{7: true, 19: true, 26: true}

// demoGroups are the fictitious groups and their members (1-based).
var demoGroups = []struct {
	name, description string
	members           []int
}{
	{"equipe", "Équipe de démonstration", []int{1, 2, 3, 4, 5, 6}},
	{"clients", "Clients fictifs", []int{13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24}},
	{"astreinte", "Astreinte du week-end", []int{2, 3, 5}},
}

func demoAlias(i int) string { return fmt.Sprintf("demo-%02d", i) }

func demoNumber(i int) string { return fmt.Sprintf("+687%06d", i) }

// asciiFold drops the accents and apostrophes of a name for an e-mail
// address.
func asciiFold(s string) string {
	r := strings.NewReplacer("é", "e", "è", "e", "ë", "e", "ê", "e", "É", "e", "ï", "i", "î", "i",
		"ô", "o", "ç", "c", "à", "a", "'", "", " ", "")
	return strings.ToLower(r.Replace(s))
}

// seedDemoBook writes the fictitious address book.
func seedDemoBook(st *store) error {
	fr, yes := "fr", true
	all := make([]string, 0, len(demoContacts))
	for i, c := range demoContacts {
		n := i + 1
		alias, number := demoAlias(n), demoNumber(n)
		display := c.first + " " + c.last
		client := fmt.Sprintf("CRM-%04d", n)
		email := asciiFold(c.first) + "." + asciiFold(c.last) + "@example.nc"
		in := contactInput{Alias: &alias, Number: &number, DisplayName: &display, FirstName: &c.first,
			LastName: &c.last, ClientID: &client, Email: &email, Organization: &c.org, Title: &c.title, Language: &fr}
		if demoOptOut[n] {
			in.OptOut = &yes
		}
		if _, _, err := st.addContact(in, nil); err != nil {
			return fmt.Errorf("contact %s : %w", alias, err)
		}
		all = append(all, alias)
	}
	for _, g := range demoGroups {
		members := make([]string, len(g.members))
		for i, n := range g.members {
			members[i] = demoAlias(n)
		}
		if _, err := st.createGroup(g.name, g.description, members); err != nil {
			return fmt.Errorf("groupe %s : %w", g.name, err)
		}
	}
	if _, err := st.createGroup("tous", "Tous les contacts fictifs", all); err != nil {
		return err
	}
	return seedDemoMesh(st)
}

// seedDemoMesh turns the mesh forwarding on, towards the simulated node:
// the team may forward to famille and to the trusted node, which may
// answer by SMS; demo-02 may forward to the public channel.
func seedDemoMesh(st *store) error {
	for name, value := range map[string]string{meshEnabledS: "true", meshSinceS: ts(st.now()), meshChannelS: "famille"} {
		if err := putSetting(st.db, name, value); err != nil {
			return err
		}
	}
	for _, r := range [][2]string{{"@equipe", "famille"}, {"@equipe", meshDirect}, {demoAlias(2), meshPublic}} {
		if _, _, err := st.setMeshRight(r[0], r[1], true); err != nil {
			return fmt.Errorf("droit mesh %s : %w", r[0], err)
		}
	}
	// The trusted node « Poche (démo) » of the simulated node answers the
	// direct messages (research.md R14).
	node := meshNodeInfo{Num: demoMeshNode, LongName: "Poche (démo)", ShortName: "POCH", PublicKey: simKey(demoMeshNode)}
	if _, err := st.change(func(tx *sql.Tx, _ func(event)) error {
		if err := upsertMeshNode(tx, 0x0000000a, node, st.now()); err != nil {
			return err
		}
		return setMeshReplies(tx, true, "", 0, st.now())
	}); err != nil {
		return err
	}
	_, err := st.meshTrust(demoMeshNode, 0x0000000a)
	return err
}

// demoHourWeights shape a working day: almost nothing at night, peaks
// around 8 h, 12 h and 17 h.
var demoHourWeights = [24]float64{0.1, 0.05, 0.05, 0.05, 0.1, 0.3, 1, 2.5, 4, 3, 2.5, 3, 3.5, 2, 2, 2.5, 3, 4, 3, 2, 1.2, 0.8, 0.4, 0.2}

// seedDemoHistory writes about 7 days of finished SMS before now
// (data-model.md, Historique fictif; research R5).
func seedDemoHistory(st *store, rnd *rand.Rand) error {
	var weightSum float64
	for _, w := range demoHourWeights {
		weightSum += w
	}
	now := st.now()
	start := now.Add(-7 * 24 * time.Hour).Truncate(time.Hour)
	return st.inTx(func(tx *sql.Tx) error {
		stmt, err := tx.Prepare(`INSERT INTO sms (queue, number, text, encoding, segments, priority, state,
			enqueued_at, deadline, attempts, last_error, device, finished_at, alias, group_name)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		dayTotal := 0.0
		for slot := start; slot.Before(now); slot = slot.Add(time.Hour) {
			local := slot.Local()
			if local.Hour() == 0 || slot.Equal(start) {
				dayTotal = 250 + 150*rnd.Float64()
				if wd := local.Weekday(); wd == time.Saturday || wd == time.Sunday {
					dayTotal = 150 + 50*rnd.Float64()
				}
			}
			mean := dayTotal * demoHourWeights[local.Hour()] / weightSum
			count := int(mean*(0.7+0.6*rnd.Float64()) + 0.5)
			for range count {
				enq := slot.Add(time.Duration(rnd.Int64N(int64(time.Hour))))
				if !enq.Before(now.Add(-time.Minute)) {
					continue
				}
				r := rnd.Float64()
				m := demoDraw(rnd, r >= 0.13 && r < 0.15)
				state, attempts, device := stateSent, 1, any(simDeviceAddr)
				var cause any
				ttl := time.Hour
				finished := enq.Add(2*time.Second + time.Duration(rnd.Int64N(int64(8*time.Second))))
				switch {
				case r < 0.06:
					state, cause = stateRejected, causeOf(errRefused)
				case r < 0.09:
					state, cause = stateUnknown, causeOf(errUnknown)
				case r < 0.13:
					ttl, state, attempts, device = demoShortTTL, stateExpired, 1+rnd.IntN(3), nil
					cause = causeOf(errSimOutage)
					finished = enq.Add(ttl + time.Duration(rnd.Int64N(int64(10*time.Second))))
				case r < 0.15:
					state, attempts, device, cause = stateCancelled, 0, nil, causeOptOut
				default:
					if rnd.Float64() < 0.1 {
						// Went through an outage before leaving.
						attempts = 2 + rnd.IntN(3)
						finished = finished.Add(time.Duration(rnd.Int64N(int64(10 * time.Minute))))
					}
				}
				if !finished.Before(now) {
					finished = now.Add(-time.Second)
				}
				if _, err := stmt.Exec(st.queue, m.number, m.text, m.encoding, m.segments, m.priority, state,
					ts(enq), ts(enq.Add(ttl)), attempts, cause, device, ts(finished),
					nullable(m.alias), nullable(m.group)); err != nil {
					return err
				}
			}
		}
		_, err = tx.Exec(backfillEvents)
		return err
	})
}
