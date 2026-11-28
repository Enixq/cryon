package core

import (
	"Cryon2/internal/domain"
	"Cryon2/internal/profiles"
	"Cryon2/internal/store"
	"Cryon2/internal/store/profiled"
	"Cryon2/internal/store/sqlite"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCloudAccountRoundTripIsolation(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/login":
			var in struct {
				Login string `json:"login"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			_ = json.NewEncoder(w).Encode(map[string]string{"userId": in.Login, "accessToken": "access-" + in.Login, "refreshToken": "refresh-" + in.Login})
		case "/api/v1/auth/logout":
			w.WriteHeader(204)
		case "/api/v1/account":
			user := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer access-")
			_ = json.NewEncoder(w).Encode(map[string]string{"userId": user, "email": user + "@example.com"})
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	old := http.DefaultTransport
	http.DefaultTransport = srv.Client().Transport
	defer func() { http.DefaultTransport = old }()
	dir := t.TempDir()
	m, err := profiles.Open(filepath.Join(dir, "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	guest := sqlite.OpenPath(filepath.Join(dir, "cryon.db"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err = guest.Init(ctx); err != nil {
		t.Fatal(err)
	}
	a := &App{ctx: ctx, profiles: m, profileDir: dir, store: profiled.New(guest), platform: nullHost{}}
	defer a.store.Close()
	defer func() {
		if a.workerCancel != nil {
			a.workerCancel()
			<-a.workerDone
		}
	}()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(a.store.FavoriteAdd(ctx, domain.Track{Service: domain.ServiceYouTube, ID: "guest", Title: "guest"}))
	account, err := a.CurrentAccount()
	if err != nil || account != nil {
		t.Fatalf("unexpected initial session: %+v %v", account, err)
	}
	_, err = a.ContinueAsGuest()
	check(err)
	account, err = a.CurrentAccount()
	if err != nil || account == nil || !account.IsGuest {
		t.Fatalf("guest session not restored: %+v %v", account, err)
	}
	check(a.CloudLogin(srv.URL, "A", "", "password", false))
	account, err = a.CurrentAccount()
	if err != nil || account == nil || account.IsGuest || account.Login != "A" {
		t.Fatalf("login session not restored: %+v %v", account, err)
	}
	pa, _ := a.CloudActiveProfile()
	check(a.store.FavoriteAdd(ctx, domain.Track{Service: domain.ServiceYouTube, ID: "A", Title: "A"}))
	check(a.store.SettingSet(ctx, "theme", "A"))
	check(a.CloudImportGuestFavorites())
	check(a.CloudImportGuestFavorites())
	assertQueue := func(want int) {
		t.Helper()
		check(a.store.(*profiled.Store).With(func(st store.Store) error {
			events, err := st.(*sqlite.Store).CloudOutboxList(ctx, 100)
			if err == nil && len(events) != want {
				t.Fatalf("queue got %d want %d", len(events), want)
			}
			return err
		}))
	}
	assertQueue(2)
	check(a.CloudLogout())
	g, _ := a.store.FavoriteList(ctx)
	if len(g) != 1 || g[0].ID != "guest" {
		t.Fatal(g)
	}
	check(a.CloudLogin(srv.URL, "B", "", "password", false))
	b, _ := a.store.FavoriteList(ctx)
	if len(b) != 0 {
		t.Fatal("A data leaked", b)
	}
	if _, ok, _ := a.store.SettingGet(ctx, "theme"); ok {
		t.Fatal("A settings leaked")
	}
	assertQueue(0)
	check(a.store.FavoriteAdd(ctx, domain.Track{Service: domain.ServiceYouTube, ID: "B", Title: "B"}))
	assertQueue(1)
	check(a.CloudLogout())
	check(a.CloudLogin(srv.URL, "A", "", "password", false))
	again, _ := a.CloudActiveProfile()
	if again.ID != pa.ID {
		t.Fatal("profile not reused")
	}
	tracks, _ := a.store.FavoriteList(ctx)
	if len(tracks) != 1 || tracks[0].ID != "A" {
		t.Fatal(tracks)
	}
	theme, _, _ := a.store.SettingGet(ctx, "theme")
	if theme != "A" {
		t.Fatal(theme)
	}
	assertQueue(2)
	token, _, _ := a.store.SettingGet(ctx, cloudTokenSetting)
	if token != "access-A" {
		t.Fatal("wrong account token")
	}
	if len(a.CloudProfiles()) != 3 {
		t.Fatal("duplicate profiles")
	}
	// Switching keeps the saved session, unlike explicit logout.
	check(a.CloudLogin(srv.URL, "B", "", "password", false))
	check(a.CloudSwitchProfile(pa.ID))
	token, _, _ = a.store.SettingGet(ctx, cloudTokenSetting)
	if token != "access-A" {
		t.Fatal("switch lost saved session")
	}
	saved, err := a.CloudSavedProfiles()
	check(err)
	sessions := 0
	for _, p := range saved {
		if !p.Guest && p.HasSession {
			sessions++
		}
	}
	if sessions != 2 {
		t.Fatal("saved profiles missing sessions")
	}
	_, err = a.ContinueAsGuest()
	check(err)
	active, err := a.CloudActiveProfile()
	check(err)
	account, err = a.CurrentAccount()
	if err != nil || !active.Guest || account == nil || !account.IsGuest {
		t.Fatalf("continue as guest kept cloud session: %+v %+v %v", active, account, err)
	}
}

func TestCloudSyncPaginationAndNoEcho(t *testing.T) {
	pulls := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer account-A" {
			t.Error("wrong credentials")
		}
		if r.URL.Path == "/api/v1/sync/push" {
			var in struct {
				Events []sqlite.CloudEvent `json:"events"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			ids := []string{}
			for _, e := range in.Events {
				if e.EntityType != "favorite" {
					t.Error("missing entity type")
				}
				ids = append(ids, e.EventID.String())
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"acked": ids})
			return
		}
		pulls++
		operation := "add"
		if pulls == 2 {
			operation = "remove"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"nextCursor": pulls, "hasMore": pulls == 1, "events": []map[string]any{{"entityType": "favorite", "service": "youtube", "trackId": "remote", "operation": operation, "payload": map[string]any{"title": "remote"}}}})
	}))
	defer srv.Close()
	old := http.DefaultTransport
	http.DefaultTransport = srv.Client().Transport
	defer func() { http.DefaultTransport = old }()
	ctx := context.Background()
	st := sqlite.OpenPath(filepath.Join(t.TempDir(), "db"))
	if err := st.Init(ctx); err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SaveCloudSession(ctx, srv.URL, "A", "account-A", ""); err != nil {
		t.Fatal(err)
	}
	if err := st.FavoriteAdd(ctx, domain.Track{Service: domain.ServiceYouTube, ID: "local"}); err != nil {
		t.Fatal(err)
	}
	a := &App{ctx: ctx, store: profiled.New(st), platform: nullHost{}}
	if err := a.CloudSyncOnce(); err != nil {
		t.Fatal(err)
	}
	events, err := st.CloudOutboxList(ctx, 100)
	if err != nil || len(events) != 0 {
		t.Fatal("outbox not acknowledged or pull echoed", events, err)
	}
	tracks, _ := st.FavoriteList(ctx)
	if len(tracks) != 1 || tracks[0].ID != "local" {
		t.Fatal(tracks)
	}
	cursor, _, _ := st.SettingGet(ctx, cloudCursorSetting)
	if cursor != "2" || pulls != 2 {
		t.Fatal(cursor, pulls)
	}
}

