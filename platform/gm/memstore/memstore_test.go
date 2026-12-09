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
