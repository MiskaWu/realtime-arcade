package memstore_test

import (
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/gm"
	"github.com/MiskaWu/realtime-arcade/platform/gm/gmtest"
	"github.com/MiskaWu/realtime-arcade/platform/gm/memstore"
)

func TestLedgerContract(t *testing.T) {
	gmtest.RunLedger(t, func(*testing.T) gm.Ledger { return memstore.NewLedger() })
}

func TestAuditContract(t *testing.T) {
	gmtest.RunAudit(t, func(*testing.T) gm.Audit { return memstore.NewAudit() })
}

func TestRoundsContract(t *testing.T) {
	gmtest.RunRounds(t, func(_ *testing.T, played map[gm.PlayerID][]gm.Round) gm.Rounds {
		r := memstore.NewRounds()
		for p, rs := range played {
			for _, rd := range rs {
				r.Add(p, rd)
			}
		}
		return r
	})
}
