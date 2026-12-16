//go:build integration

package store_test

import (
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store/storetest"
)

func TestPostgresContract(t *testing.T) {
	storetest.RunContract(t, func(t *testing.T) storetest.Store { return storetest.OpenIsolated(t) })
}

func TestPostgresOpsContract(t *testing.T) {
	storetest.RunOpsContract(t, func(t *testing.T) storetest.Store { return storetest.OpenIsolated(t) })
	storetest.RunDrillContract(t, func(t *testing.T) storetest.Store { return storetest.OpenIsolated(t) })
}

func TestPostgresGMContract(t *testing.T) {
	storetest.RunGMContract(t, func(t *testing.T) storetest.GMStore { return storetest.OpenIsolated(t) })
}
