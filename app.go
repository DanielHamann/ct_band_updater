package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type App struct {
	ctx       context.Context
	store     *DataStore
	newClient func(ctURL, apiKey string) CTClient
	out       runOutput
}

// runOutput is where RunUpdate sends its log lines (run:log) and its
// result (run:done) for the frontend.
type runOutput interface {
	Log(msg string)
	Done(result RunResult)
}

// wailsOutput sends a run's output to the frontend as Wails events.
type wailsOutput struct{ app *App }

func (o wailsOutput) Log(msg string)        { runtime.EventsEmit(o.app.ctx, "run:log", msg) }
func (o wailsOutput) Done(result RunResult) { runtime.EventsEmit(o.app.ctx, "run:done", result) }

// NewApp uses the data file, the system keyring, the real ChurchTools API
// and Wails events.
func NewApp() *App {
	a := newApp(NewDataStore(), func(ctURL, apiKey string) CTClient {
		return NewCTClient(ctURL, apiKey)
	}, nil)
	a.out = wailsOutput{app: a}
	return a
}

// newApp keeps its data in store, talks to ChurchTools through newClient
// and sends the output of a run to out.
func newApp(store *DataStore, newClient func(ctURL, apiKey string) CTClient, out runOutput) *App {
	return &App{store: store, newClient: newClient, out: out}
}

const msgNoAPIKey = "Kein API-Schlüssel gesetzt (Einstellungen)."

// client is the only place App gets a ChurchTools client. It refuses, without
// sending a request, while the API key or the ChurchTools URL is missing.
func (a *App) client() (CTClient, error) {
	apiKey := a.store.GetAPIKey()
	if apiKey == "" {
		return nil, errors.New(msgNoAPIKey)
	}
	ctURL := a.store.GetCtURL()
	if !strings.HasPrefix(ctURL, "http://") && !strings.HasPrefix(ctURL, "https://") {
		return nil, errors.New(msgNoCtURL)
	}
	return a.newClient(ctURL, apiKey), nil
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

// --- Settings ---

func (a *App) GetSettings() map[string]interface{} {
	return map[string]interface{}{
		"ctURL":       a.store.GetCtURL(),
		"apiKey":      a.store.GetAPIKey(),
		"storeAPIKey": a.store.GetStoreAPIKey(),
	}
}

func (a *App) SaveSettings(ctURL string, apiKey string, storeKey bool) error {
	if err := a.store.SetCtURL(ctURL); err != nil {
		return err
	}
	if err := a.store.SetStoreAPIKey(storeKey); err != nil {
		return err
	}
	if storeKey {
		return a.store.SetAPIKey(apiKey)
	}
	a.store.DeleteAPIKey()
	return nil
}

// --- Musikteam ---

func (a *App) GetMusikteam() map[string]interface{} {
	return map[string]interface{}{
		"teams":   a.store.GetTeams(),
		"dienste": a.store.GetDienste(),
	}
}

func (a *App) SaveMusikteam(teams []string, dienste []Dienst) error {
	if err := a.store.SetTeams(teams); err != nil {
		return err
	}
	return a.store.SetDienste(dienste)
}

func (a *App) FetchMasterData() (*CTMasterData, error) {
	client, err := a.client()
	if err != nil {
		return nil, err
	}
	return client.FetchMasterData()
}

func (a *App) FetchFacts() ([]CTFactDefinition, error) {
	client, err := a.client()
	if err != nil {
		return nil, err
	}
	return client.FetchFacts()
}

func (a *App) FetchEventFacts(eventID int) ([]EventFactDisplay, error) {
	client, err := a.client()
	if err != nil {
		return nil, err
	}
	return client.FetchEventFacts(eventID)
}

func (a *App) FetchEvents(from, to string) ([]CTEvent, error) {
	client, err := a.client()
	if err != nil {
		return nil, err
	}
	return client.FetchEvents(from, to)
}

func (a *App) GetPersons() []Person {
	return a.store.GetPersons()
}

func (a *App) FetchPersons() ([]Person, error) {
	client, err := a.client()
	if err != nil {
		return nil, err
	}
	persons, err := client.FetchPersons()
	if err != nil {
		return nil, err
	}
	a.store.SetPersons(persons)
	return persons, nil
}

// --- Einsaetze ---

func (a *App) GetEinsaetze() []Einsatz {
	return a.store.GetEinsaetze()
}

func (a *App) SetEinsaetze(einsaetze []Einsatz) error {
	return a.store.SetEinsaetze(einsaetze)
}

// --- Teamleiter ---

func (a *App) GetTeamleiter() map[string]TeamleiterEntry {
	return a.store.GetTeamleiter()
}

func (a *App) SetTeamleiter(tl map[string]TeamleiterEntry) error {
	return a.store.SetTeamleiter(tl)
}

// --- Run ---

// RunUpdate starts the update run in the background. It sends run:log lines
// and exactly one run:done, even if the run fails or panics, so the
// frontend can enable its button again.
func (a *App) RunUpdate() {
	go func() {
		result := RunResult{Errors: 1}
		defer func() {
			if r := recover(); r != nil {
				a.out.Log(fmt.Sprintf("FEHLER: Abbruch durch internen Fehler: %v", r))
				result = RunResult{Errors: 1}
			}
			a.out.Done(result)
		}()

		client, err := a.client()
		if err != nil {
			a.out.Log("FEHLER: " + err.Error())
			return
		}

		result = runUpdateProcess(
			client,
			a.store.GetEinsaetze(),
			a.store.GetDienste(),
			a.store.GetTeams(),
			a.store.GetTeamleiter(),
			a.out.Log,
		)
	}()
}
