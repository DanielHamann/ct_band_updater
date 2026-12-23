package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// fakeCTClient implements ctRunClient with an in-memory "server" state,
// so runUpdateProcess can be exercised without a live ChurchTools instance.
type fakeCTClient struct {
	events []CTEvent

	factUpdates []factUpdateCall
	slotAdds    []slotAddCall
	reqUpdates  []reqUpdateCall

	nextServiceInstanceID int

	// Injected errors: fetchEventsErr fails FetchEvents, the maps fail a call for one event ID.
	fetchEventsErr error
	fetchEventErr  map[int]error
	addSlotsErr    map[int]error
	updateReqErr   map[int]error
	updateFactErr  map[int]error

	// Read-only data for the App tests (app_test.go).
	eventFacts      map[int][]EventFactDisplay
	facts           []CTFactDefinition
	masterData      *CTMasterData
	persons         []Person
	fetchPersonsErr error

	// fetchEventsPanic makes FetchEvents panic, to test that a run always finishes.
	fetchEventsPanic bool
}

type factUpdateCall struct {
	EventID, FactID int
	Value           string
}

type slotAddCall struct {
	EventID   int
	Additions map[int]int
}

type reqUpdateCall struct {
	EventID, RequestID, PersonID int
}

func newFakeCTClient(events ...CTEvent) *fakeCTClient {
	maxID := 0
	for _, e := range events {
		for _, s := range e.EventServices {
			if s.ID > maxID {
				maxID = s.ID
			}
		}
	}
	return &fakeCTClient{events: events, nextServiceInstanceID: maxID + 1}
}

func (f *fakeCTClient) indexOf(eventID int) int {
	for i := range f.events {
		if f.events[i].ID == eventID {
			return i
		}
	}
	return -1
}

func (f *fakeCTClient) FetchEvents(from, to string) ([]CTEvent, error) {
	if f.fetchEventsPanic {
		panic("fake: FetchEvents")
	}
	if f.fetchEventsErr != nil {
		return nil, f.fetchEventsErr
	}
	out := make([]CTEvent, len(f.events))
	copy(out, f.events)
	return out, nil
}

func (f *fakeCTClient) FetchEvent(eventID int) (*CTEvent, error) {
	if err := f.fetchEventErr[eventID]; err != nil {
		return nil, err
	}
	i := f.indexOf(eventID)
	if i < 0 {
		return nil, fmt.Errorf("fake: event %d not found", eventID)
	}
	ev := f.events[i]
	return &ev, nil
}

func (f *fakeCTClient) AddServiceSlotsToEvent(eventID int, additions map[int]int) error {
	f.slotAdds = append(f.slotAdds, slotAddCall{eventID, additions})
	if err := f.addSlotsErr[eventID]; err != nil {
		return err
	}
	i := f.indexOf(eventID)
	if i < 0 {
		return fmt.Errorf("fake: event %d not found", eventID)
	}
	for sid, count := range additions {
		for n := 0; n < count; n++ {
			f.events[i].EventServices = append(f.events[i].EventServices, CTEventService{
				ID:        f.nextServiceInstanceID,
				ServiceID: sid,
				Name:      fmt.Sprintf("Service %d", sid),
			})
			f.nextServiceInstanceID++
		}
	}
	return nil
}

func (f *fakeCTClient) UpdateServiceRequest(eventID, requestID, personID int) error {
	f.reqUpdates = append(f.reqUpdates, reqUpdateCall{eventID, requestID, personID})
	return f.updateReqErr[eventID]
}

func (f *fakeCTClient) UpdateEventFact(eventID, factID int, value string) error {
	f.factUpdates = append(f.factUpdates, factUpdateCall{eventID, factID, value})
	return f.updateFactErr[eventID]
}

func collectLogs() (func(string), *[]string) {
	logs := []string{}
	return func(s string) { logs = append(logs, s) }, &logs
}

func containsLog(logs []string, substr string) bool {
	for _, l := range logs {
		if strings.Contains(l, substr) {
			return true
		}
	}
	return false
}

func TestRunUpdateProcess_MatchesByEventID_CreatesSlotsAndAssignsPersons(t *testing.T) {
	fake := newFakeCTClient(CTEvent{ID: 42, Name: "Gottesdienst", StartDate: "2026-01-04T10:00:00Z"})
	dienste := []Dienst{{ID: "1", Label: "Gesang", Persons: map[string]string{"Band A": "100;200"}}}
	logFn, _ := collectLogs()

	result := runUpdateProcess(fake, []Einsatz{{EventID: 42, Datum: "04.01.2026", Musikteam: "Band A"}}, dienste, []string{"Band A"}, map[string]TeamleiterEntry{}, logFn)

	if len(fake.slotAdds) != 1 || fake.slotAdds[0].EventID != 42 || fake.slotAdds[0].Additions[1] != 2 {
		t.Fatalf("expected AddServiceSlotsToEvent(42, {1: 2}), got %+v", fake.slotAdds)
	}
	if len(fake.reqUpdates) != 2 {
		t.Fatalf("expected 2 UpdateServiceRequest calls, got %d: %+v", len(fake.reqUpdates), fake.reqUpdates)
	}
	if fake.reqUpdates[0].PersonID != 100 || fake.reqUpdates[1].PersonID != 200 {
		t.Fatalf("expected persons assigned in order 100, 200, got %+v", fake.reqUpdates)
	}
	if result.Updated != 2 || result.Errors != 0 {
		t.Fatalf("expected RunResult{Updated: 2, Errors: 0}, got %+v", result)
	}
}

