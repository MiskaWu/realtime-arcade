package store_test

import (
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store"
	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store/storetest"
)

func TestMemoryContract(t *testing.T) {
	storetest.RunContract(t, func(*testing.T) storetest.Store { return store.NewMemory() })
}

func TestMemoryOpsContract(t *testing.T) {
	storetest.RunOpsContract(t, func(*testing.T) storetest.Store { return store.NewMemory() })
	storetest.RunDrillContract(t, func(*testing.T) storetest.Store { return store.NewMemory() })
}

func TestMemoryGMContract(t *testing.T) {
	storetest.RunGMContract(t, func(*testing.T) storetest.GMStore { return store.NewMemory() })
}
