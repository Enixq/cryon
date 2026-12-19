package profiles

import (
	"os"
	"path/filepath"
	"testing"
)

func TestManagerKeepsProfilesAndActiveSelection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device", "profiles.json")
	m, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	guest, err := m.Active()
	if err != nil || !guest.Guest {
		t.Fatalf("guest: %+v %v", guest, err)
	}
	a, err := m.Add("Account A", false)
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.Add("Account B", false)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.BindCloud(a.ID, "user-a", "instance-a"); err != nil {
		t.Fatal(err)
	}
	if err = m.Select(b.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Active(); got.ID != b.ID {
		t.Fatalf("active=%s", got.ID)
	}
	if err = m.BindCloud(a.ID, "user-b", "instance-b"); err == nil {
		t.Fatal("rebind accepted")
	}
	m2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := m2.Active()
	if err != nil || got.ID != b.ID {
		t.Fatalf("reopen active=%+v %v", got, err)
	}
	if len(m2.Profiles()) != 3 {
		t.Fatalf("profiles=%d", len(m2.Profiles()))
	}
	if _, err = os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestUnknownProfileCannotBeSelected(t *testing.T) {
	m, err := Open(filepath.Join(t.TempDir(), "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = m.Select("missing"); err != ErrUnknownProfile {
		t.Fatalf("err=%v", err)
	}
}
