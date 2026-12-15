# memory-rush 的 make 設定；根 Makefile 以 include games/*/game.mk 載入（新增遊戲時由 make new-game 產生同形的檔）。
# 變數與目標都帶遊戲 id，多款遊戲的檔案才不會互撞；根 Makefile 的 gen-tables、fuzz 轉呼叫這裡的 <目標>-<id>。
KIND_memory-rush      := realtime
# 能力宣告：根 Makefile 只走訪宣告了該能力的層（sim botai web py golden e2e sqlc buf server）。
CAPS_memory-rush      := sim botai web py golden e2e sqlc buf server
PY_MODULE_memory-rush := memoryrush_bot

# 搶記憶體的 L1 明寫成自己的規則，多跑一條不開 -race 的數學報告測試：CI 的 L1 每次重新產生報告並和提交的比對（憲法第 3 條）。
# 前兩行照抄根目錄 Makefile 的 l1-sim-%（明寫的規則會蓋過樣式規則）；根目錄改了 l1-sim-% 要一起改。
l1-sim-memory-rush:
	$(GO) test -race -count=1 ./games/memory-rush/internal/sim/...
	$(GO) test -race -count=20 -run 'TestDeterminism' ./games/memory-rush/internal/sim/
	$(GO) test -count=1 ./games/memory-rush/internal/mathreport/...

gen-tables-memory-rush:
	cd games/memory-rush/internal/sim/geom && $(GO) generate ./...

fuzz-memory-rush:
	$(GO) test -run='^$$' -fuzz=FuzzStep -fuzztime=$(FUZZTIME) ./games/memory-rush/internal/sim
	$(GO) test -run='^$$' -fuzz=FuzzSettleOnce -fuzztime=$(FUZZTIME) ./games/memory-rush/internal/sim
	$(GO) test -run='^$$' -fuzz=FuzzDecodeClientMessage -fuzztime=$(FUZZTIME) ./games/memory-rush/internal/room
