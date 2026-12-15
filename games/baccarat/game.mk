# baccarat 的 make 設定；根 Makefile 以 include games/*/game.mk 載入。只宣告能力，不覆寫根 Makefile 或別款的任何東西。
KIND_baccarat := table
# 能力宣告：根 Makefile 只走訪宣告了該能力的層（sim botai web py golden e2e sqlc buf server）。
CAPS_baccarat := sim web buf server e2e

# 百家樂的 L1 明寫成自己的規則，多跑帳本與牌桌兩個套件：憲法第 3 條要求「重複、亂序、重送下的單次結算測試」在 L1，
# 帳本的契約測試（TestLedgerContract）與牌桌的重送、多分頁、重連測試（TestResendSettlesOnce、
# TestSettleOnceAcrossTabsAndReconnects、TestLedgerInvariants）在這兩個套件裡（-race 下合計約 10 秒）。
# 前兩行照抄根目錄 Makefile 的 l1-sim-%（明寫的規則會蓋過樣式規則）；根目錄改了 l1-sim-% 要一起改。
l1-sim-baccarat:
	$(GO) test -race -count=1 ./games/baccarat/internal/sim/...
	$(GO) test -race -count=20 -run 'TestDeterminism' ./games/baccarat/internal/sim/
	$(GO) test -race -count=1 ./games/baccarat/internal/ledger/... ./games/baccarat/internal/table/...
