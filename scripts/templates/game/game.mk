# @ID@ 的 make 設定；根 Makefile 以 include games/*/game.mk 載入（由 make new-game 產生）。
# 變數與目標都帶遊戲 id，多款遊戲的檔案才不會互撞；根 Makefile 的 gen-tables、fuzz 轉呼叫這裡的 <目標>-<id>。
KIND_@ID@      := @KIND@
# 能力宣告：根 Makefile 只走訪宣告了該能力的層（sim botai web py golden e2e sqlc buf server）。新遊戲長出前端、bot、重播、cmd/server/main.go 時在這裡加（範本沒有伺服器，不預設宣告 server）。
CAPS_@ID@      := sim
PY_MODULE_@ID@ := @PROTO@_bot

gen-tables-@ID@:
	@echo "@ID@ 沒有需要產生的表"

fuzz-@ID@:
	@echo "@ID@ 還沒有 fuzz 目標（規格 PR 後補）"