func TestProfileSwitchWaitsForWholeOperation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dir := t.TempDir()
	m, err := profiles.Open(filepath.Join(dir, "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	guest, _ := m.Active()
	target, err := m.Add("A", false)
	if err != nil {
		t.Fatal(err)
	}
	st := sqlite.OpenPath(filepath.Join(dir, "cryon.db"))
	if err = st.Init(ctx); err != nil {
		t.Fatal(err)
	}
	a := &App{ctx: ctx, profiles: m, profileDir: dir, store: profiled.New(st), platform: nullHost{}}
	defer a.store.Close()
	release := GuardProfileOperation(a)
	finished := make(chan error, 1)
	go func() { finished <- a.selectCloudProfile(target) }()
	select {
	case err := <-finished:
		release()
		t.Fatalf("switch crossed active operation: %v", err)
	case <-time.After(40 * time.Millisecond):
	}
	p, _ := m.Active()
	if p.ID != guest.ID {
		release()
		t.Fatal("profile changed too early")
	}
	if err = a.store.FavoriteAdd(ctx, domain.Track{Service: domain.ServiceYouTube, ID: "old-operation"}); err != nil {
		release()
		t.Fatal(err)
	}
	release()
	select {
	case err = <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("switch blocked")
	}
	favorites, _ := a.store.FavoriteList(ctx)
	if len(favorites) != 0 {
		t.Fatal("operation wrote to new profile")
	}
	old := sqlite.OpenPath(filepath.Join(dir, "cryon.db"))
	if err = old.Init(ctx); err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	favorites, _ = old.FavoriteList(ctx)
	if len(favorites) != 1 {
		t.Fatal("old data lost")
	}
}

func TestOutboxRetryDoesNotReorderMutations(t *testing.T) {
	ctx := context.Background()
	st := sqlite.OpenPath(filepath.Join(t.TempDir(), "db"))
	if err := st.Init(ctx); err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	track := domain.Track{Service: domain.ServiceYouTube, ID: "track"}
	if err := st.FavoriteAdd(ctx, track); err != nil {
		t.Fatal(err)
	}
	events, err := st.CloudOutboxList(ctx, 100)
	if err != nil || len(events) != 1 {
		t.Fatal(events, err)
	}
	if err = st.CloudOutboxFail(ctx, events[0].EventID, "offline", 5); err != nil {
		t.Fatal(err)
	}
	if err = st.FavoriteRemove(ctx, track.Service, track.ID); err != nil {
		t.Fatal(err)
	}
	pending, err := st.CloudOutboxList(ctx, 100)
	if err != nil || len(pending) != 0 {
		t.Fatal("later remove overtook retrying add", pending, err)
	}
}

func TestCloudSettingsAreNotExposedToUI(t *testing.T) {
	a := &App{}
	for _, key := range []string{"cloud.accessToken", "cloud.refreshToken", "cloud.userId", "cloud.url", "cloud.cursor"} {
		if _, err := a.GetSetting(key); err == nil || err.Error() != "private setting" {
			t.Fatal("Cloud setting readable", key, err)
		}
		if err := a.SetSetting(key, "other-account"); err == nil || err.Error() != "private setting" {
			t.Fatal("Cloud binding writable", key, err)
		}
	}
}

func TestCloudCurrentAccountRestoredAfterReopen(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	registryPath := filepath.Join(dir, "profiles.json")
	m, err := profiles.Open(registryPath)
	if err != nil {
		t.Fatal(err)
	}
	p, err := m.Add("saved-user", false)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.BindCloud(p.ID, "saved-cloud-id", "https://example.com"); err != nil {
		t.Fatal(err)
	}
	if err = m.Select(p.ID); err != nil {
		t.Fatal(err)
	}
	a := &App{ctx: ctx, profileDir: dir, profiles: m}
	st, err := a.profileDatabase(p)
	if err != nil {
		t.Fatal(err)
	}
	if err = st.Init(ctx); err != nil {
		t.Fatal(err)
	}
	if err = st.SaveCloudSession(ctx, "https://example.com", "saved-cloud-id", "access", "refresh"); err != nil {
		t.Fatal(err)
	}
	if err = st.SettingSet(ctx, "cloud.email", "saved@example.com"); err != nil {
		t.Fatal(err)
	}
	st.Close()
	// Reopen both persisted profile registry and SQLite as a fresh application would.
	a.profiles, err = profiles.Open(registryPath)
	if err != nil {
		t.Fatal(err)
	}
	active, _ := a.profiles.Active()
	st, err = a.profileDatabase(active)
	if err != nil {
		t.Fatal(err)
	}
	if err = st.Init(ctx); err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a.store = profiled.New(st)
	account, err := a.CurrentAccount()
	if err != nil || account == nil || account.IsGuest || account.Login != "saved-user" || account.Email != "saved@example.com" {
		t.Fatalf("restored account: %+v %v", account, err)
	}
	if err = st.ClearCloudSession(ctx); err != nil {
		t.Fatal(err)
	}
	account, err = a.CurrentAccount()
	if err != nil || account != nil {
		t.Fatal("cleared session restored as logged-in", account, err)
	}
}

func TestGuestSessionRestoredAfterReopen(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	registry := filepath.Join(dir, "profiles.json")
	m, err := profiles.Open(registry)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "cryon.db")
	st := sqlite.OpenPath(path)
	if err = st.Init(ctx); err != nil {
		t.Fatal(err)
	}
	a := &App{ctx: ctx, profiles: m, store: profiled.New(st)}
	guest, err := a.ContinueAsGuest()
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	m, err = profiles.Open(registry)
	if err != nil {
		t.Fatal(err)
	}
	st = sqlite.OpenPath(path)
	if err = st.Init(ctx); err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	restarted := &App{ctx: ctx, profiles: m, store: profiled.New(st)}
	account, err := restarted.CurrentAccount()
	if err != nil || account == nil || !account.IsGuest || account.ID != guest.ID {
		t.Fatalf("guest lost after restart: %+v %v", account, err)
	}
}
