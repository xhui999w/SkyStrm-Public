package store

import (
	"path/filepath"
	"testing"
	"time"

	"skystrm/internal/model"
)

// TestQuerySubAccountsNoDeadlock guards against nested SQLite queries inside rows.Next()
// when db.SetMaxOpenConns(1) is active.
func TestQuerySubAccountsNoDeadlock(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "sub.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	for _, name := range []string{"worker-1", "worker-2"} {
		if err := st.SaveSubAccount(&model.SubAccount{
			Nickname: name,
			PoolRole: "worker",
			Enabled:  true,
		}); err != nil {
			t.Fatal(err)
		}
	}

	done := make(chan error, 1)
	go func() {
		items, err := st.ListAllSubAccounts()
		if err != nil {
			done <- err
			return
		}
		if len(items) != 2 {
			t.Errorf("expected 2 sub-accounts, got %d", len(items))
		}
		done <- nil
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ListAllSubAccounts failed: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("ListAllSubAccounts deadlocked under SetMaxOpenConns(1)")
	}
}
