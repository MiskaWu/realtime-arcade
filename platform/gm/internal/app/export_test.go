package app

// ParseGames 給測試驗遊戲清單資料表的規則（S1）。
func ParseGames(b []byte) error {
	_, err := parseGames(b)
	return err
}
