//go:build integration

package store_test

import (
	"testing"

	"github.com/MiskaWu/realtime-arcade/games/memory-rush/internal/store/storetest"
)

func TestPostgresContract(t *testing.T) {
	storetest.RunContract(t, func(t *testing.T) storetest.Store { return storetest.OpenIsolated(t) })
}
