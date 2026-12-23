package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// recordedRequest is what the fake ChurchTools server saw for one call.
type recordedRequest struct {
	Method, Path, RawQuery, Auth, ContentType, Body string
}

// fakeCTServer starts a local ChurchTools stand-in. routes maps
// "METHOD /path" to a status code and response body; unknown routes get 404.
// It returns a client pointed at the server and the requests it received.
func fakeCTServer(t *testing.T, routes map[string]struct {
	status int
	body   string
}) (*httpCTClient, *[]recordedRequest) {
	t.Helper()
	var seen []recordedRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seen = append(seen, recordedRequest{
			Method: r.Method, Path: r.URL.Path, RawQuery: r.URL.RawQuery,
			Auth: r.Header.Get("Authorization"), ContentType: r.Header.Get("Content-Type"),
			Body: string(b),
		})
		route, ok := routes[r.Method+" "+r.URL.Path]
		if !ok {
			http.Error(w, "no route", http.StatusNotFound)
			return
		}
		w.WriteHeader(route.status)
		io.WriteString(w, route.body)
	}))
	t.Cleanup(srv.Close)
	return NewCTClient(srv.URL, "secret-key"), &seen
}

type route = struct {
	status int
	body   string
}

func TestEveryRequestCarriesLoginHeaderAndJSONContentType(t *testing.T) {
	c, seen := fakeCTServer(t, map[string]route{
		"GET /api/facts":                    {200, `{"data":[]}`},
		"PUT /api/events/7/facts/3":         {200, `{}`},
		"PUT /api/events/7/servicerequests": {200, `{}`},
	})

	if _, err := c.FetchFacts(); err != nil {
		t.Fatal(err)
	}
	if err := c.UpdateEventFact(7, 3, "x"); err != nil {
		t.Fatal(err)
	}
	if err := c.AddServiceSlotsToEvent(7, map[int]int{1: 1}); err != nil {
		t.Fatal(err)
	}

	if len(*seen) != 3 {
		t.Fatalf("want 3 requests, got %d", len(*seen))
	}
	for _, r := range *seen {
		if r.Auth != "Login secret-key" {
			t.Errorf("%s %s: Authorization = %q", r.Method, r.Path, r.Auth)
		}
		if r.ContentType != "application/json" {
			t.Errorf("%s %s: Content-Type = %q", r.Method, r.Path, r.ContentType)
		}
	}
}

