// Package profiles manages the device-local profile registry. Profile data is
// deliberately identified by opaque local IDs; account identifiers are only
// bindings and are never used as filesystem paths.
package profiles

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"
)

var ErrUnknownProfile = errors.New("unknown local profile")

type Profile struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Guest         bool      `json:"guest"`
	CloudUserID   string    `json:"cloudUserId,omitempty"`
	CloudInstance string    `json:"cloudInstanceId,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
	LastUsedAt    time.Time `json:"lastUsedAt"`
}

type registry struct {
	InstallationID string    `json:"installationId"`
	Version        int       `json:"version"`
	ActiveProfile  string    `json:"activeProfile"`
	Profiles       []Profile `json:"profiles"`
}

// Manager owns only the small device registry. Each profile's SQLite database
// is opened by the application after Select returns; this keeps switching a
// transaction over the registry and prevents a UI from changing the database.
type Manager struct {
	mu   sync.Mutex
	path string
	r    registry
}

func Open(path string) (*Manager, error) {
	m := &Manager{path: path}
	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, &m.r); err != nil {
			return nil, fmt.Errorf("read profile registry: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if m.r.Version == 0 {
		m.r.Version = 1
	}
	if m.r.InstallationID == "" {
		m.r.InstallationID = uuid.NewString()
		if err := m.persistLocked(); err != nil {
			return nil, err
		}
	}
	if len(m.r.Profiles) == 0 {
		now := time.Now().UTC()
		guest := Profile{ID: uuid.NewString(), Name: "Гость", Guest: true, CreatedAt: now, LastUsedAt: now}
		m.r.Profiles = []Profile{guest}
		m.r.ActiveProfile = guest.ID
		if err := m.persistLocked(); err != nil {
			return nil, err
		}
	}
	if m.findLocked(m.r.ActiveProfile) == nil {
		return nil, fmt.Errorf("%w: active profile", ErrUnknownProfile)
	}
	return m, nil
}

func (m *Manager) Profiles() []Profile {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Profile(nil), m.r.Profiles...)
}

func (m *Manager) InstallationID() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.r.InstallationID
}
func (m *Manager) Active() (Profile, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.findLocked(m.r.ActiveProfile)
	if p == nil {
		return Profile{}, ErrUnknownProfile
	}
	return *p, nil
}

func (m *Manager) Add(name string, guest bool) (Profile, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	p := Profile{ID: uuid.NewString(), Name: name, Guest: guest, CreatedAt: now, LastUsedAt: now}
	m.r.Profiles = append(m.r.Profiles, p)
	if err := m.persistLocked(); err != nil {
		m.r.Profiles = m.r.Profiles[:len(m.r.Profiles)-1]
		return Profile{}, err
	}
	return p, nil
}

// BindCloud binds an existing local profile to exactly one Cloud account.
// Rebinding to another account is rejected to prevent accidental data leaks.
func (m *Manager) BindCloud(profileID, userID, instanceID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.findLocked(profileID)
	if p == nil {
		return ErrUnknownProfile
	}
	if p.CloudUserID != "" && (p.CloudUserID != userID || p.CloudInstance != instanceID) {
		return errors.New("profile is already bound to another account")
	}
	old := *p
	p.CloudUserID, p.CloudInstance = userID, instanceID
	if err := m.persistLocked(); err != nil {
		*p = old
		return err
	}
	return nil
}

func (m *Manager) Select(profileID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.findLocked(profileID)
	if p == nil {
		return ErrUnknownProfile
	}
	old, active := *p, m.r.ActiveProfile
	p.LastUsedAt = time.Now().UTC()
	m.r.ActiveProfile = profileID
	if err := m.persistLocked(); err != nil {
		*p = old
		m.r.ActiveProfile = active
		return err
	}
	return nil
}

func (m *Manager) findLocked(id string) *Profile {
	for i := range m.r.Profiles {
		if m.r.Profiles[i].ID == id {
			return &m.r.Profiles[i]
		}
	}
	return nil
}

func (m *Manager) Remove(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.findLocked(id)
	if p == nil || p.Guest || m.r.ActiveProfile == id {
		return errors.New("cannot remove active or guest profile")
	}
	old := append([]Profile(nil), m.r.Profiles...)
	for i, p := range m.r.Profiles {
		if p.ID == id {
			m.r.Profiles = append(m.r.Profiles[:i], m.r.Profiles[i+1:]...)
			break
		}
	}
	if err := m.persistLocked(); err != nil {
		m.r.Profiles = old
		return err
	}
	return nil
}

func (m *Manager) persistLocked() error {
	if err := os.MkdirAll(filepath.Dir(m.path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(m.r, "", "  ")
	if err != nil {
		return err
	}
	tmp := m.path + ".tmp"
	if err = os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, m.path)
}
