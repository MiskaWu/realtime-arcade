package ledger_test

import (
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger"
	"github.com/MiskaWu/realtime-arcade/games/baccarat/internal/ledger/ledgertest"
)

// 記憶體版帳本跑整套契約：六項保證、守恆、餘額不為負，重複、亂序、重送、併發下每注只結算一次。
func TestLedgerContract(t *testing.T) {
	t.Parallel()
	ledgertest.Run(t, func(*testing.T) ledgertest.Target { return ledger.NewMemory() })
}
