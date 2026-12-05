//go:build integration

package store_test

import (
	"testing"

	"memoryrush/internal/store/storetest"
)

func TestPostgresContract(t *testing.T) {
	storetest.RunContract(t, func(t *testing.T) storetest.Store { return storetest.OpenIsolated(t) })
}
