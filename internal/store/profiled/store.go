// Code generated from store.Store; DO NOT EDIT.
package profiled

import (
	"Cryon2/internal/domain"
	"Cryon2/internal/store"
	"Cryon2/internal/store/sqlite"
	"context"
	"sync"
	"time"
)

type Store struct {
	mu               sync.RWMutex
	current          store.Store
	onFavoriteCommit func()
}

func New(s store.Store) *Store { return &Store{current: s} }
func (s *Store) Swap(next store.Store, commit func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := commit(); err != nil {
		return err
	}
	old := s.current
	s.current = next
	_ = old.Close()
	return nil
}
func (s *Store) With(fn func(store.Store) error) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return fn(s.current)
}
func (s *Store) Init(ctx context.Context) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.Init(ctx)
}
func (s *Store) Close() error { s.mu.RLock(); defer s.mu.RUnlock(); return s.current.Close() }
func (s *Store) FavoriteAdd(ctx context.Context, t domain.Track) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	err := s.current.FavoriteAdd(ctx, t)
	if err == nil && s.onFavoriteCommit != nil {
		s.onFavoriteCommit()
	}
	return err
}
func (s *Store) FavoriteRemove(ctx context.Context, service domain.ServiceID, trackID string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	err := s.current.FavoriteRemove(ctx, service, trackID)
	if err == nil && s.onFavoriteCommit != nil {
		s.onFavoriteCommit()
	}
	return err
}

