package store_test

import (
	"testing"

	"memoryrush/internal/store"
	"memoryrush/internal/store/storetest"
)

func TestMemoryContract(t *testing.T) {
	storetest.RunContract(t, func(*testing.T) storetest.Store { return store.NewMemory() })
}
