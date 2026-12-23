package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// fakeKeyring is an in-memory apiKeyStore, so tests never touch the real keychain.
type fakeKeyring struct {
	key    string
	stored bool
}

var errKeyNotFound = errors.New("fake: no key stored")

func (k *fakeKeyring) Get() (string, error) {
	if !k.stored {
		return "", errKeyNotFound
	}
	return k.key, nil
}

func (k *fakeKeyring) Set(key string) error {
	k.key, k.stored = key, true
	return nil
}

func (k *fakeKeyring) Delete() error {
	if !k.stored {
		return errKeyNotFound
	}
	k.key, k.stored = "", false
	return nil
}

// withBuildID sets the package-level BuildID for one test.
func withBuildID(t *testing.T, id string) {
	t.Helper()
	old := BuildID
	BuildID = id
	t.Cleanup(func() { BuildID = old })
}

func tempDataPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "data.json")
}

func writeDataFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func sampleData() (Settings, []string, []Dienst, []Einsatz, map[string]TeamleiterEntry, []Person) {
	return Settings{CtURL: "https://example.church.tools", StoreAPIKey: false},
		[]string{"Band A", "Band B"},
		[]Dienst{{ID: "1", Label: "Gesang", Persons: map[string]string{"Band A": "100;200"}}},
		[]Einsatz{{Datum: "04.01.2026", Zeit: "10:00", Musikteam: "Band A", EventID: 42, EventName: "Gottesdienst"}},
		map[string]TeamleiterEntry{"Band A": {FactID: 5, Value: "Max"}},
		[]Person{{ID: 100, Name: "Anna"}, {ID: 200, Name: "Ben"}}
}

// fill writes the sample data through the public setters.
func fill(t *testing.T, ds *DataStore) {
	t.Helper()
	settings, teams, dienste, einsaetze, teamleiter, persons := sampleData()
	for _, err := range []error{
		ds.SetCtURL(settings.CtURL),
		ds.SetStoreAPIKey(settings.StoreAPIKey),
		ds.SetTeams(teams),
		ds.SetDienste(dienste),
		ds.SetEinsaetze(einsaetze),
		ds.SetTeamleiter(teamleiter),
		ds.SetPersons(persons),
	} {
		if err != nil {
			t.Fatalf("setter failed: %v", err)
		}
	}
}

func TestDataStore_SaveThenLoadReturnsSameData(t *testing.T) {
	withBuildID(t, "v1.2.3")
	path := tempDataPath(t)
	fill(t, newDataStore(path, &fakeKeyring{}))

	ds := newDataStore(path, &fakeKeyring{})

	settings, teams, dienste, einsaetze, teamleiter, persons := sampleData()
	if got := ds.GetCtURL(); got != settings.CtURL {
		t.Errorf("CtURL = %q, want %q", got, settings.CtURL)
	}
	if got := ds.GetStoreAPIKey(); got != settings.StoreAPIKey {
		t.Errorf("StoreAPIKey = %v, want %v", got, settings.StoreAPIKey)
	}
	if got := ds.GetTeams(); !reflect.DeepEqual(got, teams) {
		t.Errorf("Teams = %+v, want %+v", got, teams)
	}
	if got := ds.GetDienste(); !reflect.DeepEqual(got, dienste) {
		t.Errorf("Dienste = %+v, want %+v", got, dienste)
	}
	if got := ds.GetEinsaetze(); !reflect.DeepEqual(got, einsaetze) {
		t.Errorf("Einsaetze = %+v, want %+v", got, einsaetze)
	}
	if got := ds.GetTeamleiter(); !reflect.DeepEqual(got, teamleiter) {
		t.Errorf("Teamleiter = %+v, want %+v", got, teamleiter)
	}
	if got := ds.GetPersons(); !reflect.DeepEqual(got, persons) {
		t.Errorf("Persons = %+v, want %+v", got, persons)
	}
}

func TestDataStore_SaveWritesTheBuildID(t *testing.T) {
	withBuildID(t, "v1.2.3")
	path := tempDataPath(t)
	if err := newDataStore(path, &fakeKeyring{}).SetTeams([]string{"Band A"}); err != nil {
		t.Fatal(err)
	}

	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var onDisk AppData
	if err := json.Unmarshal(b, &onDisk); err != nil {
		t.Fatal(err)
	}
	if onDisk.BuildID != "v1.2.3" {
		t.Fatalf("build_id on disk = %q, want %q", onDisk.BuildID, "v1.2.3")
	}
}

func TestDataStore_NewBuildResetsDataButKeepsSettings(t *testing.T) {
	path := tempDataPath(t)
	withBuildID(t, "v1.0.0")
	fill(t, newDataStore(path, &fakeKeyring{}))

	BuildID = "v1.1.0"
	ds := newDataStore(path, &fakeKeyring{})

	settings, _, _, _, _, _ := sampleData()
	if ds.GetCtURL() != settings.CtURL || ds.GetStoreAPIKey() != settings.StoreAPIKey {
		t.Fatalf("settings not kept: url=%q store=%v", ds.GetCtURL(), ds.GetStoreAPIKey())
	}
	if n := len(ds.GetTeams()) + len(ds.GetDienste()) + len(ds.GetEinsaetze()) + len(ds.GetTeamleiter()) + len(ds.GetPersons()); n != 0 {
		t.Fatalf("expected data to be reset on a new build, got teams=%v dienste=%v einsaetze=%v teamleiter=%v persons=%v",
			ds.GetTeams(), ds.GetDienste(), ds.GetEinsaetze(), ds.GetTeamleiter(), ds.GetPersons())
	}

	// The reset is written back with the new build ID.
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var onDisk AppData
	if err := json.Unmarshal(b, &onDisk); err != nil {
		t.Fatal(err)
	}
	if onDisk.BuildID != "v1.1.0" || len(onDisk.Musikteam.Teams) != 0 || onDisk.Settings.CtURL != settings.CtURL {
		t.Fatalf("reset was not saved: %+v", onDisk)
	}
}

