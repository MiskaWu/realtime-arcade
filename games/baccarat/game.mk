# baccarat 的 make 設定；根 Makefile 以 include games/*/game.mk 載入。只宣告能力，不覆寫根 Makefile 或別款的任何東西。
KIND_baccarat := table
# 能力宣告：根 Makefile 只走訪宣告了該能力的層（sim botai web py golden e2e sqlc buf server）。
CAPS_baccarat := sim web buf server e2e
