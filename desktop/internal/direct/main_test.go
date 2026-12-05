package direct

import (
	"os"
	"testing"
)

// The fake servers here are http://127.0.0.1; TestMediaURLGuard turns the guard back on.
func TestMain(m *testing.M) {
	allowAnyMedia = true
	os.Exit(m.Run())
}
