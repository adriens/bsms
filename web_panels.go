package main

import (
	"fmt"
	"strconv"
	"time"
)

// panel is a figure of the dashboard (contracts/panels.md): its value now
// or over the period, its change, its curve, what it counts.
type panel struct {
	ID, Title, Value string
	Delta            *int  // nil: "—", the previous period is past the history
	Current          bool  // a value now: no period, no change
	Spark            []int // values by interval, drawn by sparkline
	Gauge            int   // 0 to 100: bar under the value, -1 for none
	Bars             int   // signal: lit bars 0 to 4, -1 for none
	Help, Level      string
	Note             string
}

// row is a titled line of panels.
type row struct {
	ID, Title string
	Panels    []panel
}

// Levels of a panel.
const (
	levelOK    = "ok"
	levelAlert = "alert"
	levelOff   = "off"
)

// panelHelp is what each panel counts and does not, word for word from
// contracts/panels.md (FR-008).
var panelHelp = map[string]string{
	"sent":       "SMS acceptés par le téléphone pendant la période. « Envoyé » ne veut pas dire « livré » : l'accusé de réception n'est pas suivi. Ne comptent pas : SMS en file, annulés, rejetés.",
	"rejected":   "SMS refusés par le téléphone ou l'opérateur pendant la période ; ils sont en DLQ et peuvent être rejoués. Ne comptent pas : résultats inconnus, expirés.",
	"unknown":    "SMS dont le téléphone n'a pas confirmé l'envoi (coupure pendant l'envoi). Jamais relancés automatiquement : vérifier sur le téléphone avant de les rejouer.",
	"expired":    "SMS dont l'échéance est passée avant l'envoi (file bloquée, téléphone injoignable). Ne comptent pas : annulés.",
	"queue":      "SMS mis en file et pas encore envoyés, maintenant (en attente ou en cours). La courbe montre leur nombre à la fin de chaque intervalle de la période. Ne comptent pas : SMS en DLQ.",
	"dlq":        "SMS en échec définitif (rejetés, inconnus, expirés) gardés pour examen ou rejeu (`bsms queue dlq`). Ne comptent pas : SMS annulés.",
	"received":   "SMS arrivés sur le téléphone pendant la période et déjà relevés par bsms. Ne comptent pas : SMS envoyés, SMS encore seulement sur le téléphone (prochaine relève).",
	"sender":     "État de l'envoi par `serve` : actif (connexion ou envoi en cours), en pause (délai entre deux envois), en attente (aucun SMS à envoyer), injoignable (Bluetooth coupé, hors de portée ; nouvel essai automatique), désactivé (`serve --no-poll`).",
	"signal":     "Force du signal mobile lue sur le téléphone (HFP), en 4 barres. « inconnu » si jamais lue ou lecture désactivée.",
	"battery":    "Charge du téléphone lue en Bluetooth. Alerte sous le seuil `network.battery_low`.",
	"roaming":    "Le téléphone est-il sur un réseau étranger (coûts d'envoi possibles). L'opérateur n'est jamais affiché.",
	"db":         "Taille de la base SQLite (SMS, reçus, journal, carnet), WAL compris.",
	"backups":    "Sauvegardes présentes dans le dossier de `bsms backup`.",
	"backup-age": "Âge de la plus récente sauvegarde. Alerte au-delà de 48 h (deux sauvegardes quotidiennes manquées).",
}

// senderLabels are the phases of senderPhase as the page writes them.
var senderLabels = map[string]string{
	"active": "actif", "paused": "en pause", "waiting": "en attente", "unreachable": "injoignable", "off": "désactivé",
}

// backupAlert is the age past which the last backup is too old.
const backupAlert = 48 * time.Hour

const unknownValue = "inconnu"

// HasDelta tells whether the previous period is known; Change is then the
// change, for the templates.
func (p panel) HasDelta() bool { return p.Delta != nil }

func (p panel) Change() int {
	if p.Delta == nil {
		return 0
	}
	return *p.Delta
}

func newPanel(id, title string) panel {
	return panel{ID: id, Title: title, Help: panelHelp[id], Level: levelOK, Gauge: -1, Bars: -1}
}

// periodPanel is a count over the period, with its change and curve.
func periodPanel(id, name string, a activity, value int, delta *int, spark func(bucket) int) panel {
	p := newPanel(id, name+" · "+a.Period.Label)
	p.Value, p.Delta = strconv.Itoa(value), delta
	for _, b := range a.Buckets {
		p.Spark = append(p.Spark, spark(b))
	}
	return p
}

func currentPanel(id, title, value string) panel {
	p := newPanel(id, title)
	p.Value, p.Current = value, true
	return p
}

// deltaOf is the change of a state, nil without previous period.
func deltaOf(a activity, state string) *int {
	if a.Delta == nil {
		return nil
	}
	d := a.Delta[state]
	return &d
}

