package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/prusa3d/prusa-connect/sdk/accessapi"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
)

// fakeAccess allows what it holds, as "subject action device", and answers
// fail for every question when it is set.
type fakeAccess struct {
	allowed map[string]bool
	fail    error
	asked   int
}

func (f *fakeAccess) Check(_ context.Context, p accessapi.CheckParams) (accessapi.Decision, error) {
	f.asked++

	if err := p.Validate(); err != nil {
		return accessapi.Decision{}, err
	}

	if f.fail != nil {
		return accessapi.Decision{}, f.fail
	}

	return accessapi.Decision{Allowed: f.allowed[p.Subject+" "+p.Action+" "+p.ObjectID]}, nil
}

// serve sends one request through routes as the host would, as principal.
func serve(t *testing.T, access Access, principal, method, path, query, body string) *httptest.ResponseRecorder {
	t.Helper()

	r, err := routesapi.Request{
		Method: method, Path: path, Query: query, Body: []byte(body), Principal: principal,
	}.HTTP(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	routes(nil, access).ServeHTTP(w, r)

	return w
}

func TestChannelNeedsOperate(t *testing.T) {
	catalog.Store(NewCatalog(""))

	access := &fakeAccess{allowed: map[string]bool{
		"user:1 operate printer-a": true,
		"user:2 observe printer-a": true,
	}}

	cases := []struct {
		principal, device string
		status            int
	}{
		{"user:1", "printer-a", http.StatusOK},
		{"user:2", "printer-a", http.StatusForbidden}, // observes only
		{"user:1", "printer-b", http.StatusForbidden}, // another or unknown printer
		{"", "printer-a", http.StatusForbidden},       // no person: the module itself is never asked about
	}
	for _, c := range cases {
		w := serve(t, access, c.principal, http.MethodPut, "/devices/"+c.device+"/channel", "", `{"channel":"beta"}`)
		if w.Code != c.status {
			t.Errorf("%q setting %s: status %d, want %d: %s", c.principal, c.device, w.Code, c.status, w.Body)
		}
	}

	if got := cat().Channels(); len(got) != 1 || got["printer-a"] != ChannelBeta {
		t.Errorf("kept channels %v, want only printer-a", got)
	}

	access.fail = errors.New("the host is gone")
	if w := serve(t, access, "user:1", http.MethodPut, "/devices/printer-a/channel", "", `{"channel":""}`); w.Code != http.StatusServiceUnavailable {
		t.Errorf("host failing: status %d, want 503", w.Code)
	}

	if cat().Channels()["printer-a"] != ChannelBeta {
		t.Error("a channel was changed although the host did not answer")
	}
}

func TestStatusShowsObservedChannels(t *testing.T) {
	catalog.Store(NewCatalog(""))

	for _, device := range []string{"printer-a", "printer-b"} {
		if err := cat().SetChannel(device, ChannelBeta); err != nil {
			t.Fatal(err)
		}
	}

	access := &fakeAccess{allowed: map[string]bool{"user:1 observe printer-a": true}}

	channels := func(principal string) map[string]string {
		w := serve(t, access, principal, http.MethodGet, "/status", "models=XL", "")
		if w.Code != http.StatusOK {
			t.Fatalf("%q: status %d: %s", principal, w.Code, w.Body)
		}

		var out statusAnswer
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}

		return out.Channels
	}

	if got := channels("user:1"); len(got) != 1 || got["printer-a"] != ChannelBeta {
		t.Errorf("user:1 sees %v, want only printer-a", got)
	}

	if got := channels("user:2"); len(got) != 0 {
		t.Errorf("user:2 sees %v, want none", got)
	}

	asked := access.asked
	if got := channels(""); len(got) != 0 || access.asked != asked {
		t.Errorf("no person sees %v after %d questions, want none and no question", got, access.asked-asked)
	}

	access.fail = errors.New("the host is gone")
	if w := serve(t, access, "user:1", http.MethodGet, "/status", "", ""); w.Code != http.StatusServiceUnavailable {
		t.Errorf("host failing: status %d, want 503", w.Code)
	}
}
