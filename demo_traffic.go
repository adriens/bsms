package main

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"
)

// demoShortTTL is the validity of the SMS that may expire during an outage
// (research R6).
const demoShortTTL = 45 * time.Second

// demoPaces are the mean intervals between two generated messages
// (contracts/cli.md, --pace).
var demoPaces = map[string]time.Duration{
	"calme":  20 * time.Second,
	"normal": 6 * time.Second,
	"charge": 1500 * time.Millisecond,
	"chargé": 1500 * time.Millisecond,
}

// demoTexts are fictitious messages, short, long (several segments) or
// with emoji (UCS-2).
var demoTexts = []string{
	"Rappel : réunion d'équipe demain à 8 h.",
	"Votre commande CRM-%04d est prête.",
	"Livraison prévue cet après-midi entre 14 h et 16 h.",
	"Le rendez-vous de jeudi est confirmé.",
	"Astreinte : merci de rappeler le standard.",
	"Panne signalée au dépôt, intervention en cours.",
	"Bonne nouvelle : le dossier est validé 👍",
	"Joyeux anniversaire ! 🎂",
	"Code de vérification fictif : %06d",
	"Merci pour votre visite, à bientôt.",
	"Coupure d'eau prévue demain matin dans le quartier.",
	"La navette part dans 10 minutes 🚐",
	"Ceci est un message de démonstration assez long pour occuper plusieurs segments : " +
		"il décrit l'organisation de la journée, les horaires d'ouverture, la liste des documents " +
		"à apporter et le numéro à rappeler en cas d'absence. Merci de votre compréhension.",
	"Information fictive : les bureaux seront fermés lundi pour inventaire. " +
		"Les demandes urgentes seront traitées par l'astreinte, joignable toute la journée. " +
		"Les autres demandes seront traitées dès mardi matin par ordre d'arrivée.",
}

func demoText(rnd *rand.Rand) string {
	t := demoTexts[rnd.IntN(len(demoTexts))]
	switch {
	case t == demoTexts[1]:
		return fmt.Sprintf(t, 1+rnd.IntN(9999))
	case t == demoTexts[8]:
		return fmt.Sprintf(t, rnd.IntN(1000000))
	}
	return t
}

func demoPriority(rnd *rand.Rand) priority {
	switch r := rnd.Float64(); {
	case r < 0.75:
		return low
	case r < 0.93:
		return high
	}
	return urgent
}

// demoOutsider is a fictitious number outside the address book.
func demoOutsider(rnd *rand.Rand) string { return demoNumber(100 + rnd.IntN(900)) }

// demoMessage is one fictitious SMS of the history.
type demoMessage struct {
	number, alias, group, text, encoding string
	segments                             int
	priority                             priority
}

// demoDraw draws one SMS of the history: 70 % a contact, 15 % a number
// outside the address book, 15 % a group member. An opted-out contact is
// only drawn through a group, if optOut is set.
func demoDraw(rnd *rand.Rand, optOut bool) demoMessage {
	m := demoMessage{priority: demoPriority(rnd)}
	m.text, m.encoding, m.segments, _ = prepareText(demoText(rnd))
	pick := func() int {
		for {
			if n := 1 + rnd.IntN(len(demoContacts)); !demoOptOut[n] {
				return n
			}
		}
	}
	switch r := rnd.Float64(); {
	case optOut:
		ids := make([]int, 0, len(demoOptOut))
		for n := range demoOptOut {
			ids = append(ids, n)
		}
		n := ids[rnd.IntN(len(ids))]
		m.number, m.alias, m.group = demoNumber(n), demoAlias(n), "tous"
	case r < 0.70:
		n := pick()
		m.number, m.alias = demoNumber(n), demoAlias(n)
	case r < 0.85:
		m.number = demoOutsider(rnd)
	default:
		g := demoGroups[rnd.IntN(len(demoGroups))]
		n := g.members[rnd.IntN(len(g.members))]
		if demoOptOut[n] {
			n = pick()
		}
		m.number, m.alias, m.group = demoNumber(n), demoAlias(n), g.name
	}
	return m
}

