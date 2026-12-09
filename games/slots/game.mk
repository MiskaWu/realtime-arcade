# slots 的 make 設定；根 Makefile 以 include games/*/game.mk 載入。變數都帶遊戲 id，多款遊戲的檔案才不會互撞。
KIND_slots := request
# 能力宣告：根 Makefile 只走訪宣告了該能力的層（sim botai web py golden e2e sqlc buf server）。
CAPS_slots := sim web buf server
