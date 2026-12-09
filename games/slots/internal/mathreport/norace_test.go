//go:build !race

package mathreport_test

// raceEnabled：這次的測試開了競態偵測（-race），大款式跳過（見 heavy）。
const raceEnabled = false