// demoEntry draws the destination of a generated message, as an API
// client would write it (research R6): a contact alias, a number outside
// the address book or a group. An opted-out contact is sometimes targeted.
func demoEntry(rnd *rand.Rand) string {
	switch r := rnd.Float64(); {
	case r < 0.67:
		return demoAlias(1 + rnd.IntN(len(demoContacts)))
	case r < 0.70:
		for n := range demoOptOut {
			return demoAlias(n)
		}
	case r < 0.85:
		return demoOutsider(rnd)
	case r < 0.97:
		return demoGroups[rnd.IntN(len(demoGroups))].name
	}
	return "tous"
}

// trafficEvent reports one generated message to the demo log.
type trafficEvent struct {
	Entry    string
	SMS      int
	Priority priority
	Err      error
}

// demoTraffic enqueues fictitious messages until ctx ends, through the same
// path as the API (apiRecipients, enqueueMessage), then wakes the sender.
type demoTraffic struct {
	st       *store
	rnd      *rand.Rand
	interval time.Duration
	wake     func()
	report   func(trafficEvent)
	sleep    func(context.Context, time.Duration) error
}

func (g *demoTraffic) next() trafficEvent {
	entry := demoEntry(g.rnd)
	ev := trafficEvent{Entry: entry, Priority: demoPriority(g.rnd)}
	rows, err := apiRecipients(g.st, []string{entry}, false)
	if err != nil {
		ev.Err = err
		return ev
	}
	text, enc, n, _ := prepareText(demoText(g.rnd))
	ttl := time.Hour
	if g.rnd.Float64() < 0.10 {
		ttl = demoShortTTL
	}
	if _, err := g.st.with(sourceDemo).enqueueMessage(randomBase62(21), rows, text, enc, n, ev.Priority, g.st.now().Add(ttl)); err != nil {
		ev.Err = err
		return ev
	}
	ev.SMS = len(rows)
	if g.wake != nil {
		g.wake()
	}
	return ev
}

func (g *demoTraffic) run(ctx context.Context) error {
	for {
		// Exponential intervals: irregular, as real traffic.
		if g.sleep(ctx, time.Duration(g.rnd.ExpFloat64()*float64(g.interval))) != nil {
			return nil
		}
		ev := g.next()
		var br badRequest
		if ev.Err != nil && !errors.As(ev.Err, &br) {
			return ev.Err
		}
		if g.report != nil {
			g.report(ev)
		}
	}
}

// Bounds of the wait between two fictitious SMS received (research R11).
const (
	demoInboundMin = 30 * time.Second
	demoInboundMax = 90 * time.Second
)

// demoReplies are the fictitious SMS received from the demo contacts.
var demoReplies = []string{
	"Bien reçu, merci !",
	"Oui, à demain.",
	"Je serai en retard de 10 minutes.",
	"C'est noté 👍",
	"Pouvez-vous me rappeler ?",
	"D'accord pour jeudi, à 8 h au dépôt.",
	"Commande CRM-0001 bien réceptionnée.",
}

// demoInbound drops fictitious SMS in the simulated phone's inbox until
// ctx ends: replies of contacts, numbers outside the address book, an
// alphanumeric sender and sometimes a STOP (research R11). The demo's
// fetch then reads them, as serve would.
type demoInbound struct {
	phone *simPhone
	rnd   *rand.Rand
	sleep func(context.Context, time.Duration) error
}

func (g *demoInbound) next() (sender, text string) {
	reply := demoReplies[g.rnd.IntN(len(demoReplies))]
	switch r := g.rnd.Float64(); {
	case r < 0.45:
		return demoNumber(1 + g.rnd.IntN(len(demoContacts))), reply
	case r < 0.52:
		// Forwarded for the team (demo-01 to demo-06), refused for the others.
		return demoNumber(1 + g.rnd.IntN(12)), "mesh:famille " + reply
	case r < 0.62:
		// Direct from the team to the trusted node, which answers one in two.
		return demoNumber(1 + g.rnd.IntN(6)), "mesh: " + reply
	case r < 0.75:
		return demoOutsider(g.rnd), reply
	case r < 0.90:
		return "INFO", "Information fictive : votre forfait est renouvelé."
	case r < 0.95:
		return demoNumber(1 + g.rnd.IntN(len(demoContacts))), "STOP"
	}
	return demoOutsider(g.rnd), "STOP"
}

func (g *demoInbound) run(ctx context.Context) {
	for {
		d := demoInboundMin + time.Duration(g.rnd.Int64N(int64(demoInboundMax-demoInboundMin)))
		if g.sleep(ctx, d) != nil {
			return
		}
		g.phone.receive(g.next())
	}
}