// The callback must not block or re-enter the store. It runs after commit.
func (s *Store) SetOnFavoriteCommit(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onFavoriteCommit = fn
}
func (s *Store) FavoriteList(ctx context.Context) ([]domain.Track, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.FavoriteList(ctx)
}
func (s *Store) TokenGet(ctx context.Context, service domain.ServiceID) (store.Token, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.TokenGet(ctx, service)
}
func (s *Store) TokenUpsert(ctx context.Context, service domain.ServiceID, token store.Token) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.TokenUpsert(ctx, service, token)
}
func (s *Store) SettingGet(ctx context.Context, key string) (string, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.SettingGet(ctx, key)
}
func (s *Store) SettingSet(ctx context.Context, key string, value string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	err := s.current.SettingSet(ctx, key, value)
	if err == nil && s.onFavoriteCommit != nil && (sqlite.CloudPreferenceKey(key) || key == "reco.feedback" || key == "intelligence.private.reactions") {
		s.onFavoriteCommit()
	}
	return err
}
func (s *Store) RecoCacheGet(ctx context.Context, key string) (string, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.RecoCacheGet(ctx, key)
}
func (s *Store) RecoCacheSet(ctx context.Context, key string, value string, ttl time.Duration) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.RecoCacheSet(ctx, key, value, ttl)
}
func (s *Store) LocalFolderAdd(ctx context.Context, path string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.LocalFolderAdd(ctx, path)
}
func (s *Store) LocalFolderRemove(ctx context.Context, path string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.LocalFolderRemove(ctx, path)
}
func (s *Store) LocalFolderList(ctx context.Context) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.LocalFolderList(ctx)
}
func (s *Store) LocalTrackReplaceAll(ctx context.Context, tracks []store.LocalTrackRow) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.LocalTrackReplaceAll(ctx, tracks)
}
func (s *Store) LocalTrackList(ctx context.Context) ([]store.LocalTrackRow, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.LocalTrackList(ctx)
}
func (s *Store) HistoryAdd(ctx context.Context, t domain.Track) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	err := s.current.HistoryAdd(ctx, t)
	if err == nil && s.onFavoriteCommit != nil {
		s.onFavoriteCommit()
	}
	return err
}
func (s *Store) HistoryList(ctx context.Context, limit int) ([]store.HistoryRow, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.HistoryList(ctx, limit)
}
func (s *Store) HistoryClear(ctx context.Context) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	err := s.current.HistoryClear(ctx)
	if err == nil && s.onFavoriteCommit != nil {
		s.onFavoriteCommit()
	}
	return err
}
func (s *Store) NotificationAdd(ctx context.Context, n store.NotificationRow) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.NotificationAdd(ctx, n)
}
func (s *Store) NotificationList(ctx context.Context, limit int) ([]store.NotificationRow, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.NotificationList(ctx, limit)
}
func (s *Store) NotificationMarkAllRead(ctx context.Context) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.NotificationMarkAllRead(ctx)
}
func (s *Store) NotificationRemove(ctx context.Context, id string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.NotificationRemove(ctx, id)
}
func (s *Store) NotificationClear(ctx context.Context) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.NotificationClear(ctx)
}
func (s *Store) PlaylistCreate(ctx context.Context, title, description string) (domain.UserPlaylist, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	value, err := s.current.PlaylistCreate(ctx, title, description)
	if err == nil && s.onFavoriteCommit != nil {
		s.onFavoriteCommit()
	}
	return value, err
}
func (s *Store) PlaylistList(ctx context.Context) ([]domain.UserPlaylist, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.PlaylistList(ctx)
}
func (s *Store) PlaylistUpdate(ctx context.Context, id, title, description string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	err := s.current.PlaylistUpdate(ctx, id, title, description)
	if err == nil && s.onFavoriteCommit != nil {
		s.onFavoriteCommit()
	}
	return err
}
func (s *Store) PlaylistDelete(ctx context.Context, id string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	err := s.current.PlaylistDelete(ctx, id)
	if err == nil && s.onFavoriteCommit != nil {
		s.onFavoriteCommit()
	}
	return err
}
func (s *Store) PlaylistTracks(ctx context.Context, playlistID string) ([]domain.Track, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.PlaylistTracks(ctx, playlistID)
}
func (s *Store) PlaylistAddTrack(ctx context.Context, playlistID string, t domain.Track) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	err := s.current.PlaylistAddTrack(ctx, playlistID, t)
	if err == nil && s.onFavoriteCommit != nil {
		s.onFavoriteCommit()
	}
	return err
}
func (s *Store) PlaylistRemoveTrack(ctx context.Context, playlistID string, service domain.ServiceID, trackID string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	err := s.current.PlaylistRemoveTrack(ctx, playlistID, service, trackID)
	if err == nil && s.onFavoriteCommit != nil {
		s.onFavoriteCommit()
	}
	return err
}
func (s *Store) PlaylistReorder(ctx context.Context, playlistID string, keys []store.PlaylistTrackKey) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	err := s.current.PlaylistReorder(ctx, playlistID, keys)
	if err == nil && s.onFavoriteCommit != nil {
		s.onFavoriteCommit()
	}
	return err
}
func (s *Store) ResetAllData(ctx context.Context) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.ResetAllData(ctx)
}
func (s *Store) AccountRegister(ctx context.Context, login, email, passwordHash string) (store.Account, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.AccountRegister(ctx, login, email, passwordHash)
}
func (s *Store) AccountLogin(ctx context.Context, login string) (store.Account, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.AccountLogin(ctx, login)
}
func (s *Store) AccountActivate(ctx context.Context, accountID string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.AccountActivate(ctx, accountID)
}
func (s *Store) AccountSetGuest(ctx context.Context) (store.Account, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.AccountSetGuest(ctx)
}
func (s *Store) AccountCurrent(ctx context.Context) (store.Account, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.AccountCurrent(ctx)
}
func (s *Store) AccountLogout(ctx context.Context) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.AccountLogout(ctx)
}
func (s *Store) JobEnqueue(ctx context.Context, job store.Job) (store.Job, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.JobEnqueue(ctx, job)
}
func (s *Store) JobList(ctx context.Context, limit int) ([]store.Job, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.JobList(ctx, limit)
}
func (s *Store) JobClaimNext(ctx context.Context, nowMs int64) (store.Job, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.JobClaimNext(ctx, nowMs)
}
func (s *Store) JobProgress(ctx context.Context, id string, progress float64, message string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.JobProgress(ctx, id, progress, message)
}
func (s *Store) JobFinish(ctx context.Context, id string, state store.JobState, message, errorMessage string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.JobFinish(ctx, id, state, message, errorMessage)
}
func (s *Store) JobCancel(ctx context.Context, id string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current.JobCancel(ctx, id)
}
