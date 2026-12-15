package app

import "testing"

// 沒有固定種子時每次都是新的亂數；L4 給了固定種子（config.TestSeed）時每一期都用它，結果才能事先算好。
func TestFairnessSeed(t *testing.T) {
	t.Parallel()
	if a, b := (fairness{}).NewSeed(), (fairness{}).NewSeed(); a == b {
		t.Fatalf("沒有固定種子卻兩次相同：%x", a)
	}
	fixed := [32]byte{1, 2, 3}
	f := fairness{seed: &fixed}
	for range 3 {
		if got := f.NewSeed(); got != fixed {
			t.Fatalf("固定種子 %x，拿到 %x", fixed, got)
		}
	}
}
