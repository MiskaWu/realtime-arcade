# memory-rush 的 make 設定；根 Makefile 以 include games/*/game.mk 載入（新增遊戲時由 make new-game 產生同形的檔）。
# 變數與目標都帶遊戲 id，多款遊戲的檔案才不會互撞；根 Makefile 的 gen-tables、fuzz 轉呼叫這裡的 <目標>-<id>。
KIND_memory-rush      := realtime
# 能力宣告：根 Makefile 只走訪宣告了該能力的層（sim botai web py golden e2e sqlc buf server）。
CAPS_memory-rush      := sim botai web py golden e2e sqlc buf server
PY_MODULE_memory-rush := memoryrush_bot

gen-tables-memory-rush:
	cd games/memory-rush/internal/sim/geom && $(GO) generate ./...

fuzz-memory-rush:
	$(GO) test -run='^$$' -fuzz=FuzzStep -fuzztime=$(FUZZTIME) ./games/memory-rush/internal/sim
	$(GO) test -run='^$$' -fuzz=FuzzSettleOnce -fuzztime=$(FUZZTIME) ./games/memory-rush/internal/sim
	$(GO) test -run='^$$' -fuzz=FuzzDecodeClientMessage -fuzztime=$(FUZZTIME) ./games/memory-rush/internal/room