func TestDataStore_DevBuildNeverResets(t *testing.T) {
	path := tempDataPath(t)
	withBuildID(t, "v1.0.0")
	fill(t, newDataStore(path, &fakeKeyring{}))

	BuildID = "dev"
	ds := newDataStore(path, &fakeKeyring{})

	_, teams, _, _, _, persons := sampleData()
	if !reflect.DeepEqual(ds.GetTeams(), teams) || !reflect.DeepEqual(ds.GetPersons(), persons) {
		t.Fatalf("dev build must keep the data, got teams=%v persons=%v", ds.GetTeams(), ds.GetPersons())
	}
}

func TestDataStore_LoadNeverLeavesNilCollections(t *testing.T) {
	withBuildID(t, "dev")
	path := tempDataPath(t)
	writeDataFile(t, path, `{
	  "build_id": "dev",
	  "settings": {"ct_url": "https://example.church.tools", "store_api_key": true},
	  "musikteam": {"teams": ["Band A"], "dienste": [{"id": "1", "label": "Gesang"}]},
	  "einsaetze": null,
	  "teamleiter": null,
	  "persons": null
	}`)

	ds := newDataStore(path, &fakeKeyring{})

	if ds.data.Einsaetze == nil {
		t.Error("Einsaetze is nil")
	}
	if ds.data.Persons == nil {
		t.Error("Persons is nil")
	}
	if ds.data.Teamleiter == nil {
		t.Error("Teamleiter is nil")
	}
	if ds.data.Musikteam.Dienste[0].Persons == nil {
		t.Error("Persons of Dienst 1 is nil")
	}
}

func TestDataStore_MissingOrCorruptFileYieldsDefaults(t *testing.T) {
	withBuildID(t, "v1.0.0")
	cases := map[string]func(t *testing.T, path string){
		"missing": func(t *testing.T, path string) {},
		"corrupt": func(t *testing.T, path string) { writeDataFile(t, path, "{not json") },
	}
	for name, prepare := range cases {
		t.Run(name, func(t *testing.T) {
			path := tempDataPath(t)
			prepare(t, path)

			ds := newDataStore(path, &fakeKeyring{})

			if !reflect.DeepEqual(ds.data, defaultData) {
				t.Fatalf("expected defaults, got %+v", ds.data)
			}
		})
	}
}

func TestDataStore_SetCtURLNormalises(t *testing.T) {
	withBuildID(t, "dev")
	cases := []struct{ in, want string }{
		{"  https://example.church.tools  ", "https://example.church.tools"},
		{"https://example.church.tools///", "https://example.church.tools"},
		{"example.church.tools/", "https://example.church.tools"},
		{"http://localhost:8080/", "http://localhost:8080"},
		{"", ""},
		{"  /  ", ""},
	}
	for _, c := range cases {
		ds := newDataStore(tempDataPath(t), &fakeKeyring{})
		if err := ds.SetCtURL(c.in); err != nil {
			t.Fatal(err)
		}
		if got := ds.GetCtURL(); got != c.want {
			t.Errorf("SetCtURL(%q) stored %q, want %q", c.in, got, c.want)
		}
	}
}

func TestDataStore_APIKeyGoesThroughTheKeyring(t *testing.T) {
	withBuildID(t, "dev")
	path := tempDataPath(t)
	keys := &fakeKeyring{}
	ds := newDataStore(path, keys)

	if got := ds.GetAPIKey(); got != "" {
		t.Fatalf("GetAPIKey with an empty keyring = %q, want empty", got)
	}
	if err := ds.SetAPIKey("secret-key"); err != nil {
		t.Fatal(err)
	}
	if keys.key != "secret-key" || ds.GetAPIKey() != "secret-key" {
		t.Fatalf("key not stored in the keyring: keyring=%q get=%q", keys.key, ds.GetAPIKey())
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "secret-key") {
		t.Fatal("API key must not be written to data.json")
	}

	ds.DeleteAPIKey()
	if keys.stored || ds.GetAPIKey() != "" {
		t.Fatalf("DeleteAPIKey left the key in the keyring: %+v", keys)
	}
}

func TestDataStore_TurningOffStoreAPIKeyDeletesTheKey(t *testing.T) {
	withBuildID(t, "dev")
	keys := &fakeKeyring{key: "secret-key", stored: true}
	ds := newDataStore(tempDataPath(t), keys)

	if err := ds.SetStoreAPIKey(true); err != nil {
		t.Fatal(err)
	}
	if !keys.stored {
		t.Fatal("SetStoreAPIKey(true) must keep the key")
	}
	if err := ds.SetStoreAPIKey(false); err != nil {
		t.Fatal(err)
	}
	if keys.stored {
		t.Fatal("SetStoreAPIKey(false) must delete the key from the keyring")
	}
}
