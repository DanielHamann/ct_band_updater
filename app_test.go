package main

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

// The read-only parts of CTClient, so fakeCTClient satisfies the whole interface.

func (f *fakeCTClient) FetchEventFacts(eventID int) ([]EventFactDisplay, error) {
	return f.eventFacts[eventID], nil
}

func (f *fakeCTClient) FetchFacts() ([]CTFactDefinition, error) { return f.facts, nil }

func (f *fakeCTClient) FetchMasterData() (*CTMasterData, error) { return f.masterData, nil }

func (f *fakeCTClient) FetchPersons() ([]Person, error) {
	if f.fetchPersonsErr != nil {
		return nil, f.fetchPersonsErr
	}
	return f.persons, nil
}

// clientSource records how App asked for a client and hands out one fake.
type clientSource struct {
	client    *fakeCTClient
	calls     int
	gotURL    string
	gotAPIKey string
}

func (s *clientSource) newClient(ctURL, apiKey string) CTClient {
	s.calls++
	s.gotURL, s.gotAPIKey = ctURL, apiKey
	return s.client
}

// newTestApp builds an App on a temporary data file and an in-memory keyring.
func newTestApp(t *testing.T, ctURL, apiKey string) (*App, *clientSource) {
	t.Helper()
	store := newDataStore(filepath.Join(t.TempDir(), "data.json"), &fakeKeyring{})
	if err := store.SetCtURL(ctURL); err != nil {
		t.Fatal(err)
	}
	if apiKey != "" {
		if err := store.SetAPIKey(apiKey); err != nil {
			t.Fatal(err)
		}
	}
	src := &clientSource{client: newFakeCTClient()}
	return newApp(store, src.newClient), src
}

// fetchers calls every App method that talks to ChurchTools and returns its error.
var fetchers = map[string]func(a *App) error{
	"FetchMasterData": func(a *App) error { _, err := a.FetchMasterData(); return err },
	"FetchFacts":      func(a *App) error { _, err := a.FetchFacts(); return err },
	"FetchEventFacts": func(a *App) error { _, err := a.FetchEventFacts(1); return err },
	"FetchEvents":     func(a *App) error { _, err := a.FetchEvents("2026-01-01", "2026-02-01"); return err },
	"FetchPersons":    func(a *App) error { _, err := a.FetchPersons(); return err },
}

func TestFetchWithoutAPIKeyRefusesBeforeAnyRequest(t *testing.T) {
	for name, fetch := range fetchers {
		t.Run(name, func(t *testing.T) {
			app, src := newTestApp(t, "https://example.church.tools", "")
			err := fetch(app)
			if err == nil || err.Error() != msgNoAPIKey {
				t.Fatalf("err = %v, want %q", err, msgNoAPIKey)
			}
			if src.calls != 0 {
				t.Errorf("client created %d times, want 0", src.calls)
			}
		})
	}
}

func TestFetchWithoutURLRefusesBeforeAnyRequest(t *testing.T) {
	for name, fetch := range fetchers {
		t.Run(name, func(t *testing.T) {
			app, src := newTestApp(t, "", "secret")
			err := fetch(app)
			if err == nil || err.Error() != msgNoCtURL {
				t.Fatalf("err = %v, want %q", err, msgNoCtURL)
			}
			if src.calls != 0 {
				t.Errorf("client created %d times, want 0", src.calls)
			}
		})
	}
}

func TestFetchUsesStoredConnection(t *testing.T) {
	app, src := newTestApp(t, "https://example.church.tools/", "secret")
	src.client.facts = []CTFactDefinition{{ID: 7, Name: "Thema"}}

	facts, err := app.FetchFacts()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(facts, src.client.facts) {
		t.Errorf("facts = %v, want %v", facts, src.client.facts)
	}
	if src.gotURL != "https://example.church.tools" || src.gotAPIKey != "secret" {
		t.Errorf("client for (%q, %q), want stored URL and key", src.gotURL, src.gotAPIKey)
	}
}

func TestFetchPersonsStoresLoadedPersons(t *testing.T) {
	app, src := newTestApp(t, "https://example.church.tools", "secret")
	src.client.persons = []Person{{ID: 1, Name: "Anna Müller"}}

	persons, err := app.FetchPersons()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(persons, src.client.persons) {
		t.Errorf("returned %v, want %v", persons, src.client.persons)
	}
	if got := app.GetPersons(); !reflect.DeepEqual(got, src.client.persons) {
		t.Errorf("stored %v, want %v", got, src.client.persons)
	}
}

func TestFetchPersonsKeepsStoredPersonsOnError(t *testing.T) {
	app, src := newTestApp(t, "https://example.church.tools", "secret")
	before := []Person{{ID: 2, Name: "Ben Schmidt"}}
	app.store.SetPersons(before)
	src.client.fetchPersonsErr = errors.New("HTTP 500")

	if _, err := app.FetchPersons(); err == nil {
		t.Fatal("want error")
	}
	if got := app.GetPersons(); !reflect.DeepEqual(got, before) {
		t.Errorf("stored %v, want unchanged %v", got, before)
	}
}