func TestRunUpdateProcess_MatchesByDate(t *testing.T) {
	fake := newFakeCTClient(CTEvent{ID: 7, Name: "Gottesdienst", StartDate: "2026-02-15T09:00:00Z"})
	teamleiter := map[string]TeamleiterEntry{"Band A": {FactID: 5, Value: "Max"}}
	logFn, _ := collectLogs()

	runUpdateProcess(fake, []Einsatz{{EventID: 0, Datum: "15.02.2026", Musikteam: "Band A"}}, nil, []string{"Band A"}, teamleiter, logFn)

	if len(fake.factUpdates) != 1 || fake.factUpdates[0].EventID != 7 || fake.factUpdates[0].Value != "Max" {
		t.Fatalf("expected UpdateEventFact(7, 5, \"Max\") via date match, got %+v", fake.factUpdates)
	}
}

func TestRunUpdateProcess_WarnsOnUnconfiguredTeam(t *testing.T) {
	fake := newFakeCTClient(CTEvent{ID: 1, Name: "Gottesdienst", StartDate: "2026-03-01T09:00:00Z"})
	logFn, logs := collectLogs()

	result := runUpdateProcess(fake, []Einsatz{{EventID: 1, Datum: "01.03.2026", Musikteam: "Unbekanntes Team"}}, nil, []string{"Band A"}, nil, logFn)

	if len(fake.factUpdates)+len(fake.slotAdds)+len(fake.reqUpdates) != 0 {
		t.Fatalf("expected no client calls for an unconfigured team, got facts=%+v slots=%+v reqs=%+v", fake.factUpdates, fake.slotAdds, fake.reqUpdates)
	}
	if !containsLog(*logs, "nicht konfiguriert") {
		t.Fatalf("expected a log line about the team not being configured, got %v", *logs)
	}
	if result.Errors != 0 {
		t.Fatalf("expected an unconfigured team to be a skip, not an error, got %+v", result)
	}
}

func TestRunUpdateProcess_SkipsWhenNotEnoughPersons(t *testing.T) {
	fake := newFakeCTClient(CTEvent{
		ID:            9,
		Name:          "Gottesdienst",
		StartDate:     "2026-04-05T09:00:00Z",
		EventServices: []CTEventService{{ID: 501, ServiceID: 1, Name: "Gesang"}, {ID: 502, ServiceID: 1, Name: "Gesang"}},
	})
	dienste := []Dienst{{ID: "1", Label: "Gesang", Persons: map[string]string{"Band A": "100"}}}
	logFn, logs := collectLogs()

	result := runUpdateProcess(fake, []Einsatz{{EventID: 9, Datum: "05.04.2026", Musikteam: "Band A"}}, dienste, []string{"Band A"}, nil, logFn)

	if len(fake.slotAdds) != 0 {
		t.Fatalf("expected no new slots to be created (2 already exist), got %+v", fake.slotAdds)
	}
	if len(fake.reqUpdates) != 1 || fake.reqUpdates[0].PersonID != 100 {
		t.Fatalf("expected exactly 1 UpdateServiceRequest for the configured person, got %+v", fake.reqUpdates)
	}
	if !containsLog(*logs, "ÜBERSPRUNGEN") {
		t.Fatalf("expected a log line about the skipped second slot, got %v", *logs)
	}
	if result.Updated != 1 || result.Errors != 0 {
		t.Fatalf("expected RunResult{Updated: 1, Errors: 0}, got %+v", result)
	}
}

// twoEinsaetze is a run over two events on different days. Event 1 is processed first.
func twoEinsaetze() ([]CTEvent, []Einsatz, []Dienst, map[string]TeamleiterEntry) {
	events := []CTEvent{
		{ID: 1, Name: "Gottesdienst", StartDate: "2026-01-04T10:00:00Z"},
		{ID: 2, Name: "Gottesdienst", StartDate: "2026-01-11T10:00:00Z"},
	}
	einsaetze := []Einsatz{
		{EventID: 1, Datum: "04.01.2026", Musikteam: "Band A"},
		{EventID: 2, Datum: "11.01.2026", Musikteam: "Band A"},
	}
	dienste := []Dienst{{ID: "1", Label: "Gesang", Persons: map[string]string{"Band A": "100"}}}
	teamleiter := map[string]TeamleiterEntry{"Band A": {FactID: 5, Value: "Max"}}
	return events, einsaetze, dienste, teamleiter
}