func TestFetchEventsDecodesEnvelopeAndSendsQuery(t *testing.T) {
	c, seen := fakeCTServer(t, map[string]route{
		"GET /api/events": {200, `{"data":[{"id":5,"name":"Gottesdienst","startDate":"2026-01-04T09:00:00Z",
			"eventServices":[{"id":11,"serviceId":2,"name":"Gitarre"}]}]}`},
	})

	events, err := c.FetchEvents("2026-01-01", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	want := []CTEvent{{ID: 5, Name: "Gottesdienst", StartDate: "2026-01-04T09:00:00Z",
		EventServices: []CTEventService{{ID: 11, ServiceID: 2, Name: "Gitarre"}}}}
	if !reflect.DeepEqual(events, want) {
		t.Errorf("events = %+v, want %+v", events, want)
	}
	q := (*seen)[0].RawQuery
	for _, part := range []string{"from=2026-01-01", "to=2026-01-31", "include=eventServices"} {
		if !strings.Contains(q, part) {
			t.Errorf("query %q lacks %q", q, part)
		}
	}
}

func TestFetchEventDecodesSingleEvent(t *testing.T) {
	c, seen := fakeCTServer(t, map[string]route{
		"GET /api/events/5": {200, `{"data":{"id":5,"name":"Gottesdienst","eventServices":[{"id":11,"serviceId":2}]}}`},
	})

	ev, err := c.FetchEvent(5)
	if err != nil {
		t.Fatal(err)
	}
	if ev.ID != 5 || ev.Name != "Gottesdienst" || len(ev.EventServices) != 1 || ev.EventServices[0].ServiceID != 2 {
		t.Errorf("event = %+v", ev)
	}
	if (*seen)[0].RawQuery != "include=eventServices" {
		t.Errorf("query = %q", (*seen)[0].RawQuery)
	}
}

func TestFetchEventFactsTurnsEveryValueIntoText(t *testing.T) {
	c, _ := fakeCTServer(t, map[string]route{
		"GET /api/events/5/facts": {200, `{"data":[{"factId":1,"value":"Anna"},{"factId":2,"value":42}]}`},
	})

	facts, err := c.FetchEventFacts(5)
	if err != nil {
		t.Fatal(err)
	}
	want := []EventFactDisplay{{FactID: 1, Value: "Anna"}, {FactID: 2, Value: "42"}}
	if !reflect.DeepEqual(facts, want) {
		t.Errorf("facts = %+v, want %+v", facts, want)
	}
}

func TestFetchFactsSortsBySortKey(t *testing.T) {
	c, _ := fakeCTServer(t, map[string]route{
		"GET /api/facts": {200, `{"data":[{"id":2,"name":"b","sortKey":20,"type":"select","options":["x","y"]},{"id":1,"name":"a","sortKey":10}]}`},
	})

	facts, err := c.FetchFacts()
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 2 || facts[0].ID != 1 || facts[1].ID != 2 {
		t.Fatalf("facts = %+v", facts)
	}
	if !reflect.DeepEqual(facts[1].Options, []string{"x", "y"}) || facts[1].Type != "select" {
		t.Errorf("fact 2 = %+v", facts[1])
	}
}

func TestFetchMasterDataDecodesAndSorts(t *testing.T) {
	c, _ := fakeCTServer(t, map[string]route{
		"GET /api/event/masterdata": {200, `{"data":{
			"serviceGroups":[{"id":2,"name":"Technik","sortKey":2},{"id":1,"name":"Band","sortKey":1}],
			"services":[{"id":9,"name":"Bass","serviceGroupId":1,"sortKey":5},{"id":8,"name":"Gesang","serviceGroupId":1,"sortKey":1}],
			"facts":[{"id":3,"title":"Leitung"}]}}`},
	})

	md, err := c.FetchMasterData()
	if err != nil {
		t.Fatal(err)
	}
	if md.ServiceGroups[0].Name != "Band" || md.Services[0].Name != "Gesang" {
		t.Errorf("not sorted: %+v", md)
	}
	if md.Services[1].ServiceGroupID != 1 || !reflect.DeepEqual(md.Facts, []CTFact{{ID: 3, Title: "Leitung"}}) {
		t.Errorf("master data = %+v", md)
	}
}

func TestFetchPersonsFollowsPagesAndSortsByName(t *testing.T) {
	pages := map[string]string{
		"1": `{"data":[{"id":1,"firstName":"zoe","lastName":"Z"},{"id":0,"firstName":"Ohne","lastName":"ID"}],"meta":{"pagination":{"lastPage":2}}}`,
		"2": `{"data":[{"id":2,"firstName":"Anna","lastName":"A"},{"id":3,"firstName":" ","lastName":""}],"meta":{"pagination":{"lastPage":2}}}`,
	}
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		io.WriteString(w, pages[r.URL.Query().Get("page")])
	}))
	t.Cleanup(srv.Close)

	persons, err := NewCTClient(srv.URL, "k").FetchPersons()
	if err != nil {
		t.Fatal(err)
	}
	want := []Person{{ID: 2, Name: "Anna A"}, {ID: 1, Name: "zoe Z"}}
	if !reflect.DeepEqual(persons, want) {
		t.Errorf("persons = %+v, want %+v", persons, want)
	}
	if len(queries) != 2 {
		t.Errorf("want 2 page requests, got %v", queries)
	}
}

