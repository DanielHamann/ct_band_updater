package main

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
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

// runRecorder is a runOutput that keeps what a run sends to the frontend.
type runRecorder struct {
	mu    sync.Mutex
	logs  []string
	dones []RunResult
	done  chan struct{}
}

func newRunRecorder() *runRecorder { return &runRecorder{done: make(chan struct{}, 10)} }

func (r *runRecorder) Log(msg string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.logs = append(r.logs, msg)
}

func (r *runRecorder) Done(result RunResult) {
	r.mu.Lock()
	r.dones = append(r.dones, result)
	r.mu.Unlock()
	r.done <- struct{}{}
}

// wait blocks until the run sent run:done, then returns logs and results.
func (r *runRecorder) wait(t *testing.T) ([]string, []RunResult) {
	t.Helper()
	select {
	case <-r.done:
	case <-time.After(5 * time.Second):
		t.Fatal("run:done never arrived")
	}
	time.Sleep(20 * time.Millisecond) // a second run:done would arrive here
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.logs...), append([]RunResult(nil), r.dones...)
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
	return newApp(store, src.newClient, newRunRecorder()), src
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

func TestRunUpdateWithoutAPIKeyLogsOnceAndFinishes(t *testing.T) {
	app, src := newTestApp(t, "https://example.church.tools", "")
	rec := app.out.(*runRecorder)

	app.RunUpdate()
	logs, dones := rec.wait(t)

	if want := []string{"FEHLER: " + msgNoAPIKey}; !reflect.DeepEqual(logs, want) {
		t.Errorf("logs = %q, want %q", logs, want)
	}
	if want := []RunResult{{Errors: 1}}; !reflect.DeepEqual(dones, want) {
		t.Errorf("run:done = %+v, want %+v", dones, want)
	}
	if src.calls != 0 {
		t.Errorf("client created %d times, want 0", src.calls)
	}
}

func TestRunUpdatePassesStoredDataToTheRun(t *testing.T) {
	app, src := newTestApp(t, "https://example.church.tools", "secret")
	rec := app.out.(*runRecorder)
	src.client = newFakeCTClient(CTEvent{ID: 42, Name: "Gottesdienst", StartDate: "2026-01-04T10:00:00Z"})
	must(t, app.SaveMusikteam([]string{"Band A"}, []Dienst{{ID: "1", Label: "Gesang", Persons: map[string]string{"Band A": "100;200"}}}))
	must(t, app.SetEinsaetze([]Einsatz{{EventID: 42, Datum: "04.01.2026", Musikteam: "Band A"}}))
	must(t, app.SetTeamleiter(map[string]TeamleiterEntry{"Band A": {FactID: 5, Value: "Max"}}))

	app.RunUpdate()
	logs, dones := rec.wait(t)

	fake := src.client
	if len(fake.slotAdds) != 1 || fake.slotAdds[0].Additions[1] != 2 {
		t.Errorf("slots = %+v, want two Gesang slots on event 42", fake.slotAdds)
	}
	if len(fake.reqUpdates) != 2 || fake.reqUpdates[0].PersonID != 100 || fake.reqUpdates[1].PersonID != 200 {
		t.Errorf("requests = %+v, want persons 100 and 200", fake.reqUpdates)
	}
	if len(fake.factUpdates) != 1 || fake.factUpdates[0].Value != "Max" {
		t.Errorf("facts = %+v, want Teamleiter Max", fake.factUpdates)
	}
	if len(dones) != 1 || dones[0].Updated != 2 || dones[0].Errors != 0 {
		t.Errorf("run:done = %+v, want one result with Updated 2 and no errors", dones)
	}
	if len(logs) == 0 {
		t.Error("want log lines from the run")
	}
}

func TestRunUpdateFinishesOnceWhenTheRunFails(t *testing.T) {
	app, src := newTestApp(t, "https://example.church.tools", "secret")
	rec := app.out.(*runRecorder)
	src.client.fetchEventsErr = errors.New("HTTP 500")
	must(t, app.SetEinsaetze([]Einsatz{{EventID: 42, Datum: "04.01.2026", Musikteam: "Band A"}}))

	app.RunUpdate()
	_, dones := rec.wait(t)

	if len(dones) != 1 || dones[0].Errors == 0 {
		t.Errorf("run:done = %+v, want exactly one result with errors", dones)
	}
}

func TestRunUpdateFinishesOnceWhenTheRunPanics(t *testing.T) {
	app, src := newTestApp(t, "https://example.church.tools", "secret")
	rec := app.out.(*runRecorder)
	src.client.fetchEventsPanic = true
	must(t, app.SetEinsaetze([]Einsatz{{EventID: 42, Datum: "04.01.2026", Musikteam: "Band A"}}))

	app.RunUpdate()
	logs, dones := rec.wait(t)

	if want := []RunResult{{Errors: 1}}; !reflect.DeepEqual(dones, want) {
		t.Errorf("run:done = %+v, want %+v", dones, want)
	}
	if len(logs) == 0 || !strings.HasPrefix(logs[len(logs)-1], "FEHLER:") {
		t.Errorf("last log = %q, want a FEHLER line", logs)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