// activityRows are the rows read from the activity of the period: Envoi,
// File et événements, Réception.
func activityRows(a activity) []row {
	sent := periodPanel("sent", "Envoyés", a, a.Finished[stateSent], deltaOf(a, stateSent), func(b bucket) int { return b.Sent })
	rejected := periodPanel("rejected", "Rejetés", a, a.Finished[stateRejected], deltaOf(a, stateRejected), func(b bucket) int { return b.Rejected })
	unknown := periodPanel("unknown", "Résultat inconnu", a, a.Finished[stateUnknown], deltaOf(a, stateUnknown), func(b bucket) int { return b.Unknown })
	if a.Finished[stateUnknown] > 0 {
		unknown.Level = levelAlert
	}
	expired := periodPanel("expired", "Expirés", a, a.Finished[stateExpired], deltaOf(a, stateExpired), func(b bucket) int { return b.Expired })

	queue := currentPanel("queue", "File en attente", strconv.Itoa(a.Pending+a.Sending))
	peak := 0
	for _, b := range a.Buckets {
		queue.Spark = append(queue.Spark, b.Queued)
		peak = max(peak, b.Queued)
	}
	queue.Gauge = 0
	if peak > 0 {
		queue.Gauge = min(100, (a.Pending+a.Sending)*100/peak)
	}
	queue.Note = fmt.Sprintf("pic de la période : %d", peak)
	dlq := currentPanel("dlq", "DLQ", strconv.Itoa(a.DLQ))
	if a.DLQ > 0 {
		dlq.Level = levelAlert
	}

	received := periodPanel("received", "Reçus", a, a.Received, a.ReceivedDelta, func(b bucket) int { return b.Received })
	if !a.InboxEnabled {
		received.Value, received.Level, received.Spark, received.Current = "réception désactivée", levelOff, nil, true
	}
	return []row{
		{"envoi", "Envoi", []panel{sent, rejected, unknown, expired}},
		{"file", "File et événements", []panel{queue, dlq}},
		{"reception", "Réception", []panel{received}},
	}
}

// phoneRow is the state of the sender and the last reading of the phone,
// never the operator (research R9).
func (s *apiServer) phoneRow(state serviceState, now time.Time) row {
	phase := senderPhase(state.Phase)
	sender := currentPanel("sender", "Envoi", senderLabels[phase])
	switch phase {
	case "unreachable":
		sender.Level = levelAlert
		if state.RetryAt != nil {
			sender.Note = "nouvel essai dans " + shortDuration(state.RetryAt.Sub(now))
		}
	case "off":
		sender.Level = levelOff
	}
	signal := currentPanel("signal", "Signal", unknownValue)
	battery := currentPanel("battery", "Batterie", unknownValue)
	roaming := currentPanel("roaming", "Itinérance", unknownValue)
	if n := s.phoneReading(); n != nil {
		signal.Bars = signalLevel(n.Signal)
		signal.Value = fmt.Sprintf("%d/4", signal.Bars)
		signal.Note = "lu à " + n.At.In(s.location()).Format("15:04")
		if n.Battery != nil {
			battery.Value = fmt.Sprintf("%d %%", *n.Battery)
			battery.Gauge = min(max(*n.Battery, 0), 100)
			if c, err := s.st.networkConfig(); err == nil && *n.Battery < c.BatteryLow {
				battery.Level = levelAlert
			}
		}
		roaming.Value = "non"
		if n.Roaming {
			roaming.Value = "oui"
		}
	}
	for _, p := range []*panel{&signal, &battery, &roaming} {
		if p.Value == unknownValue {
			p.Level = levelOff
		}
	}
	return row{"telephone", "Téléphone", []panel{sender, signal, battery, roaming}}
}

// storageRow is the size of the database and the backups (research R9).
func storageRow(points []metricPoint, now time.Time) row {
	v := func(name string) int { return sumPoints(points, name, nil) }
	db := currentPanel("db", "Base", humanSize(int64(v(metricDBSize))))
	backups := currentPanel("backups", "Sauvegardes", fmt.Sprintf("%d · %s", v(metricBackupFiles), humanSize(int64(v(metricBackupSize)))))
	age := currentPanel("backup-age", "Dernière sauvegarde", "aucune sauvegarde")
	if last := v(metricBackupLast); last > 0 {
		d := now.Sub(time.Unix(int64(last), 0))
		age.Value = "il y a " + ageText(d)
		if d > backupAlert {
			age.Level, age.Note = levelAlert, "lancer bsms backup"
		}
	} else {
		age.Level, age.Note = levelAlert, "lancer bsms backup"
	}
	return row{"stockage", "Stockage", []panel{db, backups, age}}
}

// activityChart lays out the time series of the period: sent, failed and
// expired on the same scale, a tick and a hover title per interval.
func activityChart(a activity, loc *time.Location) timeSeries {
	n := len(a.Buckets)
	sent, failed, expired := make([]int, n), make([]int, n), make([]int, n)
	labels, titles := make([]string, n), make([]string, n)
	for i, b := range a.Buckets {
		sent[i], failed[i], expired[i] = b.Sent, b.Failed(), b.Expired
		start := b.Start.In(loc)
		var title string
		switch {
		case a.Period.Step >= 6*time.Hour:
			title = weekdays[start.Weekday()] + " " + start.Format("02 15h")
			if start.Hour() < 6 {
				labels[i] = weekdays[start.Weekday()] + " " + start.Format("02")
			}
		case a.Period.Step == time.Hour:
			title = start.Format("15h")
			if start.Hour()%6 == 0 {
				labels[i] = title
			}
		case a.Period.Step < time.Minute:
			title = start.Format("15:04:05")
			if start.Second() == 0 {
				labels[i] = start.Format("15:04")
			}
		default:
			title = start.Format("15:04")
			if i%max(n/5, 1) == 0 {
				labels[i] = title
			}
		}
		titles[i] = fmt.Sprintf("%s — envoyés %d, échecs %d, expirés %d", title, b.Sent, b.Failed(), b.Expired)
	}
	return newTimeSeries([]series{
		{Name: "envoyés", Class: "sent", Points: sent},
		{Name: "échecs", Class: "failed", Points: failed},
		{Name: "expirés", Class: "expired", Points: expired},
	}, labels, titles)
}
