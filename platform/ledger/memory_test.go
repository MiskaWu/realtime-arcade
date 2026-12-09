package ledger_test

import (
	"testing"

	"github.com/MiskaWu/realtime-arcade/platform/ledger"
	"github.com/MiskaWu/realtime-arcade/platform/ledger/ledgertest"
)

func TestMemoryContract(t *testing.T) {
	t.Parallel()
	ledgertest.Run(t, func(*testing.T) ledger.Ledger { return ledger.NewMemory() })
}
