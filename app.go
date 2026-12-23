package main

import (
	"context"
	"errors"
	"strings"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type App struct {
	ctx       context.Context
	store     *DataStore
	newClient func(ctURL, apiKey string) CTClient
}

// NewApp uses the data file, the system keyring and the real ChurchTools API.
func NewApp() *App {
	return newApp(NewDataStore(), func(ctURL, apiKey string) CTClient {
		return NewCTClient(ctURL, apiKey)
	})
}

// newApp keeps its data in store and talks to ChurchTools through newClient.
func newApp(store *DataStore, newClient func(ctURL, apiKey string) CTClient) *App {
	return &App{store: store, newClient: newClient}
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

func (a *App) RunUpdate() {
	go func() {
		logFn := func(msg string) { runtime.EventsEmit(a.ctx, "run:log", msg) }

		client, err := a.client()
		if err != nil {
			logFn("FEHLER: " + err.Error())
			runtime.EventsEmit(a.ctx, "run:done", RunResult{Errors: 1})
			return
		}

		result := runUpdateProcess(
			client,
			a.store.GetEinsaetze(),
			a.store.GetDienste(),
			a.store.GetTeams(),
			a.store.GetTeamleiter(),
			logFn,
		)
		runtime.EventsEmit(a.ctx, "run:done", result)
	}()
}
