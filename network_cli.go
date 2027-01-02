package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"
)

// newNetworkCmd reads the network and the battery of the phone once, without
// bsms serve: the reading serve does every network.interval.
func newNetworkCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "network",
		Short: "Relève une fois le réseau et la batterie du téléphone, sans bsms serve",
		Long: "Relève une fois le réseau mobile du téléphone (présence, signal, itinérance,\n" +
			"opérateur) et sa batterie, comme bsms serve toutes les network.interval, puis\n" +
			"rend la main : aucun service n'est lancé, rien n'est modifié sur le téléphone.\n" +
			"Le relevé est consigné au journal (network_state, ou network_unavailable en\n" +
			"cas d'échec) : bsms about, bsms events, l'API et le tableau de bord le voient.\n\n" +
			"Une brève connexion mains-libres (HFP) pose quelques questions AT en lecture\n" +
			"seule : le téléphone ne se déconnecte pas et l'audio continue. Un envoi ou une\n" +
			"relève en cours, même d'un bsms serve, est attendu (au plus --timeout).\n\n" +
			"Codes : 0 relevé fait, 1 échec (téléphone injoignable, profil mains-libres\n" +
			"réservé, refus du téléphone, appel en cours).",
		Example: "  bsms network\n  bsms network --json | jq .network.battery",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			nr, ok := a.phone.(netReader)
			if !ok {
				return errNoNetReader
			}
			ctx := cmd.Context()
			addr, err := a.pick(ctx)
			if err != nil {
				return err
			}
			return a.withStore(func(st *store) error {
				s, err := a.readNetworkOnce(ctx, st, nr, addr)
				if err != nil {
					return err
				}
				if a.opts.json {
					return printJSON(a.stdout, map[string]any{"device": addr, "network": s})
				}
				printHuman(a.stdout, fmt.Sprintf("%s : %s", a.show().mac(addr), s.summary()))
				return nil
			})
		},
	}
}

// readNetworkOnce waits for the Bluetooth transfers of every bsms process,
// so that the reading never disturbs a sending (principle VI), then reads
// and records the outcome in the journal, where about and the API find it.
func (a *app) readNetworkOnce(ctx context.Context, st *store, nr netReader, addr string) (networkState, error) {
	lctx, cancel := context.WithTimeout(ctx, a.opts.timeout)
	defer cancel()
	release, err := acquireTransferLock(lctx, a.lockDir)
	if err != nil {
		return networkState{}, err
	}
	defer release()
	rctx, cancel := context.WithTimeout(ctx, networkTimeout)
	defer cancel()
	s, err := nr.readNetwork(rctx, addr)
	switch {
	case errors.Is(err, errCallActive):
		return s, err
	case err != nil:
		stepf(a.verbose, "réseau : %v", err)
		cause := networkCause(err)
		if _, rerr := st.record(event{Event: "network_unavailable", Cause: cause}); rerr != nil {
			return s, rerr
		}
		return s, fmt.Errorf("relevé du réseau impossible : %s", networkCauseText(cause))
	}
	s.At = instant{st.now()}
	c := s
	_, err = st.record(event{Event: "network_state", Network: &c})
	return s, err
}
