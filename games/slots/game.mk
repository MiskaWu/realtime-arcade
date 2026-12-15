# slots 的 make 設定；根 Makefile 以 include games/*/game.mk 載入。變數都帶遊戲 id，多款遊戲的檔案才不會互撞。
KIND_slots := request
# 能力宣告：根 Makefile 只走訪宣告了該能力的層（sim botai web py golden e2e sqlc buf server）。
CAPS_slots := sim web buf server e2e

# 老虎機的 L1 明寫成自己的規則，多跑一條不開 -race 的數學報告完整測試：CI 的 L1 每次都跑，只改款式資料的 PR 也會重算 RTP 與報告（憲法第 3 條）。
# 前兩行照抄根目錄 Makefile 的 l1-sim-%（明寫的規則會蓋過樣式規則）；根目錄改了 l1-sim-% 要一起改。
# -race 與 -short 跳過蒙地卡羅超過一百萬局的款式（第二款），理由見 internal/mathreport/mathreport_test.go 的 heavyTitles。
l1-sim-slots:
	$(GO) test -race -count=1 ./games/slots/internal/sim/...
	$(GO) test -race -count=20 -run 'TestDeterminism' ./games/slots/internal/sim/
	$(GO) test -count=1 -timeout 20m ./games/slots/internal/mathreport/...