func TestHTTPErrorContainsStatusAndBody(t *testing.T) {
	c, _ := fakeCTServer(t, map[string]route{
		"GET /api/facts": {403, `{"message":"Keine Berechtigung"}`},
	})

	_, err := c.FetchFacts()
	if err == nil {
		t.Fatal("want error for HTTP 403")
	}
	if !strings.Contains(err.Error(), "403") || !strings.Contains(err.Error(), "Keine Berechtigung") {
		t.Errorf("error = %q", err)
	}
}

func TestStatus400IsTheFirstError(t *testing.T) {
	c, _ := fakeCTServer(t, map[string]route{
		"PUT /api/events/1/facts/2": {399, ``},
		"PUT /api/events/1/facts/3": {400, `bad request`},
	})
	if err := c.UpdateEventFact(1, 2, "v"); err != nil {
		t.Errorf("HTTP 399: %v", err)
	}
	if err := c.UpdateEventFact(1, 3, "v"); err == nil || !strings.Contains(err.Error(), "400") {
		t.Errorf("HTTP 400: error = %v", err)
	}
}

func TestURLWithoutSchemeAsksToSaveURLFirst(t *testing.T) {
	for _, ctURL := range []string{"", "gemeinde.church.tools"} {
		c := NewCTClient(ctURL, "k")
		_, err := c.FetchFacts()
		if err == nil || !strings.Contains(err.Error(), "ChurchTools-URL in den Einstellungen speichern") {
			t.Errorf("url %q: error = %v", ctURL, err)
		}
	}
}

func TestURLWithoutSchemeSendsNoRequest(t *testing.T) {
	orig := httpClient
	t.Cleanup(func() { httpClient = orig })
	httpClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		t.Errorf("unexpected request to %s", r.URL)
		return nil, io.EOF
	})}

	_ = NewCTClient("gemeinde.church.tools", "k").UpdateEventFact(1, 2, "v")
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAddServiceSlotsToEventSendsCountsPerService(t *testing.T) {
	c, seen := fakeCTServer(t, map[string]route{
		"PUT /api/events/7/servicerequests": {200, `{}`},
	})

	if err := c.AddServiceSlotsToEvent(7, map[int]int{2: 1, 9: 3}); err != nil {
		t.Fatal(err)
	}
	var body struct {
		EventID  int `json:"eventId"`
		Services []struct {
			Count     int `json:"count"`
			ServiceID int `json:"serviceId"`
		} `json:"services"`
	}
	if err := json.Unmarshal([]byte((*seen)[0].Body), &body); err != nil {
		t.Fatal(err)
	}
	sort.Slice(body.Services, func(i, j int) bool { return body.Services[i].ServiceID < body.Services[j].ServiceID })
	if body.EventID != 7 || len(body.Services) != 2 ||
		body.Services[0].ServiceID != 2 || body.Services[0].Count != 1 ||
		body.Services[1].ServiceID != 9 || body.Services[1].Count != 3 {
		t.Errorf("body = %+v", body)
	}
}

func TestUpdateServiceRequestAssignsPerson(t *testing.T) {
	c, seen := fakeCTServer(t, map[string]route{
		"PUT /api/events/7/servicerequests/11": {200, `{}`},
	})

	if err := c.UpdateServiceRequest(7, 11, 42); err != nil {
		t.Fatal(err)
	}
	assertJSONBody(t, (*seen)[0].Body, `{"personId":42,"isAccepted":false,"isValid":true}`)
}

func TestUpdateEventFactSendsValue(t *testing.T) {
	c, seen := fakeCTServer(t, map[string]route{
		"PUT /api/events/7/facts/3": {200, `{}`},
	})

	if err := c.UpdateEventFact(7, 3, "Anna"); err != nil {
		t.Fatal(err)
	}
	assertJSONBody(t, (*seen)[0].Body, `{"value":"Anna"}`)
}

func assertJSONBody(t *testing.T, got, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal([]byte(got), &g); err != nil {
		t.Fatalf("body %q: %v", got, err)
	}
	json.Unmarshal([]byte(want), &w)
	if !reflect.DeepEqual(g, w) {
		t.Errorf("body = %s, want %s", got, want)
	}
}