func TestRunUpdateProcess_FetchEventsErrorStopsTheRun(t *testing.T) {
	events, einsaetze, dienste, teamleiter := twoEinsaetze()
	fake := newFakeCTClient(events...)
	fake.fetchEventsErr = errors.New("HTTP 500: kaputt")
	logFn, logs := collectLogs()

	result := runUpdateProcess(fake, einsaetze, dienste, []string{"Band A"}, teamleiter, logFn)

	if result.Errors != 1 || result.Updated != 0 {
		t.Fatalf("expected RunResult{Updated: 0, Errors: 1}, got %+v", result)
	}
	if len(fake.factUpdates)+len(fake.slotAdds)+len(fake.reqUpdates) != 0 {
		t.Fatalf("expected no writes after a failed fetch, got facts=%+v slots=%+v reqs=%+v", fake.factUpdates, fake.slotAdds, fake.reqUpdates)
	}
	if last := (*logs)[len(*logs)-1]; last != "FEHLER beim Abrufen der Events: HTTP 500: kaputt" {
		t.Fatalf("expected the run to end with the fetch error, got %v", *logs)
	}
}

func TestRunUpdateProcess_ErrorsCountAndTheRunContinues(t *testing.T) {
	cases := []struct {
		name   string
		inject func(f *fakeCTClient)
		// updated is the number of persons assigned in event 1 despite the error.
		updated int
	}{
		{"adding slots", func(f *fakeCTClient) { f.addSlotsErr = map[int]error{1: errors.New("slots kaputt")} }, 0},
		{"reloading the event", func(f *fakeCTClient) { f.fetchEventErr = map[int]error{1: errors.New("reload kaputt")} }, 0},
		{"assigning a person", func(f *fakeCTClient) { f.updateReqErr = map[int]error{1: errors.New("person kaputt")} }, 0},
		{"updating the fact", func(f *fakeCTClient) { f.updateFactErr = map[int]error{1: errors.New("fakt kaputt")} }, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			events, einsaetze, dienste, teamleiter := twoEinsaetze()
			fake := newFakeCTClient(events...)
			c.inject(fake)
			logFn, logs := collectLogs()

			result := runUpdateProcess(fake, einsaetze, dienste, []string{"Band A"}, teamleiter, logFn)

			if result.Errors != 1 {
				t.Fatalf("expected the error to count once, got %+v (logs %v)", result, *logs)
			}
			if result.Updated != c.updated+1 {
				t.Fatalf("expected %d updated (event 2 still processed), got %+v", c.updated+1, result)
			}
			var event2 bool
			for _, r := range fake.reqUpdates {
				if r.EventID == 2 && r.PersonID == 100 {
					event2 = true
				}
			}
			if !event2 {
				t.Fatalf("expected the run to continue with event 2, got reqs=%+v", fake.reqUpdates)
			}
		})
	}
}

func TestGetDateRange_Errors(t *testing.T) {
	cases := map[string][]Einsatz{
		"empty list":         {},
		"nil list":           nil,
		"only invalid dates": {{Datum: "2026-01-04"}, {Datum: "32.01.2026"}, {Datum: ""}},
	}
	for name, einsaetze := range cases {
		t.Run(name, func(t *testing.T) {
			from, to, err := getDateRange(einsaetze)
			if err == nil {
				t.Fatalf("expected an error, got from=%q to=%q", from, to)
			}
		})
	}
}

func TestGetDateRange_SkipsInvalidAndSpansMonthsAndYears(t *testing.T) {
	einsaetze := []Einsatz{
		{Datum: "15.02.2026"},
		{Datum: "kein Datum"},
		{Datum: "28.12.2025"},
		{Datum: "31.02.2026"},
		{Datum: "03.01.2027"},
		{Datum: "01.03.2026"},
	}

	from, to, err := getDateRange(einsaetze)

	if err != nil {
		t.Fatal(err)
	}
	if from != "2025-12-28" || to != "2027-01-03" {
		t.Fatalf("getDateRange = %q..%q, want 2025-12-28..2027-01-03", from, to)
	}
}

func TestGetDateRange_SingleDate(t *testing.T) {
	from, to, err := getDateRange([]Einsatz{{Datum: "04.01.2026"}})
	if err != nil || from != "2026-01-04" || to != "2026-01-04" {
		t.Fatalf("getDateRange = %q..%q, %v; want 2026-01-04..2026-01-04", from, to, err)
	}
}
